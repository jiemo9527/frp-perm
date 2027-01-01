package io.github.jiemo9527.frpwadb;
import android.content.Context;
import android.security.keystore.*;
import android.util.AtomicFile;
import java.io.*;
import javax.crypto.*;
import javax.crypto.spec.GCMParameterSpec;
import java.security.KeyStore;
import java.security.KeyPair;
import java.security.KeyPairGenerator;
import java.security.PrivateKey;
import java.util.Arrays;

final class Vault {
 private static void forgetAdb(String alias)throws Exception{
  KeyStore store=KeyStore.getInstance("AndroidKeyStore");store.load(null);
  store.deleteEntry(alias);
  if(store.containsAlias(alias))throw new IOException();
 }
 static synchronized KeyPair identity(Context c,MirrorLife life)throws Exception{
  if(!life.live())throw new IOException();
  Profile owner=load(c);
  if(owner==null||!life.live())throw new IOException();
  String alias=owner.adbAlias();
  KeyStore store=KeyStore.getInstance("AndroidKeyStore");store.load(null);
  if(store.containsAlias(alias))return new KeyPair(store.getCertificate(alias).getPublicKey(),(PrivateKey)store.getKey(alias,null));
  Profile provisioned=owner.provisionAdb();alias=provisioned.adbAlias();
  KeyPairGenerator generator=KeyPairGenerator.getInstance("RSA","AndroidKeyStore");
  generator.initialize(new KeyGenParameterSpec.Builder(alias,KeyProperties.PURPOSE_SIGN).setKeySize(2048)
    .setDigests(KeyProperties.DIGEST_NONE).setSignaturePaddings(KeyProperties.SIGNATURE_PADDING_RSA_PKCS1).build());
  KeyPair pair=generator.generateKeyPair();
  // A verification read can fail after commit. Never delete a possibly bound key.
  storeProfile(c,provisioned,false);
  return pair;
 }
 private static final String ALIAS="frp-wadb-profile-1";
 private static AtomicFile file(Context c){return new AtomicFile(new File(c.getNoBackupFilesDir(),"device.bin"));}
 private static SecretKey key(boolean create)throws Exception{
  KeyStore ks=KeyStore.getInstance("AndroidKeyStore");ks.load(null);
  SecretKey existing=(SecretKey)ks.getKey(ALIAS,null);
  if(existing!=null)return existing;
  if(!create)throw new IOException("Profile key unavailable");
  KeyGenerator g=KeyGenerator.getInstance("AES","AndroidKeyStore");
  g.init(new KeyGenParameterSpec.Builder(ALIAS,KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());return g.generateKey();
 }
 static volatile long revision;
 static synchronized void save(Context c,Profile p)throws Exception{
  Profile old=load(c);
  revision++;
  storeProfile(c,p.forStorage(old),old==null);
  load(c); // Complete retirement; a failed cleanup is retried on the next load.
 }
 private static void storeProfile(Context c,Profile p,boolean create)throws Exception{
  Cipher aes=Cipher.getInstance("AES/GCM/NoPadding");aes.init(Cipher.ENCRYPT_MODE,key(create));byte[] enc=aes.doFinal(p.raw);
  AtomicFile f=file(c);FileOutputStream out=f.startWrite();try{out.write(aes.getIV());out.write(enc);f.finishWrite(out);}catch(Exception e){f.failWrite(out);throw e;}
  Profile saved=readProfile(c);
  if(saved==null||!Arrays.equals(saved.raw,p.raw))throw new IOException();
 }
 static synchronized Profile load(Context c)throws Exception{
  Profile saved=readProfile(c);if(saved==null)return null;
  Profile clean=saved.finishRetirement(Vault::forgetAdb);
  if(clean!=saved)storeProfile(c,clean,false);
  return clean;
 }
 private static Profile readProfile(Context c)throws Exception{
  AtomicFile f=file(c);byte[] a;
  // openRead also recovers the backup after an interrupted replacement.
  try{a=f.readFully();}catch(FileNotFoundException missing){
   if(f.getBaseFile().exists()||new File(f.getBaseFile()+".bak").exists())throw missing;
   return null;
  }
  Cipher aes=Cipher.getInstance("AES/GCM/NoPadding");aes.init(Cipher.DECRYPT_MODE,key(false),new GCMParameterSpec(128,Arrays.copyOf(a,12)));
  return Profile.restore(aes.doFinal(a,12,a.length-12));
 }
 // The child already verified the CA, identity, key and lifetime. Do not
 // overwrite a profile that was cleared or replaced since the child started.
 static synchronized void renew(Context c,Profile session,String cert)throws Exception{
  Profile current=load(c);
  if(!session.sameIdentity(current))throw new IOException();
  if(!current.cert.equals(cert)){
   storeProfile(c,current.renew(cert),false);
  }
 }
 static synchronized void clear(Context c)throws Exception{
  Profile old=load(c);
  revision++;
  if(old!=null){
   // Rotate before deletion so a failed file removal never strands a ready profile.
   Profile cleared=old.forStorage(old,true);
   storeProfile(c,cleared,false);
   load(c);
  }
  file(c).delete();
  if(load(c)!=null)throw new IOException();
 }
}

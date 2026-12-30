package io.github.jiemo9527.frpwadb;
import android.content.Context;
import android.security.keystore.*;
import android.util.AtomicFile;
import java.io.*;
import javax.crypto.*;
import javax.crypto.spec.GCMParameterSpec;
import java.security.KeyStore;
import java.util.Arrays;

final class Vault {
 private static final String ALIAS="frp-wadb-profile-1";
 private static AtomicFile file(Context c){return new AtomicFile(new File(c.getNoBackupFilesDir(),"device.bin"));}
 private static SecretKey key()throws Exception{
  KeyStore ks=KeyStore.getInstance("AndroidKeyStore");ks.load(null);
  if(ks.containsAlias(ALIAS))return (SecretKey)ks.getKey(ALIAS,null);
  KeyGenerator g=KeyGenerator.getInstance("AES","AndroidKeyStore");
  g.init(new KeyGenParameterSpec.Builder(ALIAS,KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());return g.generateKey();
 }
 static synchronized void save(Context c,Profile p)throws Exception{
  Cipher aes=Cipher.getInstance("AES/GCM/NoPadding");aes.init(Cipher.ENCRYPT_MODE,key());byte[] enc=aes.doFinal(p.raw);
  AtomicFile f=file(c);FileOutputStream out=f.startWrite();try{out.write(aes.getIV());out.write(enc);f.finishWrite(out);}catch(Exception e){f.failWrite(out);throw e;}
 }
 static synchronized Profile load(Context c)throws Exception{
  AtomicFile f=file(c);byte[] a;
  // openRead also recovers the backup after an interrupted replacement.
  try{a=f.readFully();}catch(FileNotFoundException missing){return null;}
  Cipher aes=Cipher.getInstance("AES/GCM/NoPadding");aes.init(Cipher.DECRYPT_MODE,key(),new GCMParameterSpec(128,Arrays.copyOf(a,12)));
  return Profile.restore(aes.doFinal(a,12,a.length-12));
 }
 // The child already verified the CA, identity, key and lifetime. Do not
 // overwrite a profile that was cleared or replaced since the child started.
 static synchronized void renew(Context c,Profile session,String cert)throws Exception{
  Profile current=load(c);
  if(current==null||!current.id.equals(session.id)||!current.key.equals(session.key)||
     !current.token.equals(session.token)||!current.ca.equals(session.ca))throw new IOException();
  if(!current.cert.equals(cert)){
   save(c,current.renew(cert));
   if(!cert.equals(load(c).cert))throw new IOException();
  }
 }
 static synchronized void clear(Context c){file(c).delete();}
}

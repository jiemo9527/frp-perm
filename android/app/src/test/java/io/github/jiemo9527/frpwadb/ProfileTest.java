package io.github.jiemo9527.frpwadb;
import org.junit.Test;
import static org.junit.Assert.*;
import java.io.*;
import java.math.BigInteger;
import java.nio.charset.StandardCharsets;
import java.security.*;
import java.security.cert.CertificateFactory;
import java.security.cert.X509Certificate;
import java.security.interfaces.*;
import java.security.spec.*;
import java.util.*;
import java.util.zip.*;
public class ProfileTest {
 @Test public void missingProvisionedKeyNeverTriggersReplacement()throws Exception{
  Profile p=Profile.read(zip("",files()));Profile ready=p.provisionAdb();
  assertNotEquals(p.adbAlias(),ready.adbAlias());
  Profile renewed=p.renew(p.cert.replace("YQ==","Yg==")).forStorage(ready);
  assertEquals(ready.adbAlias(),renewed.adbAlias());
  assertThrows(IOException.class,renewed::provisionAdb);
 }
 @Test public void adbGenerationCannotBeReimported()throws Exception{
  Profile p=Profile.read(zip("",files()));List<String> deleted=new ArrayList<>();
  Profile first=p.forStorage(null).finishRetirement(deleted::add);
  assertNotEquals(p.adbAlias(),first.adbAlias());
  assertEquals(first.adbAlias(),p.forStorage(first).finishRetirement(deleted::add).adbAlias());
  assertNotEquals(first.adbAlias(),first.forStorage(null).finishRetirement(deleted::add).adbAlias());
  Profile other=Profile.restore(new String(p.raw,StandardCharsets.UTF_8).replace("dev-phone","dev-other").getBytes(StandardCharsets.UTF_8));
  Profile pending=other.forStorage(first);
  assertEquals(2,deleted.size());
  assertThrows(IOException.class,()->pending.finishRetirement(alias->{throw new IOException();}));
  Profile second=Profile.restore(pending.raw).finishRetirement(deleted::add);
  assertSame(second,second.finishRetirement(alias->fail()));
  assertEquals(first.adbAlias(),deleted.get(2));assertNotEquals(first.adbAlias(),second.adbAlias());
 }
 @Test public void adbIdentityExcludesEndpointAndRenewedLeafOnly()throws Exception{
  Profile p=Profile.read(zip("",files()));
  assertFalse(p.sameIdentity(null));
  assertTrue(p.sameIdentity(p.renew(p.cert.replace("YQ==","Yg=="))));
  for(String field:new String[]{"host","port","id","token","ca","key"}){
   org.json.JSONObject o=new org.json.JSONObject(new String(p.raw,StandardCharsets.UTF_8));
   switch(field){
    case "port":o.put(field,6001);break;
    case "host":o.put(field,"new.example.org");break;
    case "token":o.put(field,"b".repeat(64));break;
    case "id":o.put(field,"other");break;
    default:o.put(field,o.getString(field).replace("YQ==","Yg=="));
   }
   assertEquals(field,field.equals("host")||field.equals("port"),p.sameIdentity(Profile.restore(o.toString().getBytes(StandardCharsets.UTF_8))));
  }
 }
 static final String TOML="serverAddr = \"edge.example.org\"\nserverPort = 6000\nloginFailExit = true\nlog.level = \"info\"\ntransport.dialServerTimeout = 10\nuser = \"dev-phone\"\nauth.token = \""+"a".repeat(64)+"\"\nmetadatas.managed = \"1\"\ntransport.tls.enable = true\n";
 static Map<String,String> files(){Map<String,String> m=new LinkedHashMap<>();m.put("frpc.toml",TOML);
  for(String c:new String[]{"ca.crt","client.crt"})m.put(c,"-----BEGIN CERTIFICATE-----\nYQ==\n-----END CERTIFICATE-----\n");
  m.put("client.key","-----BEGIN " + "PRIVATE KEY-----\nYQ==\n-----END " + "PRIVATE KEY-----\n");return m;}
 static InputStream zip(String prefix,Map<String,String> files)throws Exception{ByteArrayOutputStream b=new ByteArrayOutputStream();try(ZipOutputStream z=new ZipOutputStream(b)){for(Map.Entry<String,String> e:files.entrySet()){z.putNextEntry(new ZipEntry(prefix+e.getKey()));z.write(e.getValue().getBytes(StandardCharsets.UTF_8));}}return new ByteArrayInputStream(b.toByteArray());}
 static String error(InputStream in){return assertThrows(Exception.class,()->Profile.read(in)).getMessage();}
 @Test public void anyDeviceExport()throws Exception{for(String prefix:new String[]{"","dev-phone-all/","Windows/"}){Profile p=Profile.read(zip(prefix,files()));assertEquals("edge.example.org",p.host);assertEquals(6000,p.port);
  String t=Profile.restore(p.raw).client("10.85.40.101");assertTrue(t.contains("serverAddr = \"10.85.40.101\""));assertTrue(t.contains("metadatas.managed = \"1\""));assertFalse(t.contains("[["));}}
 @Test public void clearErrors()throws Exception{Map<String,String> m=files();m.remove("client.key");assertTrue(error(zip("",m)).contains("缺少"));
  assertTrue(error(new ByteArrayInputStream("{}".getBytes())).contains("不是 ZIP"));
  m=files();m.put("frpc.toml",TOML.replace("metadatas.managed = \"1\"\n",""));assertTrue(error(zip("",m)).contains("旧版"));}
 @Test public void rejectInjection()throws Exception{for(String bad:new String[]{"{{ .Envs.HOME }}","a\\nb",""}){Map<String,String> m=files();m.put("frpc.toml",TOML.replace("edge.example.org",bad));error(zip("",m));}
  Map<String,String> m=files();m.put("client.key","x".repeat(65537));error(zip("",m));}
 @Test public void renewOnlyCertificate()throws Exception{
  Profile old=Profile.read(zip("",files()));String cert=old.cert.replace("YQ==","Yg==");
  Profile next=Profile.restore(old.renew(cert).raw);
  assertEquals(cert,next.cert);assertNotEquals(old.cert,next.cert);assertEquals(old.key,next.key);
  assertEquals(old.ca,next.ca);assertEquals(old.client("127.0.0.1"),next.client("127.0.0.1"));
  assertThrows(IOException.class,()->old.renew(old.key));
 }
 static byte[] fixed(BigInteger n,int len){byte[] v=n.toByteArray(),o=new byte[len];int k=Math.min(len,v.length);System.arraycopy(v,v.length-k,o,len-k,k);return o;}
 static byte[] packed(KeyPair k){ECPoint w=((ECPublicKey)k.getPublic()).getW();byte[] o=new byte[33];o[0]=(byte)(w.getAffineY().testBit(0)?3:2);System.arraycopy(fixed(w.getAffineX(),32),0,o,1,32);return o;}
 static byte[] sign(KeyPair k,byte[] b)throws Exception{Signature s=Signature.getInstance("SHA256withECDSAinP1363Format");s.initSign(k.getPrivate());s.update(b);return s.sign();}
 static KeyPair pair()throws Exception{KeyPairGenerator g=KeyPairGenerator.getInstance("EC");g.initialize(new ECGenParameterSpec("secp256r1"));return g.generateKeyPair();}
 static byte[] identity(String id,String host,KeyPair ca,KeyPair dev)throws Exception{
  byte[] serial=new byte[16],token=new byte[32],root=Der.point(packed(ca));new Random(id.length()).nextBytes(serial);Arrays.fill(token,(byte)0xab);
  int kind=id.contains("_")?1:0;byte[] keyId=Der.keyId(root,kind);
  int from=1767225600,to=from+31536000;ByteArrayOutputStream b=new ByteArrayOutputStream();DataOutputStream o=new DataOutputStream(b);
  o.writeByte(id.length());o.writeBytes(id);o.writeByte(host.length());o.writeBytes(host);o.writeShort(6000);o.write(token);
  o.write(fixed(((ECPrivateKey)dev.getPrivate()).getS(),32));o.write(packed(dev));
  o.write(serial);o.writeInt(from);o.writeInt(to);o.write(sign(ca,Der.tbs(Der.CA,serial,from,to,root,keyId,true)));
  o.write(serial);o.writeInt(from);o.writeInt(to);o.write(sign(ca,Der.tbs(id,serial,from,to,Der.point(packed(dev)),keyId,false)));
  o.writeByte(kind);o.write(packed(ca));return b.toByteArray();
 }
 static String code(byte[] b){
  String a="0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:";StringBuilder s=new StringBuilder("FRP3:");
  for(int i=0;i<b.length;i+=2){boolean two=i+1<b.length;int n=two?(b[i]&255)<<8|b[i+1]&255:b[i]&255;s.append(a.charAt(n%45)).append(a.charAt(n/45%45));if(two)s.append(a.charAt(n/2025));}
  return s.toString();
 }
 static X509Certificate x509(String pem)throws Exception{return (X509Certificate)CertificateFactory.getInstance("X.509").generateCertificate(new ByteArrayInputStream(pem.getBytes()));}
 @Test public void scannedIdentity()throws Exception{
  for(int i=0;i<20;i++){
   KeyPair ca=pair(),dev=pair();String id=i%2==0?"dev-phone":"my_phone";
   Profile p=Profile.restore(Profile.scan(code(identity(id,"edge.example.org",ca,dev))).raw);
   assertEquals(id,p.id);assertEquals("edge.example.org",p.host);assertEquals(6000,p.port);assertEquals("ab".repeat(32),p.token);
   X509Certificate root=x509(p.ca),leaf=x509(p.cert);root.verify(ca.getPublic());leaf.verify(ca.getPublic());
   assertEquals("CN="+id,leaf.getSubjectX500Principal().getName());assertEquals(0,root.getBasicConstraints());assertEquals(dev.getPublic(),leaf.getPublicKey());
   byte[] der=Base64.getMimeDecoder().decode(p.key.replaceAll("-----[A-Z ]+-----",""));
   assertEquals(((ECPrivateKey)dev.getPrivate()).getS(),((ECPrivateKey)KeyFactory.getInstance("EC").generatePrivate(new PKCS8EncodedKeySpec(der))).getS());
   for(String l:p.ca.split("\n"))assertTrue(l.length()<=64);
  }
 }
 @Test public void rejectOtherCodes()throws Exception{
  KeyPair ca=pair(),dev=pair();byte[] good=identity("dev-phone","edge.example.org",ca,dev),bad=good.clone();bad[bad.length-33]=9;
  for(String s:new String[]{null,"","https://example.org/","FRP1:ABC","FRP2:14ABC","FRP3:","FRP3:a","FRP3:0",code(Arrays.copyOf(good,good.length/2)),code(Arrays.copyOf(good,good.length+2)),code(bad),code(identity("dev-phone","a\"\nb",ca,dev))})
   assertNotNull(s,assertThrows(IOException.class,()->Profile.scan(s)).getMessage());
 }
 @Test public void fixedClientUsesInfo()throws Exception{
  Profile p=Profile.read(zip("",files()));
  assertTrue(p.client("127.0.0.1").contains("log.level = \"info\""));
 }
 @Test public void chineseServiceNames(){
  Map<String,Integer> want=new LinkedHashMap<>();want.put("http-卡券",8000);want.put("无线调试",5001);
  assertEquals(want,Profile.published("x [I] managed publish: http-卡券=127.0.0.1:8000 http-卡券.udp=127.0.0.1:8000 无线调试=127.0.0.1:5001"));
 }
 @Test public void publishedPorts(){assertNull(Profile.published("login to server success"));assertTrue(Profile.published("[I] managed publish: none").isEmpty());
  assertEquals(Collections.singletonMap("wadb",5001),Profile.published("x [I] [abc] managed publish: wadb=127.0.0.1:5001 wadb.udp=127.0.0.1:5001"));}
}

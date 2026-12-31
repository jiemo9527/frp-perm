package io.github.jiemo9527.frpwadb;
import org.junit.Test;
import static org.junit.Assert.*;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.*;
import java.util.zip.*;
public class ProfileTest {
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
 static byte[] packed(byte[]... fields)throws Exception{
  ByteArrayOutputStream b=new ByteArrayOutputStream();Deflater d=new Deflater(9,true);
  try(DataOutputStream o=new DataOutputStream(new DeflaterOutputStream(b,d))){for(byte[] f:fields){o.writeShort(f.length);o.write(f);}}return b.toByteArray();
 }
 static String code(byte[] b){
  String a="0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:";StringBuilder s=new StringBuilder("FRP1:");
  for(int i=0;i<b.length;i+=2){boolean two=i+1<b.length;int n=two?(b[i]&255)<<8|b[i+1]&255:b[i]&255;s.append(a.charAt(n%45)).append(a.charAt(n/45%45));if(two)s.append(a.charAt(n/2025));}
  return s.toString();
 }
 static byte[][] identity(String host){byte[] t=new byte[32];Arrays.fill(t,(byte)0xab);byte[] der=new byte[150];Arrays.fill(der,(byte)7);
  return new byte[][]{"dev-phone".getBytes(),host.getBytes(),"6000".getBytes(),t,der,der,der};}
 @Test public void scannedIdentity()throws Exception{
  Profile p=Profile.restore(Profile.scan(code(packed(identity("edge.example.org")))).raw);
  assertEquals("dev-phone",p.id);assertEquals("edge.example.org",p.host);assertEquals(6000,p.port);assertEquals("ab".repeat(32),p.token);
  assertTrue(p.key.startsWith("-----BEGIN "+"PRIVATE KEY-----\n")&&p.key.endsWith("\n-----END "+"PRIVATE KEY-----\n"));
  for(String l:p.ca.split("\n"))assertTrue(l.length()<=64);
 }
 static String part(int i,int n,String tag,String body){return "FRP2:"+i+n+tag+body;}
 static String tag(String body)throws Exception{byte[] s=java.security.MessageDigest.getInstance("SHA-256").digest(body.getBytes());return Profile.encode45(s[0]&255,s[1]&255);}
 @Test public void partsInAnyOrder()throws Exception{
  String body=code(packed(identity("edge.example.org"))).substring(5),t=tag(body);int k=body.length()/3;QrCode.Parts p=new QrCode.Parts();
  assertNull(p.add(part(3,3,t,body.substring(2*k))));assertNull(p.add(part(3,3,t,body.substring(2*k))));assertEquals(1,p.count());
  assertNull(p.add(part(1,3,t,body.substring(0,k))));assertEquals("edge.example.org",Profile.scan(p.add(part(2,3,t,body.substring(k,2*k)))).host);
 }
 @Test public void partsOfDifferentCodesNeverMix()throws Exception{
  String a="A".repeat(20),b="B".repeat(20);QrCode.Parts p=new QrCode.Parts();
  assertNull(p.add(part(1,2,tag(a),"A".repeat(10))));assertNull(p.add(part(2,2,tag(b),"B".repeat(10))));assertEquals(1,p.count());
  assertEquals("FRP1:"+b,p.add(part(1,2,tag(b),"B".repeat(10))));
  QrCode.Parts bad=new QrCode.Parts();bad.add(part(1,2,tag(a),"A".repeat(10)));
  assertThrows(IOException.class,()->bad.add(part(2,2,tag(a),"C".repeat(10))));assertEquals(0,bad.count());
  for(String s:new String[]{null,"","FRP1:ABC","https://example.org/","FRP2:","FRP2:32ABCX","FRP2:00ABCX"})assertThrows(IOException.class,()->p.add(s));
 }
 @Test public void rejectOtherCodes()throws Exception{
  byte[] good=packed(identity("edge.example.org"));byte[][] six=Arrays.copyOf(identity("edge.example.org"),6);
  for(String s:new String[]{null,"","https://example.org/","FRP1:","FRP1:a","FRP1:0",code(Arrays.copyOf(good,good.length/2)),code(packed(six)),code(packed(identity("a\"\nb"))),code(packed(new byte[40000]))})
   assertNotNull(s,assertThrows(IOException.class,()->Profile.scan(s)).getMessage());
 }
 @Test public void chineseServiceNames(){
  Map<String,Integer> want=new LinkedHashMap<>();want.put("http-卡券",8000);want.put("无线调试",5001);
  assertEquals(want,Profile.published("x [I] managed publish: http-卡券=127.0.0.1:8000 http-卡券.udp=127.0.0.1:8000 无线调试=127.0.0.1:5001"));
 }
 @Test public void publishedPorts(){assertNull(Profile.published("login to server success"));assertTrue(Profile.published("[I] managed publish: none").isEmpty());
  assertEquals(Collections.singletonMap("wadb",5001),Profile.published("x [I] [abc] managed publish: wadb=127.0.0.1:5001 wadb.udp=127.0.0.1:5001"));}
}

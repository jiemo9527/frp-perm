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
 @Test public void publishedPorts(){assertNull(Profile.published("login to server success"));assertTrue(Profile.published("[I] managed publish: none").isEmpty());
  assertEquals(Collections.singletonMap("wadb",5001),Profile.published("x [I] [abc] managed publish: wadb=127.0.0.1:5001 wadb.udp=127.0.0.1:5001"));}
}

package io.github.jiemo9527.frpwadb;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.*;
import java.util.regex.*;
import java.util.zip.*;
import org.json.JSONObject;

// Reads identity and server address from an exported ZIP. Services and ports are pushed by the
// server after login. Only parsed values are reused, never raw TOML from the file.
final class Profile {
 private static final List<String> FILES=Arrays.asList("frpc.toml","ca.crt","client.crt","client.key");
 private static final Pattern LINE=Pattern.compile("([A-Za-z.]+) = (?:\"([^\"\\\\]*)\"|([0-9]+|true|false))");
 final String id,host,token,ca,cert,key; final int port;
 final byte[] raw;
 static byte[] limit(InputStream in,int max)throws IOException{
  ByteArrayOutputStream out=new ByteArrayOutputStream(); byte[] b=new byte[4096];int n;
  while((n=in.read(b))!=-1){if(out.size()+n>max)throw new IOException("配置文件过大");out.write(b,0,n);}return out.toByteArray();
 }
 private static String text(byte[] b){return new String(b,StandardCharsets.UTF_8);}
 static Profile read(InputStream source)throws Exception{
  if(source==null)throw new IOException("无法打开文件");
  Map<String,String> found=new HashMap<>();int entries=0;
  try(ZipInputStream zip=new ZipInputStream(new BufferedInputStream(source))){
   // Stop as soon as all four are present, the clients behind them are large.
   for(ZipEntry e;found.size()<4&&entries++<64&&(e=zip.getNextEntry())!=null;){
    String name=e.getName();name=name.substring(name.lastIndexOf('/')+1);
    if(!e.isDirectory()&&FILES.contains(name)&&!found.containsKey(name))found.put(name,text(limit(zip,65536)));
   }
  }
  if(entries<=1)throw new IOException("这不是 ZIP 文件，请选择面板导出的完整 ZIP");
  if(found.size()<4)throw new IOException("ZIP 里缺少设备配置，请在面板重新导出");
  Map<String,String> cfg=new HashMap<>();
  for(String l:found.get("frpc.toml").split("\r?\n")){Matcher m=LINE.matcher(l.trim());if(m.matches())cfg.put(m.group(1),m.group(2)!=null?m.group(2):m.group(3));}
  if(!"1".equals(cfg.get("metadatas.managed")))throw new IOException("这是旧版导出包，请在面板重新导出");
  JSONObject o=new JSONObject();
  o.put("id",cfg.get("user")).put("host",cfg.get("serverAddr")).put("port",cfg.get("serverPort")).put("token",cfg.get("auth.token"));
  o.put("ca",found.get("ca.crt")).put("cert",found.get("client.crt")).put("key",found.get("client.key"));
  return new Profile(o.toString().getBytes(StandardCharsets.UTF_8));
 }
 private static final String B45="0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:";
 private static byte[] decode45(String s)throws IOException{
  ByteArrayOutputStream out=new ByteArrayOutputStream();
  for(int i=0;i<s.length();i+=3){
   int n=0,len=Math.min(3,s.length()-i);
   for(int j=len-1;j>=0;j--){int v=B45.indexOf(s.charAt(i+j));require(v>=0);n=n*45+v;}
   require(len>1&&n<(len==3?65536:256));if(len==3)out.write(n>>8);out.write(n);
  }
  return out.toByteArray();
 }
 private static String armor(String kind,byte[] der){
  return "-----BEGIN "+kind+"-----\n"+Base64.getMimeEncoder(64,new byte[]{'\n'}).encodeToString(der)+"\n-----END "+kind+"-----\n";
 }
 private static byte[] take(DataInputStream in,int n)throws IOException{byte[] b=new byte[n];in.readFully(b);return b;}
 private static long stamp(DataInputStream in)throws IOException{return in.readInt()&0xffffffffL;}
 // The panel's QR code holds the whole identity, see identityCode in server/lan/qr.go.
 static Profile scan(String code)throws Exception{
  if(code==null||!code.startsWith("FRP3:"))throw new IOException("这不是面板的配置二维码，或面板与 APP 版本不一致");
  JSONObject o=new JSONObject();
  try(DataInputStream in=new DataInputStream(new ByteArrayInputStream(decode45(code.substring(5))))){
   String id=text(take(in,in.readUnsignedByte())),host=text(take(in,in.readUnsignedByte()));int port=in.readUnsignedShort();
   StringBuilder token=new StringBuilder();for(byte b:take(in,32))token.append(String.format(Locale.ROOT,"%02x",b));
   byte[] d=take(in,32),own=Der.point(take(in,33));
   byte[] s1=take(in,16);long f1=stamp(in),t1=stamp(in);byte[] g1=take(in,64);
   byte[] s2=take(in,16);long f2=stamp(in),t2=stamp(in);byte[] g2=take(in,64);
   int kind=in.readUnsignedByte();byte[] root=Der.point(take(in,33)),keyId=Der.keyId(root,kind);require(in.read()==-1);
   o.put("id",id).put("host",host).put("port",port).put("token",token.toString());
   o.put("ca",armor("CERTIFICATE",Der.cert(Der.tbs(Der.CA,s1,f1,t1,root,keyId,true),g1)));
   o.put("cert",armor("CERTIFICATE",Der.cert(Der.tbs(id,s2,f2,t2,own,keyId,false),g2))).put("key",armor("PRIVATE KEY",Der.key(d,own)));
  }catch(EOFException e){throw new IOException("二维码内容不完整，请在面板重新显示");}
  return new Profile(o.toString().getBytes(StandardCharsets.UTF_8));
 }
 Profile renew(String leaf)throws Exception{
  JSONObject o=new JSONObject(text(raw));o.put("cert",leaf);
  return restore(o.toString().getBytes(StandardCharsets.UTF_8));
 }
 static Profile restore(byte[] saved)throws Exception{return new Profile(saved);}
 // The generation comes only from encrypted local storage, never from an import.
 String adbAlias()throws Exception{
  String generation=new JSONObject(text(raw)).optString("adbGeneration");
  return "frp-mirror-adb-rsa"+(generation.isEmpty()?"":"-"+generation);
 }
 interface DeleteAlias {void delete(String alias)throws Exception;}
 Profile provisionAdb()throws Exception{
  JSONObject o=new JSONObject(text(raw));
  if(o.optBoolean("adbReady"))throw new IOException("ADB key unavailable");
  // Never generate over an existing alias, even on an ambiguous legacy lookup.
  o.put("adbGeneration",UUID.randomUUID().toString());o.put("adbReady",true);
  return restore(o.toString().getBytes(StandardCharsets.UTF_8));
 }
 Profile forStorage(Profile old)throws Exception{return forStorage(old,false);}
 Profile forStorage(Profile old,boolean clearing)throws Exception{
  JSONObject o=new JSONObject(text(raw));o.remove("retireAdb");
  if(!clearing&&sameIdentity(old)){
   JSONObject local=new JSONObject(text(old.raw));
   o.put("adbGeneration",local.optString("adbGeneration"));
   o.put("adbReady",local.optBoolean("adbReady"));
  }else{
   o.put("retireAdb",old==null?"frp-mirror-adb-rsa":old.adbAlias());
   o.put("adbGeneration",UUID.randomUUID().toString());o.put("adbReady",false);
  }
  return restore(o.toString().getBytes(StandardCharsets.UTF_8));
 }
 // Only retire an alias after the replacement is durably readable. Retrying is safe.
 Profile finishRetirement(DeleteAlias remove)throws Exception{
  JSONObject o=new JSONObject(text(raw));String alias=o.optString("retireAdb");
  if(alias.isEmpty())return this;
  if(alias.equals(adbAlias()))throw new IOException();
  remove.delete(alias);o.remove("retireAdb");
  return restore(o.toString().getBytes(StandardCharsets.UTF_8));
 }
 boolean sameIdentity(Profile other){
  return other!=null&&id.equals(other.id)&&key.equals(other.key)&&token.equals(other.token)&&ca.equals(other.ca);
 }
 private static void require(boolean ok)throws IOException{if(!ok)throw new IOException("配置内容不完整，请在面板重新导出");}
 private static String pem(JSONObject o,String k,String kind)throws Exception{
  String s=o.optString(k);require(s.startsWith("-----BEGIN "+kind+"-----\n")&&s.endsWith("-----END "+kind+"-----\n")&&s.length()<16384);return s;
 }
 private Profile(byte[] b)throws Exception{
  JSONObject o=new JSONObject(text(b));raw=b;
  id=o.optString("id");host=o.optString("host");port=o.optInt("port");token=o.optString("token");
  require(id.matches("[a-z][a-z0-9_-]{0,30}")&&host.matches("[A-Za-z0-9.:-]{1,253}")&&port>0&&port<=65535&&token.matches("[a-f0-9]{64}"));
  ca=pem(o,"ca","CERTIFICATE");cert=pem(o,"cert","CERTIFICATE");key=pem(o,"key","PRIVATE KEY");
 }
 String client(String ip){
  if(!ip.matches("[0-9A-Fa-f:.]+"))throw new IllegalArgumentException();
  return "serverAddr = \""+ip+"\"\nserverPort = "+port+"\nuser = \""+id+"\"\nauth.token = \""+token+"\"\nmetadatas.managed = \"1\"\n"+
   "loginFailExit = true\nlog.level = \"info\"\nlog.disablePrintColor = true\ntransport.dialServerTimeout = 10\ntransport.tls.enable = true\ntransport.tls.serverName = \"hub.frp.internal\"\n"+
   "transport.tls.certFile = \"client.crt\"\ntransport.tls.keyFile = \"client.key\"\ntransport.tls.trustedCaFile = \"ca.crt\"\n";
 }
 // The legacy line has no protocol: even a bare service name can be UDP.
 static Map<String,String> registrations(String line){
  String prefix="managed registrations: ";
  if(!line.startsWith(prefix))return null;
  Map<String,String> result=new HashMap<>();
  for(String item:line.substring(prefix.length()).split(" ")){
   int at=item.indexOf('=');
   if(at>0)result.put(item.substring(0,at),item.substring(at+1));
  }
  return result;
 }
 // Legacy publication list for fixed mode only.
 static Map<String,Integer> published(String line){
  Map<String,Integer> out=new LinkedHashMap<>();int at=line.indexOf("managed publish: ");if(at<0)return null;
  Matcher m=Pattern.compile("(?<![^ ])([^ =.]{1,62})=127\\.0\\.0\\.1:(\\d{1,5})(?= |$)").matcher(line.substring(at+17));
  while(m.find())out.put(m.group(1),Integer.parseInt(m.group(2)));return out;
 }
}

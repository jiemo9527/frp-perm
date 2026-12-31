package io.github.jiemo9527.frpwadb;
import java.io.*;
import java.net.*;
import java.nio.*;
import java.nio.charset.StandardCharsets;
import java.util.Collection;
final class AdbPort {
 // Check a discovered loopback listener, never an address supplied by another phone.
 // Stop at STLS: no authentication, keys or pairing codes in the app.
 static boolean verify(int port){
  if(port<1024||port>65535)return false;
  try(Socket s=new Socket()){
   s.connect(new InetSocketAddress("127.0.0.1",port),800);s.setSoTimeout(1200);
   byte[] banner="host::\0".getBytes(StandardCharsets.US_ASCII);
   int cnxn=0x4e584e43,sum=0;for(byte b:banner)sum+=b&255;
   s.getOutputStream().write(ByteBuffer.allocate(24+banner.length).order(ByteOrder.LITTLE_ENDIAN)
    .putInt(cnxn).putInt(0x01000001).putInt(1024*1024).putInt(banner.length).putInt(sum).putInt(~cnxn).put(banner).array());
   byte[] reply=new byte[24];new DataInputStream(s.getInputStream()).readFully(reply);
   ByteBuffer h=ByteBuffer.wrap(reply).order(ByteOrder.LITTLE_ENDIAN);
   return speaksTls(h.getInt(0),h.getInt(12),h.getInt(20));
  }catch(IOException|SecurityException e){return false;}
 }
 static boolean speaksTls(int command,int length,int magic){
  return command==0x534c5453&&length==0&&magic==~command;
 }
 // A lost service can still have a resolve or handshake in flight.
 private final java.util.Map<String,Integer> pending=new java.util.HashMap<>();
 private int serial,active,port;
 private String current;
 int found(String name){pending.put(name,++serial);return serial;}
 int confirm(String name,int id,int next){
  if(!pending.remove(name,id)||id<active)return port;
  if(next>0){current=name;active=id;port=next;}
  else if(name.equals(current)){current=null;port=0;}
  return port;
 }
 int lost(String name){
  pending.remove(name);if(name.equals(current)){current=null;port=0;}return port;
 }
 void reset(){pending.clear();port=0;current=null;}
 static String binding(String device,String saved,String service){
  return device!=null&&device.equals(saved)&&validName(service)?service:"";
 }
 static boolean validName(String name){
  if(name==null||name.isEmpty()||name.codePointCount(0,name.length())>31)return false;
  for(int i=0;i<name.length();){int c=name.codePointAt(i);
   if(!(c>='a'&&c<='z'||Character.UnicodeScript.of(c)==Character.UnicodeScript.HAN||i>0&&(c=='_'||c=='-'||c>='0'&&c<='9')))return false;
   i+=Character.charCount(c);
  }
  return true;
 }
 static final String TYPE="_adb-tls-connect._tcp";
 static int select(String type, InetAddress host, Collection<InetAddress> local, int port){
  if(!TYPE.equals(type)&&!(TYPE+".").equals(type))return 0;
  if(host==null||host.isLoopbackAddress()||host.isAnyLocalAddress()||host.isMulticastAddress()||!local.contains(host))return 0;
  return port>=1024&&port<=65535?port:0;
 }
}

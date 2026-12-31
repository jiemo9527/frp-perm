package io.github.jiemo9527.frpwadb;
import static org.junit.Assert.*;
import org.junit.Test;
import java.net.InetAddress;
import java.util.*;
public class AdbPortTest {
 @Test public void verifyOnlyTheLocalTlsService()throws Exception{
  try(java.net.ServerSocket listener=new java.net.ServerSocket(0,1,InetAddress.getByName("127.0.0.1"))){
   listener.setSoTimeout(1800);
   java.util.concurrent.FutureTask<Integer> peer=new java.util.concurrent.FutureTask<>(()->{
    try(java.net.Socket s=listener.accept()){
     s.setSoTimeout(1800);java.io.DataInputStream in=new java.io.DataInputStream(s.getInputStream());
     int cmd=Integer.reverseBytes(in.readInt());in.skipBytes(8);int len=Integer.reverseBytes(in.readInt());in.skipBytes(8);
     if(len<1||len>256)throw new java.io.IOException();in.readFully(new byte[len]);
     int tls=0x534c5453;s.getOutputStream().write(java.nio.ByteBuffer.allocate(24).order(java.nio.ByteOrder.LITTLE_ENDIAN)
      .putInt(tls).putInt(0x01000000).putInt(0).putInt(0).putInt(0).putInt(~tls).array());return cmd;
    }
   });new Thread(peer).start();
   assertTrue(AdbPort.verify(listener.getLocalPort()));assertEquals(0x4e584e43,(int)peer.get());
  }
 }
 @Test public void checksAdbTlsHello(){
  int tls=0x534c5453;
  assertTrue(AdbPort.speaksTls(tls,0,~tls));
  assertFalse(AdbPort.speaksTls(tls,1,~tls));
  assertFalse(AdbPort.speaksTls(0x48545541,0,~0x48545541));
  assertFalse(AdbPort.speaksTls(tls,0,0));
 }
 @Test public void lossAndLateResults(){
  AdbPort route=new AdbPort();int first=route.found("one");
  assertEquals(41001,route.confirm("one",first,41001));
  int second=route.found("two");assertEquals(42111,route.confirm("two",second,42111));
  assertEquals(42111,route.lost("one"));assertEquals(42111,route.confirm("one",first,41001));
  assertEquals(0,route.lost("two"));assertEquals(0,route.confirm("two",second,42111));
  int third=route.found("two");assertEquals(0,route.confirm("two",second,42111));
  assertEquals(45555,route.confirm("two",third,45555));route.reset();assertEquals(0,route.confirm("two",third,45555));
 }
 @Test public void serviceNameMustMatchThePanel(){
  for(String name:new String[]{"wadb","adb-调试_1","手机","测".repeat(31)})assertTrue(name,AdbPort.validName(name));
  for(String name:new String[]{"","WADB","1adb","wadb.udp","x y","手机\n","测".repeat(32)})assertFalse(name,AdbPort.validName(name));
 }
 @Test public void bindingIsPerDeviceAndExplicit(){
  assertEquals("",AdbPort.binding("alpha","beta","wadb"));
  assertEquals("",AdbPort.binding("alpha","alpha",""));
  assertEquals("",AdbPort.binding("alpha","alpha","bad.name"));
  assertEquals("无线调试",AdbPort.binding("alpha","alpha","无线调试"));
 }
 @Test public void onlyLocalTlsConnection()throws Exception{
  String type="_adb-tls-connect._tcp";
  InetAddress here=InetAddress.getByName("192.0.2.44"),other=InetAddress.getByName("192.0.2.45");
  List<InetAddress> local=Collections.singletonList(here);
  assertEquals(41723,AdbPort.select(type+".",here,local,41723));
  assertEquals(42000,AdbPort.select(type,here,local,42000));
  assertEquals(0,AdbPort.select(type,other,local,41723));
  assertEquals(0,AdbPort.select(type,null,local,41723));
  assertEquals(0,AdbPort.select(type,here,Collections.emptyList(),41723));
  for(String bad:new String[]{null,"_adb-tls-pairing._tcp","_adb._tcp",type+".other"})assertEquals(0,AdbPort.select(bad,here,local,41723));
  for(int bad:new int[]{-1,0,80,65536})assertEquals(0,AdbPort.select(type,here,local,bad));
 }
}

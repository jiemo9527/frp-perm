package io.github.jiemo9527.frpwadb;
import org.junit.Test;
import static org.junit.Assert.*;
public class MirrorTest {
 @Test public void snapshotOnly(){
  Visits v=new Visits(); String ok="phone.调试@127.20.0.2:22222";
  v.update(ok); assertEquals(1,v.list().length); Visits.Target first=v.list()[0];
  v.update(ok);assertSame(first,v.list()[0]);
  for(String bad:new String[]{"127.0.0.1:22222","localhost:80","127.20.256.1:22","127.20.0.0:1","127.20.2.255:2","127.20.0.2:0","127.20.0.2:65536","127.20.01.2:2","10.0.0.1:5555"}){
   v.update("phone.调试@"+bad);assertEquals(0,v.list().length);
  }
  v.update(ok);assertNotSame(first,v.list()[0]);v.update("");assertEquals(0,v.list().length);
 }
 @Test public void displayOnly(){
  Visits v=new Visits();String base="phone.调试@127.20.0.2:22222";
  v.update(base+" pc.rdp_tcp@127.20.2.3:3333 pc.远程桌面@127.20.2.3:3334");
  assertEquals(1,v.list().length);Visits.Target first=v.list()[0];
  assertEquals("调试 · phone",first.label);
  Visits.Target[] shown=v.list();String[] labels={first.label};
  assertTrue(v.matches(shown,labels));
  v.update(base+"#5a6i5Y6FIOaJi-acug");
  assertFalse(v.matches(shown,labels));
  assertSame(first,v.list()[0]);assertEquals("客厅 手机 · 调试",first.label);
  v.update("");assertNull(v.find(first.id));
 }
 @Test public void remoteNavigation(){
  for(int code:new int[]{4,3,187}){
   java.nio.ByteBuffer b=java.nio.ByteBuffer.wrap(Control.key(code));
   assertEquals(28,b.remaining());
   for(int action=0;action<2;action++){
    assertEquals(0,b.get());assertEquals(action,b.get());assertEquals(code,b.getInt());
    assertEquals(0,b.getLong());
   }
  }
 }
 @Test public void fitSafeArea(){
  assertArrayEquals(new int[]{360,640},Control.fit(360,730,576,1024));
  assertArrayEquals(new int[]{480,270},Control.fit(770,270,1024,576));
  assertArrayEquals(new int[]{180,320},Control.fit(770,320,576,1024));
 }
 @Test public void edgesAndWire(){
  byte[] down=Control.touch(0,100,50,200,100,1280,640);
  assertNotNull(down);assertEquals(32,down.length);
  java.nio.ByteBuffer b=java.nio.ByteBuffer.wrap(down);
  assertEquals(2,b.get());assertEquals(0,b.get());assertEquals(-2,b.getLong());
  assertEquals(640,b.getInt());assertEquals(320,b.getInt());assertEquals(1280,b.getShort());assertEquals(640,b.getShort());
  assertNull(Control.touch(0,-1,0,100,100,600,600));
  assertEquals(599,java.nio.ByteBuffer.wrap(Control.touch(1,122,12,100,100,600,600)).getInt(10));
  assertEquals(3,java.nio.ByteBuffer.wrap(Control.text("汉")).getInt(10));
 }
 @Test public void adbApproval()throws Exception{
  java.security.KeyPairGenerator gen=java.security.KeyPairGenerator.getInstance("RSA");gen.initialize(2048);
  java.security.KeyPair key=gen.generateKeyPair();
  byte[] pub=Adb.publicKey((java.security.interfaces.RSAPublicKey)key.getPublic());
  assertEquals(524,pub.length);
  assertEquals(64,pub[0]);
  java.io.ByteArrayOutputStream peer=new java.io.ByteArrayOutputStream(),out=new java.io.ByteArrayOutputStream();
  byte[] token=new byte[20];
  for(int i=0;i<2;i++)peer.write(packet("AUTH",1,token));
  peer.write(packet("CNXN",0x01000001,new byte[0]));
  Adb.login(new java.io.ByteArrayInputStream(peer.toByteArray()),out,key);
  java.nio.ByteBuffer data=java.nio.ByteBuffer.wrap(out.toByteArray()).order(java.nio.ByteOrder.LITTLE_ENDIAN);
  int start=24+data.getInt(12);assertEquals(2,data.getInt(start+4));
  javax.crypto.Cipher verify=javax.crypto.Cipher.getInstance("RSA/ECB/PKCS1Padding");
  verify.init(javax.crypto.Cipher.DECRYPT_MODE,key.getPublic());
  byte[] signed=verify.doFinal(data.array(),start+24,256);assertEquals(35,signed.length);
  assertArrayEquals(token,java.util.Arrays.copyOfRange(signed,15,35));
  assertEquals(3,data.getInt(start+280+4));
  assertTrue(out.toString("ISO-8859-1").contains(java.util.Base64.getEncoder().encodeToString(pub)));
 }
 static byte[] packet(String tag,int arg,byte[] body){
  java.nio.ByteBuffer b=java.nio.ByteBuffer.allocate(24+body.length).order(java.nio.ByteOrder.LITTLE_ENDIAN);
  b.put(tag.getBytes(java.nio.charset.StandardCharsets.US_ASCII));
  return b.putInt(arg).putInt(4096).putInt(body.length).putInt(0).putInt(~b.getInt(0)).put(body).array();
 }
 @Test(expected=java.io.IOException.class) public void noUnauthenticatedShell()throws Exception{
  Adb.login(new java.io.ByteArrayInputStream(packet("CNXN",0x01000001,new byte[0])),new java.io.ByteArrayOutputStream(),null);
 }
 @Test(timeout=4000) public void adbSync()throws Exception{
  java.io.PipedInputStream input=new java.io.PipedInputStream();
  java.io.PipedOutputStream remote=new java.io.PipedOutputStream(input);
  java.io.ByteArrayOutputStream sent=new java.io.ByteArrayOutputStream();
  try(MirrorLink link=new MirrorLink(input,sent,4096)){
   java.util.concurrent.FutureTask<Void> tx=new java.util.concurrent.FutureTask<>(()->{link.push("/test",new byte[]{1,2,3});return null;});
   new Thread(tx).start();
   while(sent.size()==0&&!tx.isDone())Thread.sleep(5);
   assertTrue(sent.toString("US-ASCII").contains("sync:"));
   byte[] ok=packet("OKAY",5,new byte[0]);java.nio.ByteBuffer.wrap(ok).order(java.nio.ByteOrder.LITTLE_ENDIAN).putInt(8,1);
   remote.write(ok);remote.flush();
   while(!sent.toString("US-ASCII").contains("DONE"))Thread.sleep(5);
   remote.write(ok);byte[] result=packet("WRTE",5,new byte[]{79,75,65,89,0,0,0,0});
   java.nio.ByteBuffer.wrap(result).order(java.nio.ByteOrder.LITTLE_ENDIAN).putInt(8,1);
   remote.write(result);remote.flush();tx.get();
   assertTrue(sent.toString("US-ASCII").contains("/test,33188DATA"));
  }
 }
 @Test public void packagedServer()throws Exception{
  byte[] bytes=java.nio.file.Files.readAllBytes(java.nio.file.Paths.get("src/main/assets/scrcpy-server-v3.3.4"));
  assertTrue(Video.valid(bytes));bytes[100]^=1;assertFalse(Video.valid(bytes));
 }
 @Test public void videoDimensions()throws Exception{
  byte[] header=java.nio.ByteBuffer.allocate(12).putInt(0x68323634).putInt(720).putInt(1280).array();
  int[] dim=Video.size(new java.io.DataInputStream(new java.io.ByteArrayInputStream(header)));
  assertArrayEquals(new int[]{720,1280},dim);
  header[4]=1;
  assertThrows(java.io.IOException.class,()->Video.size(new java.io.DataInputStream(new java.io.ByteArrayInputStream(header))));
 }
 @Test(timeout=6000) public void authorizedTransportToVideoAndControl()throws Exception{
  java.io.PipedInputStream input=new java.io.PipedInputStream(65536),requests=new java.io.PipedInputStream(65536);
  java.io.PipedOutputStream remote=new java.io.PipedOutputStream(input),output=new java.io.PipedOutputStream(requests);
  try(MirrorLink link=new MirrorLink(input,output,4096)){
   java.util.concurrent.CountDownLatch received=new java.util.concurrent.CountDownLatch(1);
   java.util.concurrent.FutureTask<Void> peer=new java.util.concurrent.FutureTask<>(()->{
    String abstractName=null;
    for(;;){
     Adb.Packet p=new Adb.Packet(requests);int id=p.a;
     if(p.tag.equals("OPEN")){
      String service=new String(p.data,"US-ASCII");
      if(id==1)assertEquals("sync:\0",service);
      if(id==2)assertTrue(service.contains("com.genymobile.scrcpy.Server 3.3.4 scid="));
      if(id==3){assertTrue(service.startsWith("localabstract:scrcpy_"));abstractName=service;}
      if(id==4)assertEquals(abstractName,service);
      Adb.send(remote,"OKAY",100+id,id,Adb.EMPTY);
      if(id==3)Adb.send(remote,"WRTE",103,3,new byte[]{0});
      if(id==4)Adb.send(remote,"WRTE",103,3,new byte[]{104,50,54,52,0,0,2,(byte)208,0,0,5,0});
     }else if(p.tag.equals("WRTE")){
      Adb.send(remote,"OKAY",100+id,id,Adb.EMPTY);
      if(id==1)Adb.send(remote,"WRTE",101,1,new byte[]{79,75,65,89,0,0,0,0});
      if(id==4){assertArrayEquals(Control.text("测试"),p.data);received.await(2,java.util.concurrent.TimeUnit.SECONDS);return null;}
     }
    }
   });
   Thread thread=new Thread(peer);thread.setDaemon(true);thread.start();
   assertArrayEquals(new int[]{720,1280},Video.size(link.start(new byte[]{1,2})));
   link.control.write(Control.text("测试"));received.countDown();peer.get();
  }finally{remote.close();output.close();requests.close();}
 }
}

package io.github.jiemo9527.frpwadb;

import java.io.*;
import java.net.*;
import java.nio.*;
import java.security.*;
import java.util.concurrent.*;
import org.junit.Test;
import static org.junit.Assert.*;

public class LatencyTest {
 @Test public void relativeClock(){
  Video.Timing stats=new Video.Timing();
  assertEquals(0,stats.drift(95000000,500000));
  assertEquals(40000,stats.drift(95030000,570000));
  assertEquals(0,stats.drift(95100000,590000));
  assertEquals(0,stats.drift(100,610000));
 }
 @Test public void newestDecodedOnly(){
  Video.Output batch=new Video.Output();
  assertEquals(-1,batch.accept(4,false));
  assertEquals(5,batch.accept(5,true));
  assertEquals(4,batch.accept(6,false));
  assertEquals(6,batch.latest);
 }
 private static byte[] credit(int n){return ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN).putInt(n).array();}
 private static int value(byte[] data){return ByteBuffer.wrap(data).order(ByteOrder.LITTLE_ENDIAN).getInt();}
 private long burst(KeyPair key,boolean modern)throws Exception{
  ByteArrayOutputStream reply=new ByteArrayOutputStream(),sent=new ByteArrayOutputStream();
  Adb.send(reply,"AUTH",1,0,new byte[20]);
  String features=modern?"shell_v2,delayed_ack":"not_delayed_ack";
  Adb.send(reply,"CNXN",0x01000001,65536,("device::features="+features+";x=y").getBytes("US-ASCII"));
  var session=Adb.login(new ByteArrayInputStream(reply.toByteArray()),sent,key);
  Adb.Packet hello=new Adb.Packet(new ByteArrayInputStream(sent.toByteArray()));
  assertEquals("host::features=delayed_ack",new String(hello.data,"US-ASCII"));
  try(ServerSocket server=new ServerSocket(0,1,InetAddress.getLoopbackAddress());
      Socket client=new Socket(server.getInetAddress(),server.getLocalPort());Socket peer=server.accept();
      MirrorLink link=new MirrorLink(client.getInputStream(),client.getOutputStream(),session)){
   peer.setTcpNoDelay(true);client.setTcpNoDelay(true);peer.setSoTimeout(2000);
   FutureTask<Long> sender=new FutureTask<>(()->{
    InputStream in=peer.getInputStream();OutputStream out=peer.getOutputStream();
    Adb.Packet open=new Adb.Packet(in);assertEquals("OPEN",open.tag);
    boolean window=open.b>0;
    Adb.send(out,"OKAY",9,open.a,window?credit(8):Adb.EMPTY);
    long start=System.nanoTime();
    for(int i=0;i<24;i++){
     byte[] payload=new byte[4096];payload[0]=(byte)i;
     Adb.send(out,"WRTE",9,open.a,payload);
     if(!window){assertEquals(0,new Adb.Packet(in).data.length);Thread.sleep(35);}
    }
    if(window){
     int total=0;
     while(total<24*4096){Adb.Packet ack=new Adb.Packet(in);assertEquals("OKAY",ack.tag);total+=value(ack.data);}
     Thread.sleep(35); // one RTT for the entire in-flight burst
     assertEquals(24*4096,total);
    }
    long elapsed=(System.nanoTime()-start)/1000000;
    assertEquals(modern,window);
    if(window){
     assertTrue(sent.toString("US-ASCII").contains("features=delayed_ack"));
     assertTrue(open.b>=24*4096);
     assertEquals(8,new Adb.Packet(in).data.length);
     Adb.send(out,"OKAY",9,open.a,credit(4));
     assertEquals(4,new Adb.Packet(in).data.length);
    }
    return elapsed;
   });new Thread(sender).start();
   MirrorLink.Channel stream=link.open("sync:",false);
   DataInputStream video=new DataInputStream(stream);
   for(int i=0;i<24;i++){byte[] block=new byte[4096];video.readFully(block);assertEquals(i,block[0]);}

   if(modern)stream.write(new byte[12]);
   return sender.get();
  }
 }
 @Test(timeout=10000) public void delayedAckBurst()throws Exception{
  KeyPairGenerator gen=KeyPairGenerator.getInstance("RSA");gen.initialize(2048);KeyPair key=gen.generateKeyPair();
  long classic=burst(key,false),window=burst(key,true);
  System.out.println("24 x 4096 bytes, 35ms per ACK round: classic="+classic+"ms window="+window+"ms");
  assertTrue(window<classic/2);
 }
}

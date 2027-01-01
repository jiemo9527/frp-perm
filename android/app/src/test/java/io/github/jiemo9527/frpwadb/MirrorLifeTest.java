package io.github.jiemo9527.frpwadb;
import org.junit.Test;
import static org.junit.Assert.*;

public class MirrorLifeTest {
 @Test public void pauseAfterFirstFragmentFinishesFrameBeforeRelease()throws Exception{
  MirrorLife life=start();int ticket=life.ticket();
  java.io.ByteArrayOutputStream out=new java.io.ByteArrayOutputStream();
  try(java.io.PipedInputStream in=new java.io.PipedInputStream();
      java.io.PipedOutputStream peer=new java.io.PipedOutputStream(in);
      MirrorLink link=new MirrorLink(in,out,new Adb.Session(4096,true))){
   MirrorLink.Channel channel=link.new Channel(true);
   java.io.ByteArrayOutputStream ack=new java.io.ByteArrayOutputStream();
   Adb.send(ack,"OKAY",3,1,new byte[]{0,64,0,0});
   channel.ready(new Adb.Packet(new java.io.ByteArrayInputStream(ack.toByteArray())));
   MirrorLife.Output output=new MirrorLife.Output((data,allowed)->channel.write(data,()->{
    boolean ok=allowed.getAsBoolean();if(data[0]==9)life.pause();return ok;
   }));
   output.send(life,ticket,Control.touch(0,1,1,2,2,20,20));
   byte[] text=Control.text("x".repeat(4096));output.send(life,ticket,text);
   output.send(life,life.ticket(),null);
   java.io.ByteArrayInputStream wire=new java.io.ByteArrayInputStream(out.toByteArray());
   assertEquals(0,new Adb.Packet(wire).data[1]);
   assertEquals(text.length,new Adb.Packet(wire).data.length+new Adb.Packet(wire).data.length);
   assertEquals(1,new Adb.Packet(wire).data[1]);assertEquals(0,wire.available());
   life.resume();out.reset();
   assertThrows(java.io.EOFException.class,()->channel.write(text,life::input,()->{
    if(out.size()>0)visits.update("");return life.live();
   }));
   assertEquals(4096+24,out.size());
  }
 }
 @Test public void releaseSentGestureOnceAcrossRepeatedCancellation()throws Exception{
  for(int mode=0;mode<3;mode++){
   MirrorLife life=start();int ticket=life.ticket();
   byte[] down=Control.touch(0,3,4,10,10,100,100);
   java.util.List<byte[]> sent=new java.util.ArrayList<>();
   MirrorLife.Output output=new MirrorLife.Output((data,allowed)->allowed.getAsBoolean()&&sent.add(data));
   output.send(life,ticket,down);
   output.send(life,ticket,Control.touch(2,5,6,10,10,100,100));
   if(mode==0)life.pause();else if(mode==1)life.picture(true);else life.detach();
   output.send(life,ticket,down);
   output.send(life,life.ticket(),null);
   life.resume();life.picture(false);life.attached=true;
   output.send(life,life.ticket(),null);
   assertEquals(3,sent.size());assertArrayEquals(Control.touch(1,5,6,10,10,100,100),sent.get(2));
   output.send(life,life.ticket(),down);visits.update("");
   output.send(life,life.ticket(),null);assertEquals(4,sent.size());
  }
 }
 private final Visits visits=new Visits();
 private final String line="phone.adb@127.20.0.1:5001";
 private MirrorLife start(){
  visits.update(line);
  MirrorLife life=new MirrorLife(visits,visits.list()[0]);
  life.visible=true;life.attached=true;life.resume();
  return life;
 }
 @Test public void noPipBackgroundKeepsLeaseAndLatestFrame(){
  MirrorLife life=start();
  life.pause();life.stop(false);life.attached=false;
  assertTrue(life.live());
  assertFalse(life.input());
  Video.Output frames=new Video.Output();
  for(int i=0;i<1000;i++)assertEquals(i-1,frames.accept(i,false));
  assertEquals(-1,life.present(frames));
  life.visible=true;life.resume();assertFalse(life.input());
  life.attached=true;assertTrue(life.input());
  assertEquals(999,life.present(frames));assertEquals(-1,life.present(frames));
 }
 @Test public void revokedEvenIfRegrantedBeforeNextFrame(){
  MirrorLife life=start();life.pause();life.stop(false);
  visits.update("");visits.update(line);
  life.visible=true;life.resume();
  assertFalse(life.live());assertFalse(life.input());
  Video.Output frames=new Video.Output();frames.accept(1,false);
  assertEquals(-1,life.present(frames));
 }
 @Test public void pipIsViewOnlyAndDismissalIsTerminal(){
  MirrorLife life=start();life.picture(true);
  assertFalse(life.input());life.pause();
  Video.Output frames=new Video.Output();frames.accept(7,false);
  assertEquals(7,life.present(frames));
  life.stop(false);life.picture(false);life.resume();
  assertFalse(life.live());
 }
 @Test public void expandInsteadOfDismiss(){
  MirrorLife life=start();life.pause();life.picture(true);life.picture(false);
  assertFalse(life.input());life.resume();assertTrue(life.input());
  life.stop(true);assertFalse(life.live());
 }
 @Test public void queuedInputCannotCrossPauseOrTunnelStop(){
  MirrorLife life=start();int ticket=life.ticket();assertTrue(life.allowed(ticket));
  life.pause();life.resume();assertFalse(life.allowed(ticket));
  int fresh=life.ticket();assertTrue(life.allowed(fresh));
  visits.update("");assertFalse(life.allowed(fresh));assertFalse(life.live());
 }
 @Test public void pauseDuringAdbCreditWaitDoesNotSendStaleTap()throws Exception{
  MirrorLife life=start();int ticket=life.ticket();
  java.io.ByteArrayOutputStream out=new java.io.ByteArrayOutputStream();
  try(java.io.PipedInputStream in=new java.io.PipedInputStream();
      java.io.PipedOutputStream peer=new java.io.PipedOutputStream(in);
      MirrorLink link=new MirrorLink(in,out,4096)){
   MirrorLink.Channel channel=link.new Channel(true);
   java.util.concurrent.FutureTask<Void> send=new java.util.concurrent.FutureTask<>(()->{
    channel.write(Control.key(3),()->life.allowed(ticket));return null;
   });
   Thread writer=new Thread(send);writer.setDaemon(true);writer.start();
   long until=System.nanoTime()+1000000000L;
   while(writer.getState()!=Thread.State.TIMED_WAITING&&System.nanoTime()<until)Thread.yield();
   assertEquals(Thread.State.TIMED_WAITING,writer.getState());
   life.pause();life.resume();
   java.io.ByteArrayOutputStream ack=new java.io.ByteArrayOutputStream();
   Adb.send(ack,"OKAY",3,1,Adb.EMPTY);
   channel.ready(new Adb.Packet(new java.io.ByteArrayInputStream(ack.toByteArray())));
   send.get(1,java.util.concurrent.TimeUnit.SECONDS);assertEquals(0,out.size());
   channel.write(Control.key(3));assertTrue(out.size()>0);
  }
 }
 @Test public void dismissalMayLeavePipBeforeStop(){
  MirrorLife life=start();life.pause();life.picture(true);life.picture(false);
  life.stop(false);assertFalse(life.live());
  life=start();life.pause();life.picture(true);life.picture(false);life.resume();
  life.pause();life.stop(false);assertTrue(life.live());
 }
 @Test public void pipInvalidatesCommandsEvenWithoutPause(){
  MirrorLife life=start();int ticket=life.ticket();
  life.picture(true);life.picture(false);
  assertFalse(life.allowed(ticket));assertTrue(life.input());
 }
}
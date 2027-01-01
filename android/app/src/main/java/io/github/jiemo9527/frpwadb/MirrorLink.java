package io.github.jiemo9527.frpwadb;
import java.io.*;
import java.util.*;
import java.nio.*;
import java.util.concurrent.*;
import static java.nio.charset.StandardCharsets.US_ASCII;

// One authenticated transport. Stream ids are never reused, including failed opens.
final class MirrorLink implements AutoCloseable {
 private final InputStream in;
 private final OutputStream out;
 private final int chunk;
 final boolean window;
 private static final int WINDOW=128*1024;
 private final Map<Integer,Channel> streams=new ConcurrentHashMap<>();
 private int next;
 private volatile boolean closed;
 MirrorLink(InputStream in,OutputStream out,int chunk){
  this(in,out,new Adb.Session(chunk,false));
 }
 MirrorLink(InputStream in,OutputStream out,Adb.Session session){
  this.in=in;this.out=out;chunk=session.chunk;window=session.window;
  new Thread(this::pump,"mirror-adb").start();
 }
 private void pump(){
  try{
   while(!closed){
    Adb.Packet p=new Adb.Packet(in);
    Channel c=streams.get(p.b);
    if(c==null)continue;
    if(p.tag.equals("CLSE")){
     streams.remove(p.b);c.finish();
     if(c.remote!=0)Adb.send(out,"CLSE",p.b,p.a,Adb.EMPTY);
    }else if(p.tag.equals("OKAY")&&p.a!=0){
     if(c.remote!=0&&p.a!=c.remote)throw new IOException();
     c.ready(p);
    }else if(p.tag.equals("WRTE")&&p.a==c.remote&&p.a!=0){
     c.receive(p.data);
    }else throw new IOException();
   }
  }catch(IOException ignored){}finally{close();}
 }
 @Override public void close(){
  closed=true;
  for(Channel c:streams.values())c.finish();
  try{in.close();}catch(IOException ignored){}
 }
 final class Channel extends InputStream {
  final int local=++next;
  final boolean discard;
  // adbd may cross zero by one whole WRTE. Cap by bytes, not packet count.
  private final byte[] buffer;
  private int head,used;
  private long credit;
  private boolean pending;
  volatile boolean ended;
  volatile int remote;
  Channel(boolean discard){this.discard=discard;buffer=discard?null:new byte[WINDOW+1024*1024];}
  synchronized void finish(){ended=true;notifyAll();}
  synchronized void ready(Adb.Packet p)throws IOException{
   if(p.data.length!=(window?4:0))throw new IOException();
   remote=p.a;
   if(window)credit+=ByteBuffer.wrap(p.data).order(ByteOrder.LITTLE_ENDIAN).getInt();
   else credit=chunk;
   notifyAll();
  }
  synchronized void waitAck()throws Exception{
   long until=System.nanoTime()+TimeUnit.SECONDS.toNanos(10);
   while(!ended&&!closed&&credit<=0){
    long left=until-System.nanoTime();if(left<=0)throw new IOException();
    TimeUnit.NANOSECONDS.timedWait(this,left);
   }
   if(ended||closed)throw new EOFException();
  }
  void write(byte[] data)throws Exception{write(data,()->true);}
  boolean write(byte[] data,java.util.function.BooleanSupplier allowed)throws Exception{
   return write(data,allowed,()->true);
  }
  boolean write(byte[] data,java.util.function.BooleanSupplier allowed,java.util.function.BooleanSupplier lease)throws Exception{
   for(int pos=0;pos<data.length;){
    int n;
    synchronized(this){
     waitAck();n=(int)Math.min(credit,Math.min(chunk,data.length-pos));
     credit=window?credit-n:0;
    }
    synchronized(out){
     // Credit and the shared ADB socket can both block across onPause.
     // Once committed, finish this framed message before the release barrier.
     if(!lease.getAsBoolean())throw new EOFException();
     if(pos==0&&!allowed.getAsBoolean()){
      synchronized(this){credit=window?credit+n:chunk;}
      return false;
     }
     Adb.send(out,"WRTE",local,remote,Arrays.copyOfRange(data,pos,pos+n));pos+=n;
    }
   }
   return true;
  }
  private void acknowledge(int bytes)throws IOException{
   byte[] amount=window?ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN).putInt(bytes).array():Adb.EMPTY;
   Adb.send(out,"OKAY",local,remote,amount);
  }
  void receive(byte[] data)throws IOException{
   if(!discard&&data.length>0){
    synchronized(this){
     if(ended)return;
     if(data.length>buffer.length-used)throw new IOException();
     int tail=(head+used)%buffer.length,n=Math.min(data.length,buffer.length-tail);
     System.arraycopy(data,0,buffer,tail,n);System.arraycopy(data,n,buffer,0,data.length-n);
     used+=data.length;notifyAll();
     // Legacy peers need prompt OKAY. Withhold one if the reader falls behind.
     if(window||used>=WINDOW){pending=true;return;}
    }
   }
   acknowledge(data.length);
  }
  @Override public int read()throws IOException{
   byte[] one=new byte[1];return read(one,0,1)<0?-1:one[0]&255;
  }
  @Override public int read(byte[] dst,int offset,int len)throws IOException{
   if(len==0)return 0;
   int n;boolean ack;
   synchronized(this){
    while(!ended&&!closed&&used==0){
     try{wait();}catch(InterruptedException e){throw new InterruptedIOException();}
    }
    if(closed||used==0)return -1;
    n=Math.min(len,used);int first=Math.min(n,buffer.length-head);
    System.arraycopy(buffer,head,dst,offset,first);System.arraycopy(buffer,0,dst,offset+first,n-first);
    used-=n;head=(head+n)%buffer.length;
    ack=!ended&&(window||pending&&used<WINDOW);
    if(ack)pending=false;
   }
   if(ack)acknowledge(n);
   return n;
  }
  @Override public void close()throws IOException{
   if(streams.remove(local)!=null&&remote!=0&&!closed)Adb.send(out,"CLSE",local,remote,Adb.EMPTY);
   finish();
  }
 }
 Channel open(String service,boolean discard)throws Exception{
  Channel c=new Channel(discard);streams.put(c.local,c);
  if(closed)throw new EOFException();
  Adb.send(out,"OPEN",c.local,window?WINDOW:0,(service+"\0").getBytes(US_ASCII));
  c.waitAck();return c;
 }
 private static void field(DataOutputStream d,String type,int length)throws IOException{
  d.writeBytes(type);d.writeInt(Integer.reverseBytes(length));
 }
 void push(String path,byte[] data)throws Exception{
  try(Channel sync=open("sync:",false)){
   ByteArrayOutputStream buf=new ByteArrayOutputStream();DataOutputStream d=new DataOutputStream(buf);
   String file=path+",33188";field(d,"SEND",file.length());d.writeBytes(file);
   for(int pos=0;pos<data.length;pos+=65536){
    int n=Math.min(65536,data.length-pos);field(d,"DATA",n);d.write(data,pos,n);
   }
   field(d,"DONE",(int)(System.currentTimeMillis()/1000));sync.write(buf.toByteArray());
   if(new DataInputStream(sync).readLong()!=0x4f4b415900000000L)throw new IOException();
  }
 }
 Channel control;
 DataInputStream start(byte[] server)throws Exception{
  String id=String.format(Locale.ROOT,"%08x",new java.security.SecureRandom().nextInt()&0x7fffffff);
  String path="/data/local/tmp/frp-"+id+".jar";
  push(path,server);
  Channel shell=open("shell:CLASSPATH="+path+" app_process / com.genymobile.scrcpy.Server 3.3.4 scid="+id+
    " tunnel_forward=true audio=false send_device_meta=false clipboard_autosync=false max_size=1024 max_fps=30 video_bit_rate=1500000",true);
  String service="localabstract:scrcpy_"+id;
  for(int i=0;i<50&&!closed&&!shell.ended;i++){
   Thread.sleep(120);
   Channel video;
   try{video=open(service,false);}catch(IOException e){continue;}
   if(video.read()!=0)throw new IOException();
   control=open(service,true);
   return new DataInputStream(new BufferedInputStream(video,65536));
  }
  throw new IOException();
 }
}
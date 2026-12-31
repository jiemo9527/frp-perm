package io.github.jiemo9527.frpwadb;
import android.app.*;
import android.content.Context;
import android.content.Intent;
import android.os.IBinder;
import java.io.*;
import java.net.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.Map;

public final class TunnelService extends Service {
 static volatile boolean active;
 static volatile int detected;
 private AdbDiscovery discovery;
 private String autoName="";
 private int discovered;
 private AutoStatus auto;
 static String selection(Context context,String device){
  android.content.SharedPreferences prefs=context.getSharedPreferences("adb",MODE_PRIVATE);
  return AdbPort.binding(device,prefs.getString("device",""),prefs.getString("service",""));
 }
 private void startDiscovery(){
  if(stopping||discovery!=null)return;
  discovery=new AdbDiscovery(this,this::onPort);discovery.start();
 }
 private void stopDiscovery(){
  if(discovery!=null){discovery.close();discovery=null;}
  discovered=detected=0;
 }
 private synchronized void onPort(int port){
  if(stopping)return;
  discovered=port;
  if(auto!=null&&proc.isAlive()){
   try{sendPort(proc,port);}catch(IOException e){proc.destroyForcibly();return;}
   auto.port(port);
  }
 }
 private static void sendPort(Process child,int port)throws IOException{
  OutputStream out=child.getOutputStream();out.write((Integer.toString(port)+"\n").getBytes(StandardCharsets.US_ASCII));out.flush();
 }
 static volatile String state="未启动";
 private static final String CH="wadb";
 private volatile boolean stopping;
 private Process proc;
 private Notification notice(String text){
  int flags=PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT;
  PendingIntent open=PendingIntent.getActivity(this,1,new Intent(this,MainActivity.class),flags);
  PendingIntent end=PendingIntent.getService(this,2,new Intent(this,TunnelService.class).setAction("stop"),flags);
  return new Notification.Builder(this,CH).setSmallIcon(R.drawable.ic_link).setContentTitle("FRP · WADB 被控端").setContentText(text).setContentIntent(open).setOngoing(true).setOnlyAlertOnce(true).setVisibility(Notification.VISIBILITY_PRIVATE).addAction(new Notification.Action.Builder(android.R.drawable.ic_media_pause,"停止",end).build()).build();
 }
 private void display(String msg,int port){
  if(!stopping&&active){detected=port;state=msg;getSystemService(NotificationManager.class).notify(81,notice(msg));}
 }
 private void status(String msg){getMainExecutor().execute(()->display(msg,0));}
 @Override public int onStartCommand(Intent i,int flags,int seq){
  if(i==null||!"start".equals(i.getAction())){halt();return START_NOT_STICKY;}
  if(active)return START_NOT_STICKY;
  NotificationManager nm=getSystemService(NotificationManager.class);
  nm.createNotificationChannel(new NotificationChannel(CH,"WADB 运行状态",NotificationManager.IMPORTANCE_LOW));
  if(!nm.areNotificationsEnabled()||nm.getNotificationChannel(CH).getImportance()==NotificationManager.IMPORTANCE_NONE){state="请允许通知后再启动";stopSelf();return START_NOT_STICKY;}
  detected=0;active=true;state="正在启动…";startForeground(81,notice(state));new Thread(this::work,"wadb-client").start();return START_NOT_STICKY;
 }
 private void work(){
  File dir=new File(getCacheDir(),"session");String result="启动失败，请重新导入配置";
  try{
   for(int wait=2;!stopping;wait=Math.min(wait*2,60)){
    Profile p=Vault.load(this);if(p==null)return;
    autoName=selection(this,p.id);
    if(!autoName.isEmpty())getMainExecutor().execute(this::startDiscovery);
    long began=System.currentTimeMillis();
    // Resolve again on every attempt, home addresses change.
    String ip=null;try{ip=InetAddress.getByName(p.host).getHostAddress();}catch(IOException e){status("无法解析接入地址，稍后重试…");}
    if(ip!=null){
     result="客户端无法启动，请检查系统兼容性";if(!dir.isDirectory()&&!dir.mkdir())return;
     write(dir,"ca.crt",p.ca);write(dir,"client.crt",p.cert);write(dir,"client.key",p.key);write(dir,"frpc.toml",p.client(ip,!autoName.isEmpty()));
     status("正在连接服务器…");
     if(run(dir,p))return;
    }
    if(System.currentTimeMillis()-began>60000)wait=2;
    for(int i=0;i<wait*5&&!stopping;i++)Thread.sleep(200);
   }
  }catch(Exception ignored){}finally{
   synchronized(this){if(proc!=null&&proc.isAlive())proc.destroyForcibly();}
   cleanup(dir);final String end=result;getMainExecutor().execute(()->{stopDiscovery();if(!stopping)state=end;active=false;stopForeground(STOP_FOREGROUND_REMOVE);stopSelf();});
  }
 }
 // Returns true when retrying cannot help.
 private boolean run(File dir,Profile session)throws IOException{
  Files.deleteIfExists(new File(dir,"client.crt.saved").toPath());
  File bin=new File(getApplicationInfo().nativeLibraryDir,"libfrpc.so");
  synchronized(this){if(stopping)return true;ProcessBuilder pb=new ProcessBuilder(bin.getAbsolutePath(),"-c","frpc.toml").directory(dir).redirectErrorStream(true);pb.environment().put("FRP_WADB_PARENT","1");
   pb.environment().put("FRP_WADB_AUTO_SERVICE",autoName);proc=pb.start();
   if(!autoName.isEmpty()){
    sendPort(proc,discovered);
    auto=new AutoStatus(autoName,discovered,getMainExecutor(),this::display);
   }
  }
  int failures=0;
  try(BufferedReader reader=new BufferedReader(new InputStreamReader(proc.getInputStream(),StandardCharsets.UTF_8))){
   for(String l;!stopping&&(l=reader.readLine())!=null;){
    if(l.equals("managed certificate: persist")){
     try(InputStream in=new FileInputStream(new File(dir,"client.crt"))){
      String cert=new String(Profile.limit(in,16384),StandardCharsets.UTF_8);
      Vault.renew(this,session,cert);
      write(dir,"client.crt.saved",cert);
     }catch(Exception e){status("证书保存失败，稍后重试…");}
     continue;
    }
    if(auto!=null)auto.line(l);
    else{
     Map<String,Integer> ports=Profile.published(l);
     if(ports!=null)status(describe(ports));
     else if(l.contains("start error"))status("服务注册失败，请在面板检查服务");
     else if(l.contains("connect to server error"))status("连接中断，正在重连…");
    }
    if(l.contains("login to server success"))failures=0;
    else if(l.contains("connect to server error")&&++failures>=3)break;
   }
  }finally{synchronized(this){
   if(auto!=null){auto.close();auto=null;}
   if(proc.isAlive())proc.destroyForcibly();
  }}
  if(!stopping)status("未连上服务器，稍后重试…");
  return stopping;
 }
 private static String describe(Map<String,Integer> ports){
  if(ports.isEmpty())return "已连接。面板还没有给本机添加服务";
  StringBuilder ok=new StringBuilder(),bad=new StringBuilder();
  for(Map.Entry<String,Integer> e:ports.entrySet()){
   try(Socket s=new Socket()){s.connect(new InetSocketAddress("127.0.0.1",e.getValue()),1500);ok.append(' ').append(e.getKey()).append(':').append(e.getValue());}
   catch(IOException x){bad.append(' ').append(e.getKey()).append(':').append(e.getValue());}
  }
  return bad.length()==0?"已连接 ·"+ok:"已连接，但手机没有监听"+bad+"。请打开无线调试或在面板改端口";
 }
 private static void write(File d,String name,String text)throws IOException{Files.write(new File(d,name).toPath(),text.getBytes(StandardCharsets.UTF_8));}
 static void cleanup(File d){for(String f:new String[]{"client.key","client.crt","client.crt.saved","ca.crt","frpc.toml"})new File(d,f).delete();d.delete();}
 private synchronized void halt(){stopping=true;stopDiscovery();state="已停止";if(proc!=null&&proc.isAlive())proc.destroyForcibly();if(!active)stopSelf();}
 @Override public void onTimeout(int id,int type){halt();stopSelf();}
 @Override public void onTaskRemoved(Intent root){halt();stopSelf();}
 @Override public void onDestroy(){if(active)halt();super.onDestroy();}
 @Override public IBinder onBind(Intent i){return null;}
}

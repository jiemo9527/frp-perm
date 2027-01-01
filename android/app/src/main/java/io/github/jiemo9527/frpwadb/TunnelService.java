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
 static final Visits visits=new Visits();
 static volatile boolean active;
 static volatile String state="未启动";
 private static final String CH="wadb";
 // Main-thread registration: the foreground notification follows the active lease.
 private static TunnelService current;
 private Runnable exitMirror;
 private int mirrorId;
 static boolean mirroring(){return current!=null&&current.exitMirror!=null;}
 static boolean registerMirror(Runnable exit){
  TunnelService service=current;
  if(service==null||service.stopping||mirroring()||!service.notificationsAllowed())return false;
  service.exitMirror=exit;service.mirrorId=new java.security.SecureRandom().nextInt();
  service.display(state);return true;
 }
 static void unregisterMirror(Runnable exit){
  if(current!=null&&current.exitMirror==exit){current.exitMirror=null;current.display(state);}
 }
 private boolean notificationsAllowed(){
  NotificationManager nm=getSystemService(NotificationManager.class);
  NotificationChannel channel=nm.getNotificationChannel(CH);
  return nm.areNotificationsEnabled()&&channel!=null&&channel.getImportance()!=NotificationManager.IMPORTANCE_NONE;
 }
 static boolean mirrorVisible(){return mirroring()&&current.notificationsAllowed();}
 private volatile boolean stopping;
 private Process proc;
 private Notification notice(String text){
  int flags=PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT;
  if(exitMirror!=null){
   PendingIntent back=PendingIntent.getActivity(this,3,new Intent(this,MirrorActivity.class),flags);
   PendingIntent exit=PendingIntent.getService(this,mirrorId,new Intent(this,TunnelService.class)
     .setAction("exit-mirror").putExtra("id",mirrorId),flags);
   Notification.Builder builder=new Notification.Builder(this,CH).setSmallIcon(R.drawable.ic_link)
    .setContentTitle("FRP · 正在投屏").setContentText("点按返回投屏，切换应用不会断开")
    .setContentIntent(back).setDeleteIntent(exit).setOngoing(true).setOnlyAlertOnce(true).setVisibility(Notification.VISIBILITY_PRIVATE)
    .addAction(new Notification.Action.Builder(android.R.drawable.ic_media_pause,"退出投屏",exit).build());
   if(android.os.Build.VERSION.SDK_INT>=31)builder.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
   return builder.build();
  }
  PendingIntent open=PendingIntent.getActivity(this,1,new Intent(this,MainActivity.class),flags);
  PendingIntent end=PendingIntent.getService(this,2,new Intent(this,TunnelService.class).setAction("stop"),flags);
  return new Notification.Builder(this,CH).setSmallIcon(R.drawable.ic_link).setContentTitle("FRP · WADB").setContentText(text).setContentIntent(open).setOngoing(true).setOnlyAlertOnce(true).setVisibility(Notification.VISIBILITY_PRIVATE).addAction(new Notification.Action.Builder(android.R.drawable.ic_media_pause,"停止",end).build()).build();
 }
 private void display(String msg){
  if(!stopping&&active){state=msg;getSystemService(NotificationManager.class).notify(81,notice(msg));}
 }
 private void status(String msg){getMainExecutor().execute(()->display(msg));}
 @Override public int onStartCommand(Intent i,int flags,int seq){
  if(i!=null&&"exit-mirror".equals(i.getAction())){
   if(exitMirror!=null&&i.getIntExtra("id",0)==mirrorId)exitMirror.run();
   if(!active)stopSelf();return START_NOT_STICKY;
  }
  if(i==null||!"start".equals(i.getAction())){halt();return START_NOT_STICKY;}
  if(active)return START_NOT_STICKY;
  if(i.hasExtra("revision")&&i.getLongExtra("revision",-1)!=Vault.revision){stopSelf();return START_NOT_STICKY;}
  NotificationManager nm=getSystemService(NotificationManager.class);
  nm.createNotificationChannel(new NotificationChannel(CH,"WADB 运行状态",NotificationManager.IMPORTANCE_LOW));
  if(!nm.areNotificationsEnabled()||nm.getNotificationChannel(CH).getImportance()==NotificationManager.IMPORTANCE_NONE){state="请允许通知后再启动";stopSelf();return START_NOT_STICKY;}
  current=this;active=true;state="正在启动…";startForeground(81,notice(state));new Thread(this::work,"wadb-client").start();return START_NOT_STICKY;
 }
 private void work(){
  File dir=new File(getCacheDir(),"session");String result="启动失败，请重新导入配置";
  try{
   for(int wait=2;!stopping;wait=Math.min(wait*2,60)){
    Profile p=Vault.load(this);if(p==null)return;
    long began=System.currentTimeMillis();
    // Resolve again on every attempt, home addresses change.
    String ip=null;try{ip=InetAddress.getByName(p.host).getHostAddress();}catch(IOException e){status("无法解析接入地址，稍后重试…");}
    if(ip!=null){
     result="客户端无法启动，请检查系统兼容性";if(!dir.isDirectory()&&!dir.mkdir())return;
     write(dir,"ca.crt",p.ca);write(dir,"client.crt",p.cert);write(dir,"client.key",p.key);write(dir,"frpc.toml",p.client(ip));
     status("正在连接服务器…");
     if(run(dir,p))return;
    }
    if(System.currentTimeMillis()-began>60000)wait=2;
    for(int i=0;i<wait*5&&!stopping;i++)Thread.sleep(200);
   }
  }catch(Exception ignored){}finally{
   synchronized(this){if(proc!=null&&proc.isAlive())proc.destroyForcibly();}
   cleanup(dir);final String end=result;getMainExecutor().execute(()->{if(!stopping)state=end;active=false;stopForeground(STOP_FOREGROUND_REMOVE);stopSelf();});
  }
 }
 // Returns true when retrying cannot help.
 private boolean run(File dir,Profile session)throws IOException{
  Files.deleteIfExists(new File(dir,"client.crt.saved").toPath());
  String marker=java.util.UUID.randomUUID().toString();
  File bin=new File(getApplicationInfo().nativeLibraryDir,"libfrpc.so");
  synchronized(this){if(stopping)return true;ProcessBuilder pb=new ProcessBuilder(bin.getAbsolutePath(),"-c","frpc.toml").directory(dir).redirectErrorStream(true);pb.environment().put("FRP_WADB_PARENT","1");
   pb.environment().put("FRP_VISIT_MARKER",marker);
   proc=pb.start();
  }
  int failures=0;
  try(BufferedReader reader=new BufferedReader(new InputStreamReader(proc.getInputStream(),StandardCharsets.UTF_8))){
   for(String l;!stopping&&(l=reader.readLine())!=null;){
    if(l.startsWith(marker+" ")){
     synchronized(this){if(!stopping)visits.update(l.substring(marker.length()+1));}
     continue;
    }
    if(l.equals("managed certificate: persist")){
     try(InputStream in=new FileInputStream(new File(dir,"client.crt"))){
      String cert=new String(Profile.limit(in,16384),StandardCharsets.UTF_8);
      Vault.renew(this,session,cert);
      write(dir,"client.crt.saved",cert);
     }catch(Exception e){status("证书保存失败，稍后重试…");}
     continue;
    }
     Map<String,Integer> ports=Profile.published(l);
     if(ports!=null)status(describe(ports));
     else if(l.contains("start error"))status("服务注册失败，请在面板检查服务");
     else if(l.contains("connect to server error"))status("连接中断，正在重连…");
    if(l.contains("login to server success"))failures=0;
    else if(l.contains("connect to server error")&&++failures>=3)break;
   }
  }finally{synchronized(this){
   visits.update("");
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
 private synchronized void halt(){stopping=true;visits.update("");if(exitMirror!=null)exitMirror.run();state="已停止";if(proc!=null&&proc.isAlive())proc.destroyForcibly();if(!active)stopSelf();}
 @Override public void onTimeout(int id,int type){halt();stopSelf();}
 @Override public void onTaskRemoved(Intent root){halt();stopSelf();}
 @Override public void onDestroy(){if(active)halt();if(current==this)current=null;super.onDestroy();}
 @Override public IBinder onBind(Intent i){return null;}
}
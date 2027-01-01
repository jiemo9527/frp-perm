package io.github.jiemo9527.frpwadb;
import android.app.*;
import android.graphics.Color;
import android.media.*;
import android.os.*;
import android.view.*;
import android.widget.*;
import java.io.*;
import java.net.*;
import java.security.*;
import java.util.concurrent.*;

public final class MirrorActivity extends Activity implements SurfaceHolder.Callback {
 private final Handler ui=new Handler(Looper.getMainLooper());
 private final Socket socket=new Socket(Proxy.NO_PROXY);
 private record Command(int ticket,byte[] data){}
 private MirrorLife life;
 private AlertDialog dialog;
 private boolean autoPip;
 private final Runnable exit=()->end(null);
 private final BlockingQueue<Command> commands=new ArrayBlockingQueue<>(64);
 private Visits.Target target;
 private FrameLayout frame;
 private SurfaceView screen;
 private TextView status;
 private LinearLayout root,bar;
 private Button paste;
 private boolean side;
 private volatile boolean stopped;
 private volatile Thread writer,drain;
 private int width,height;
 private boolean drag;
 private int pointer;
 private final Runnable timeout=()->end("连接超时，请检查 ADB 服务和目标手机授权");
 private boolean live(){return !stopped&&life.live();}
 private final Runnable guard=new Runnable(){public void run(){
  if(!live())end("访问已结束");
  else if(!TunnelService.mirrorVisible())end("投屏需要开启通知");
  else ui.postDelayed(this,250);
 }};
 @Override protected void onCreate(Bundle state){
  super.onCreate(state);
  target=TunnelService.visits.find(getIntent().getStringExtra("lease"));
  life=new MirrorLife(TunnelService.visits,target);
  if(state!=null||!live()||!TunnelService.registerMirror(exit)){end(null);return;}
  getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON|WindowManager.LayoutParams.FLAG_SECURE);
  if(Build.VERSION.SDK_INT>=30)getWindow().setDecorFitsSystemWindows(false);
  else getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_LAYOUT_STABLE|
    View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN|View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
  root=new LinearLayout(this);root.setBackgroundColor(0xff111b25);
  root.setOnApplyWindowInsetsListener((v,insets)->{
   if(life.pip){v.setPadding(0,0,0,0);return insets;}
   android.graphics.Insets safe=insets.getSystemWindowInsets(),gestures=insets.getSystemGestureInsets();
   if(Build.VERSION.SDK_INT>=30)safe=insets.getInsetsIgnoringVisibility(WindowInsets.Type.systemBars()|
     WindowInsets.Type.displayCutout()|WindowInsets.Type.systemGestures());
   DisplayCutout cut=insets.getDisplayCutout();
   v.setPadding(Math.max(Math.max(safe.left,gestures.left),cut==null?0:cut.getSafeInsetLeft())+dp(6),
    Math.max(Math.max(safe.top,gestures.top),cut==null?0:cut.getSafeInsetTop())+dp(8),
    Math.max(Math.max(safe.right,gestures.right),cut==null?0:cut.getSafeInsetRight())+dp(6),
    Math.max(Math.max(safe.bottom,gestures.bottom),cut==null?0:cut.getSafeInsetBottom())+dp(8));
   return insets;
  });
  frame=new FrameLayout(this);frame.setBackgroundColor(Color.BLACK);
  screen=new SurfaceView(this);screen.setSecure(true);frame.addView(screen,new FrameLayout.LayoutParams(-1,-1,Gravity.CENTER));
  screen.getHolder().addCallback(this);
  screen.setOnTouchListener(this::touch);
  status=new TextView(this);status.setTextColor(Color.WHITE);status.setGravity(Gravity.CENTER);
  status.setText(target.label+"\n正在连接，请在目标手机确认 ADB 授权…");
  frame.addView(status,new FrameLayout.LayoutParams(-1,-2,Gravity.CENTER));
  bar=new LinearLayout(this);root.addView(bar);root.addView(frame);
  action("返回",KeyEvent.KEYCODE_BACK);action("主页",KeyEvent.KEYCODE_HOME);
  action("最近任务",KeyEvent.KEYCODE_APP_SWITCH);paste=action("文字",0);action("退出",-1);
  arrange(false);
  root.addOnLayoutChangeListener((v,l,t,r,b,ol,ot,or,ob)->{
   int w=r-l-v.getPaddingLeft()-v.getPaddingRight(),h=b-t-v.getPaddingTop()-v.getPaddingBottom();
   boolean rail=w>h&&h>=dp(250);
   if(rail!=side)arrange(rail);
  });
  frame.addOnLayoutChangeListener((v,l,t,r,b,ol,ot,or,ob)->fit(width,height));
  setContentView(root);ui.post(guard);ui.postDelayed(timeout,90000);
 }
 private int dp(int n){return Math.round(n*getResources().getDisplayMetrics().density);}
 private Button action(String title,int code){
  Button button=new Button(this){
   private int ticket;
   @Override public boolean dispatchTouchEvent(MotionEvent event){
    if(event.getActionMasked()==MotionEvent.ACTION_DOWN)ticket=life.ticket();
    return super.dispatchTouchEvent(event);
   }
   @Override public boolean onKeyDown(int key,KeyEvent event){
    if(event.getRepeatCount()==0)ticket=life.ticket();
    return super.onKeyDown(key,event);
   }
   @Override public boolean performClick(){
    return (code<0||life.allowed(ticket))&&super.performClick();
   }
   @Override public boolean performAccessibilityAction(int action,Bundle args){
    if(action==android.view.accessibility.AccessibilityNodeInfo.ACTION_CLICK)ticket=life.ticket();
    return super.performAccessibilityAction(action,args);
   }
  };
  button.setText(title);button.setAllCaps(false);
  button.setContentDescription(code<0?"退出投屏":"远端"+title);button.setEnabled(code<0);
  button.setTextColor(code<0?0xffffb5aa:0xffadf7e3);button.setBackgroundResource(android.R.drawable.list_selector_background);
  button.setAlpha(code<0?1f:.45f);button.setPadding(dp(2),0,dp(2),0);
  button.setSingleLine();button.setAutoSizeTextTypeUniformWithConfiguration(10,16,1,android.util.TypedValue.COMPLEX_UNIT_SP);
  button.setOnClickListener(v->{if(code<0)end(null);else if(code==0)text();else enqueue(Control.key(code));});
  bar.addView(button);return button;
 }
 private void arrange(boolean rail){
  side=rail;root.setOrientation(rail?LinearLayout.HORIZONTAL:LinearLayout.VERTICAL);
  bar.setOrientation(rail?LinearLayout.VERTICAL:LinearLayout.HORIZONTAL);
  bar.setLayoutParams(new LinearLayout.LayoutParams(rail?dp(88):-1,rail?-1:dp(56)));
  frame.setLayoutParams(new LinearLayout.LayoutParams(rail?0:-1,rail?-1:0,1));
  for(int i=0;i<bar.getChildCount();i++)bar.getChildAt(i).setLayoutParams(
   new LinearLayout.LayoutParams(rail?-1:0,rail?0:-1,!rail&&i==2?1.55f:1f));
 }
 private void ready(){
  ui.removeCallbacks(timeout);status.setVisibility(View.GONE);
  for(int i=0;i<bar.getChildCount();i++){bar.getChildAt(i).setAlpha(1);bar.getChildAt(i).setEnabled(true);}
 }
 private void fit(int w,int h){
  if(stopped||w<=0||h<=0)return;
  if(width!=w||height!=h){
   width=w;height=h;layoutLayer();
   if(supportsPip())try{setPictureInPictureParams(pipParams());autoPip=true;}catch(RuntimeException ignored){autoPip=false;}
  }
  if(frame.getWidth()==0||frame.getHeight()==0)return;
  int[] fitted=Control.fit(frame.getWidth(),frame.getHeight(),w,h);
  FrameLayout.LayoutParams p=(FrameLayout.LayoutParams)screen.getLayoutParams();
  int ww=fitted[0],hh=fitted[1];
  if(p.width!=ww||p.height!=hh){p.width=ww;p.height=hh;screen.setLayoutParams(p);}
 }
 private void text(){
  int ticket=life.ticket();
  EditText field=new EditText(this);
  field.setFilters(new android.text.InputFilter[]{new android.text.InputFilter.LengthFilter(4096)});
  dialog=new AlertDialog.Builder(this).setTitle("粘贴到目标手机").setMessage("会替换目标剪贴板。请先点选输入框。")
   .setView(field).setNegativeButton("取消",null).setPositiveButton("发送",(d,i)->{
    if(dialog==d&&life.allowed(ticket)&&field.length()>0)enqueue(Control.text(field.getText().toString()));
   }).create();
  dialog.getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);dialog.show();
 }
 private void enqueue(byte[] msg){
  if(msg!=null&&life.input()&&!commands.offer(new Command(life.ticket(),msg)))end("控制通道拥塞，请重新连接");
 }
 private boolean touch(View view,MotionEvent e){
  if(!life.input()||!paste.isEnabled())return false;
  int action=e.getActionMasked();
  if(action==MotionEvent.ACTION_DOWN)pointer=e.getPointerId(0);
  else if(!drag)return false;
  if(action==MotionEvent.ACTION_POINTER_DOWN)return true;
  if(action==MotionEvent.ACTION_POINTER_UP){
   if(e.getPointerId(e.getActionIndex())!=pointer)return true;
   action=MotionEvent.ACTION_UP;
  }
  int index=Math.max(0,e.findPointerIndex(pointer));
  byte[] msg=Control.touch(action,e.getX(index),e.getY(index),view.getWidth(),view.getHeight(),width,height);
  if(msg==null)return false;
  drag=action==MotionEvent.ACTION_DOWN||action==MotionEvent.ACTION_MOVE;
  enqueue(msg);return true;
 }
 // Keep a single decoder producer across SurfaceView lifetimes. Only its secure
 // parent and destination rectangle change; no setOutputSurface vendor dependency.
 private SurfaceControl layer;
 private int viewWidth,viewHeight;
 @Override public void surfaceCreated(SurfaceHolder holder){
  if(!live())return;
  try{
   if(layer==null){
    layer=new SurfaceControl.Builder().setName("Mirror").setBufferSize(1,1)
      .setParent(screen.getSurfaceControl()).build();
    Surface output=new Surface(layer);
    new Thread(()->runSession(output),"mirror-video").start();
   }
   life.attached=true;
  }catch(RuntimeException e){end("无法创建投屏画面");}
 }
 @Override public void surfaceChanged(SurfaceHolder h,int f,int w,int height){
  viewWidth=w;viewHeight=height;layoutLayer();
 }
 private void layoutLayer(){
  if(!life.attached||!live()||width<=0||height<=0||viewWidth<=0||viewHeight<=0)return;
  try(SurfaceControl.Transaction tx=new SurfaceControl.Transaction()){
   tx.reparent(layer,screen.getSurfaceControl()).setLayer(layer,1)
     .setBufferSize(layer,width,height)
     .setGeometry(layer,new android.graphics.Rect(0,0,width,height),
      new android.graphics.Rect(0,0,viewWidth,viewHeight),Surface.ROTATION_0)
     .setVisibility(layer,true).apply();
  }catch(RuntimeException e){end("无法恢复投屏画面");}
 }
 @Override public void surfaceDestroyed(SurfaceHolder h){
  life.detach();viewWidth=viewHeight=0;cancelInput();detachLayer();
 }
 private void detachLayer(){
  if(layer==null)return;
  try(SurfaceControl.Transaction tx=new SurfaceControl.Transaction()){
   tx.setVisibility(layer,false).reparent(layer,null).apply();
  }catch(RuntimeException ignored){}
 }
 private boolean supportsPip(){
  return getPackageManager().hasSystemFeature(android.content.pm.PackageManager.FEATURE_PICTURE_IN_PICTURE);
 }
 private PictureInPictureParams pipParams(){
  PictureInPictureParams.Builder params=new PictureInPictureParams.Builder();
  if(width>0&&height>0)params.setAspectRatio(new android.util.Rational(
    Math.max(430,Math.min(2300,Math.round(1000f*width/height))),1000));
  if(Build.VERSION.SDK_INT>=31)params.setAutoEnterEnabled(true);
  return params.build();
 }
 @Override protected void onUserLeaveHint(){
  super.onUserLeaveHint();
  if(!live()||!supportsPip()||isFinishing()||isInPictureInPictureMode())return;
  if(Build.VERSION.SDK_INT<31||!autoPip){
   try{enterPictureInPictureMode(pipParams());}catch(RuntimeException ignored){}
  }
 }
 @Override public void onPictureInPictureModeChanged(boolean small,android.content.res.Configuration config){
  super.onPictureInPictureModeChanged(small,config);
  if(root==null||stopped)return;
  life.picture(small);
  if(small){cancelInput();root.setPadding(0,0,0,0);}
  bar.setVisibility(small?View.GONE:View.VISIBLE);root.requestApplyInsets();
 }
 @Override protected void onStart(){super.onStart();life.visible=true;}
 @Override protected void onResume(){super.onResume();life.resume();}
 @Override protected void onPause(){life.pause();cancelInput();super.onPause();}
 private void cancelInput(){
  drag=false;commands.clear();
  if(bar!=null)bar.cancelPendingInputEvents();
  if(life.live())commands.add(new Command(life.ticket(),null));
  if(dialog!=null){dialog.dismiss();dialog=null;}
 }
 @Override protected void onStop(){
  life.stop(isFinishing()||isInPictureInPictureMode());
  if(!live())end(null);
  super.onStop();
 }
 @Override protected void onDestroy(){end(null);super.onDestroy();}
 private void end(String reason){
  if(stopped)return;
  stopped=true;life.closed=true;ui.removeCallbacksAndMessages(null);cancelInput();
  TunnelService.unregisterMirror(exit);detachLayer();
  if(layer!=null){layer.release();layer=null;}
  if(writer!=null)writer.interrupt();
  if(drain!=null)drain.interrupt();
  new Thread(()->{try{socket.close();}catch(IOException ignored){}},"mirror-stop").start();
  if(reason!=null)Toast.makeText(getApplicationContext(),reason,Toast.LENGTH_LONG).show();
  finish();
 }
 private void runSession(Surface surface){
  String error="连接失败，请检查固定 ADB 服务和授权";
  try(Socket connection=socket){
   byte[] server;
   try(InputStream in=getAssets().open("scrcpy-server-v3.3.4")){server=Profile.limit(in,524288);}
   if(!Video.valid(server))throw new IOException();
   KeyPair key=Vault.identity(this,life);
   if(!live())return;
   connection.connect(target.address,6000);connection.setTcpNoDelay(true);
   InputStream input=connection.getInputStream();OutputStream output=connection.getOutputStream();
   Adb.Session chunk=Adb.login(input,output,key);
   if(!live())return;
   ui.post(()->status.setText("已授权，正在启动投屏…"));
   error="无法启动投屏，请检查目标系统是否支持 scrcpy";
   try(MirrorLink link=new MirrorLink(input,output,chunk)){
    DataInputStream video=link.start(server);
    int[] size=Video.size(video);
    error="画面中断或无法解码";
    writer=new Thread(()->{
     MirrorLife.Output control=new MirrorLife.Output((data,allowed)->link.control.write(data,allowed,life::live));
     try{while(live()){
      Command msg=commands.take();control.send(life,msg.ticket(),msg.data());
     }}catch(Exception e){ui.post(()->end("控制连接已断开"));}
    },"mirror-touch");writer.start();
    decode(video,size,surface,link.window);
   }
  }catch(Exception e){
   if(e instanceof IOException&&e.getMessage()!=null&&e.getMessage().startsWith("该服务要求"))error=e.getMessage();
  }finally{surface.release();String reason=error;ui.post(()->end(reason));}
 }
 private volatile long renderedUs=-1;
 private volatile int skipped;
 private static long micros(){return System.nanoTime()/1000;}
 private void decode(DataInputStream video,int[] size,Surface surface,boolean window)throws Exception{
  MediaCodec codec=MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_VIDEO_AVC);
  try{
   MediaFormat format=MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC,size[0],size[1]);
   format.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE,2*1024*1024);
   format.setInteger(MediaFormat.KEY_PRIORITY,0);
   boolean low=Build.VERSION.SDK_INT>=30&&codec.getCodecInfo().getCapabilitiesForType(MediaFormat.MIMETYPE_VIDEO_AVC)
     .isFeatureSupported(MediaCodecInfo.CodecCapabilities.FEATURE_LowLatency);
   if(low)format.setInteger(MediaFormat.KEY_LOW_LATENCY,1);
   codec.configure(format,surface,null,0);
   // Input PTS is local enqueue time, not the sender clock. This callback reports
   // Surface rendering, not physical display or touch-to-photon latency.
   codec.setOnFrameRenderedListener((c,pts,ns)->{if(pts>0)renderedUs=ns/1000-pts;},ui);
   codec.start();
   ui.post(()->fit(size[0],size[1]));
   drain=new Thread(()->render(codec),"mirror-display");drain.start();
   Video.Timing timing=new Video.Timing();
   long last=micros(),readMax=0,waitMax=0,lagMax=0;
   int frames=0;
   byte[] packet=new byte[2*1024*1024];
   while(live()){
    long pts=video.readLong();int length=video.readInt();
    if(length<=0||length>packet.length)throw new IOException();
    long start=micros();video.readFully(packet,0,length);
    long arrived=micros();
    if(!live())break;
    // Never drop compressed inter frames. Backpressure reaches the ADB reader.
    int index;
    while((index=codec.dequeueInputBuffer(10000))<0){
     if(!live())return;
     if(micros()-arrived>2000000)throw new IOException();
    }
    codec.getInputBuffer(index).put(packet,0,length);
    boolean config=pts<0;long queued=micros();
    codec.queueInputBuffer(index,0,length,config?0:queued,config?MediaCodec.BUFFER_FLAG_CODEC_CONFIG:0);
    if(config)continue;
    lagMax=Math.max(lagMax,timing.drift(pts&0x3fffffffffffffffL,arrived));
    readMax=Math.max(readMax,arrived-start);waitMax=Math.max(waitMax,queued-arrived);frames++;
    if(queued-last>=3000000){
     android.util.Log.i("FrpMirror","window="+window+" lowLatency="+low+" frames="+frames+
      " readMaxUs="+readMax+" driftMaxUs="+lagMax+" queueMaxUs="+waitMax+
      " renderUs="+renderedUs+" skippedTotal="+skipped);
     last=queued;frames=0;readMax=waitMax=lagMax=0;
    }
   }
  }finally{
   if(drain!=null){drain.interrupt();drain.join(500);}
   codec.release();
  }
 }
 private void render(MediaCodec codec){
  Video.Output batch=new Video.Output();
  MediaCodec.BufferInfo info=new MediaCodec.BufferInfo();boolean first=true;
  try{
   while(live()&&!Thread.currentThread().isInterrupted()){
    int index=codec.dequeueOutputBuffer(info,10000);
    if(index==MediaCodec.INFO_OUTPUT_FORMAT_CHANGED){
     resize(codec);
    }else if(index>=0){
     // Look ahead without waiting. Stop at a format boundary, and bound each batch.
     for(int n=0;index>=0;n++){
      boolean config=(info.flags&MediaCodec.BUFFER_FLAG_CODEC_CONFIG)!=0;
      int discard=batch.accept(index,config);
      if(discard>=0){codec.releaseOutputBuffer(discard,false);if(!config)skipped++;}
      if(n==7)break;
      index=codec.dequeueOutputBuffer(info,0);
     }
     if(index==MediaCodec.INFO_OUTPUT_FORMAT_CHANGED)resize(codec);
    }
    if(first&&batch.latest>=0){first=false;ui.post(this::ready);}
    int latest=life.present(batch);
    if(latest>=0)codec.releaseOutputBuffer(latest,System.nanoTime());
   }
  }catch(RuntimeException e){ui.post(()->end("解码失败，请重新连接"));}
 }
 private void resize(MediaCodec codec){
     MediaFormat f=codec.getOutputFormat();
     int w=f.getInteger(MediaFormat.KEY_WIDTH),h=f.getInteger(MediaFormat.KEY_HEIGHT);
     if(f.containsKey("crop-right"))w=f.getInteger("crop-right")-f.getInteger("crop-left")+1;
     if(f.containsKey("crop-bottom"))h=f.getInteger("crop-bottom")-f.getInteger("crop-top")+1;
     int fw=w,fh=h;ui.post(()->fit(fw,fh));
 }
}
package io.github.jiemo9527.frpwadb;
import android.Manifest;
import android.app.Activity;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.hardware.Camera;
import android.os.*;
import android.view.*;
import android.widget.*;
import java.util.List;

// Camera (v1) needs no extra libraries and still covers a plain preview with frames.
@SuppressWarnings("deprecation")
public final class ScanActivity extends Activity implements SurfaceHolder.Callback {
 // Handed over in memory: the profile contains the private key, so it stays out of Intents.
 private static Profile result;
 static synchronized Profile take(){Profile p=result;result=null;return p;}
 private static synchronized void put(Profile p){result=p;}
 private SurfaceView view;private FrameLayout box;private TextView hint;
 private HandlerThread thread;private Handler worker;private Session session;
 private boolean surface,resumed,asked;private volatile boolean done;
 private final QrCode.Parts parts=new QrCode.Parts();
 private final Runnable slow=()->{if(parts.count()==0)hint.setText("还没读到。手机离远一点，或点一下画面重新对焦");};
 // Each opening owns its camera. A slow one that outlives stop() can then never touch its successor.
 private static final class Session {
  private Camera camera;private volatile boolean closed;
  void release(){closed=true;if(camera!=null){camera.setPreviewCallbackWithBuffer(null);camera.release();camera=null;}}
 }
 private int px(int n){return Math.round(n*getResources().getDisplayMetrics().density);}
 @Override protected void onCreate(Bundle b){super.onCreate(b);
  getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE|WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
  box=new FrameLayout(this);box.setBackgroundColor(Color.BLACK);
  view=new SurfaceView(this);view.getHolder().addCallback(this);view.setContentDescription("相机画面，点按重新对焦");view.setOnClickListener(v->refocus());box.addView(view,new FrameLayout.LayoutParams(-1,-1,Gravity.CENTER));
  LinearLayout bar=new LinearLayout(this);bar.setOrientation(LinearLayout.VERTICAL);bar.setBackgroundColor(0xcc000000);bar.setPadding(px(22),px(16),px(22),px(16));
  hint=new TextView(this);hint.setText("在面板打开设备的「导出客户端」，显示配置二维码。手机离屏幕约 20 厘米对准，保持不动");hint.setTextColor(Color.WHITE);hint.setTextSize(16);
  hint.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);bar.addView(hint);
  Button cancel=new Button(this);cancel.setText("取消");cancel.setOnClickListener(v->finish());bar.addView(cancel,new LinearLayout.LayoutParams(-1,-2));
  box.addView(bar,new FrameLayout.LayoutParams(-1,-2,Gravity.BOTTOM));
  box.setOnApplyWindowInsetsListener((v,in)->{bar.setPadding(px(22),px(16),px(22),px(16)+in.getSystemWindowInsetBottom());return in;});
  setContentView(box);asked=b!=null&&b.getBoolean("asked");
 }
 @Override protected void onSaveInstanceState(Bundle b){super.onSaveInstanceState(b);b.putBoolean("asked",asked);}
 @Override protected void onResume(){super.onResume();resumed=true;
  if(checkSelfPermission(Manifest.permission.CAMERA)==PackageManager.PERMISSION_GRANTED)start();
  else if(!asked){asked=true;requestPermissions(new String[]{Manifest.permission.CAMERA},92);}
 }
 @Override public void onRequestPermissionsResult(int r,String[] p,int[] a){super.onRequestPermissionsResult(r,p,a);
  if(r!=92)return;
  if(a.length>0&&a[0]==PackageManager.PERMISSION_GRANTED)start();
  else{Toast.makeText(this,"没有相机权限，无法扫码。可在系统设置里允许，或从 ZIP 文件导入",Toast.LENGTH_LONG).show();finish();}
 }
 @Override protected void onPause(){resumed=false;stop();super.onPause();}
 @Override public void surfaceCreated(SurfaceHolder h){surface=true;start();}
 @Override public void surfaceChanged(SurfaceHolder h,int f,int w,int t){}
 @Override public void surfaceDestroyed(SurfaceHolder h){surface=false;stop();}
 private void start(){
  if(!surface||!resumed||done||thread!=null||checkSelfPermission(Manifest.permission.CAMERA)!=PackageManager.PERMISSION_GRANTED)return;
  thread=new HandlerThread("scan");thread.start();worker=new Handler(thread.getLooper());
  final int turn=getWindowManager().getDefaultDisplay().getRotation()*90;
  final Session s=session=new Session();worker.post(()->open(s,turn));box.postDelayed(slow,8000);
 }
 // Waits for the camera thread, so the surface is never destroyed under a running preview.
 private void stop(){
  if(thread==null)return;
  box.removeCallbacks(slow);
  final Session s=session;s.closed=true;worker.post(s::release);thread.quitSafely();
  try{thread.join(2000);}catch(InterruptedException e){Thread.currentThread().interrupt();}
  thread=null;worker=null;session=null;
 }
 // Continuous focus stays locked after a manual run until it is cancelled.
 private void refocus(){
  final Handler w=worker;final Session s=session;if(w==null)return;
  w.post(()->{try{if(!s.closed&&s.camera!=null){s.camera.cancelAutoFocus();s.camera.autoFocus((ok,c)->{});}}catch(RuntimeException e){/* fixed focus */}});
  w.postDelayed(()->{try{if(!s.closed&&s.camera!=null)s.camera.cancelAutoFocus();}catch(RuntimeException e){/* fixed focus */}},2500);
 }
 private void open(Session own,int turn){
  if(own.closed)return;
  try{
   Camera.CameraInfo info=new Camera.CameraInfo();int id=0;
   for(int i=0;i<Camera.getNumberOfCameras();i++){Camera.getCameraInfo(i,info);if(info.facing==Camera.CameraInfo.CAMERA_FACING_BACK){id=i;break;}}
   Camera.getCameraInfo(id,info);final Camera camera=own.camera=Camera.open(id);
   if(own.closed){own.release();return;}
   Camera.Parameters p=camera.getParameters();Camera.Size best=null;
   for(Camera.Size s:p.getSupportedPreviewSizes())if(s.width<=1920&&s.height<=1088&&(best==null||s.height>best.height||s.height==best.height&&s.width>best.width))best=s;
   if(best!=null)p.setPreviewSize(best.width,best.height);
   List<String> focus=p.getSupportedFocusModes();
   for(String m:new String[]{Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE,Camera.Parameters.FOCUS_MODE_CONTINUOUS_VIDEO})if(focus!=null&&focus.contains(m)){p.setFocusMode(m);break;}
   // Main cameras cannot focus closer than about 15 cm. Zoom in so the code fills the frame from further away.
   if(p.isZoomSupported()){List<Integer> z=p.getZoomRatios();int i=0;while(i+1<z.size()&&z.get(i+1)<=180)i++;p.setZoom(i);}
   List<Camera.Area> centre=java.util.Collections.singletonList(new Camera.Area(new android.graphics.Rect(-400,-400,400,400),1000));
   if(p.getMaxNumFocusAreas()>0)p.setFocusAreas(centre);
   if(p.getMaxNumMeteringAreas()>0)p.setMeteringAreas(centre);
   camera.setParameters(p);
   final Camera.Size size=camera.getParameters().getPreviewSize();
   int angle=info.facing==Camera.CameraInfo.CAMERA_FACING_FRONT?(720-info.orientation-turn)%360:(info.orientation-turn+360)%360;
   camera.setDisplayOrientation(angle);camera.setPreviewDisplay(view.getHolder());
   camera.addCallbackBuffer(new byte[size.width*size.height*3/2]);
   // One buffer: the next frame arrives only after this one has been examined.
   camera.setPreviewCallbackWithBuffer((data,c)->{
    if(done||own.closed)return;
    String text=QrCode.read(data,size.width,size.height);
    if(text!=null)found(text);
    if(!done&&!own.closed)c.addCallbackBuffer(data);
   });
   camera.startPreview();
   final boolean upright=angle%180!=0;
   runOnUiThread(()->{if(session==own)fit(upright?size.height:size.width,upright?size.width:size.height);});
  }catch(Exception e){
   boolean stale=own.closed;own.release();if(stale)return;
   runOnUiThread(()->{if(session==own&&!isFinishing()){Toast.makeText(this,"相机打不开，可以从 ZIP 文件导入",Toast.LENGTH_LONG).show();finish();}});
  }
 }
 private void fit(int w,int h){
  int bw=box.getWidth(),bh=box.getHeight();if(bw==0||bh==0)return;
  float k=Math.min((float)bw/w,(float)bh/h);
  view.setLayoutParams(new FrameLayout.LayoutParams(Math.round(w*k),Math.round(h*k),Gravity.CENTER));
 }
 private void found(String text){
  try{
   String whole=parts.add(text);
   if(whole==null){final String m="已读取 "+parts.count()+"/"+parts.total()+"，继续对准";runOnUiThread(()->hint.setText(m));return;}
   put(Profile.scan(whole));done=true;runOnUiThread(()->{setResult(RESULT_OK);finish();});}
  catch(Exception e){final String m=e.getMessage();runOnUiThread(()->hint.setText(m==null?"二维码无法识别，请重新显示":m));}
 }
}

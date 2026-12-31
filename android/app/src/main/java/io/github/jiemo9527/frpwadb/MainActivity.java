package io.github.jiemo9527.frpwadb;
import android.app.*;
import android.content.*;
import android.os.*;
import android.view.*;
import android.widget.*;
import android.graphics.*;
import android.graphics.drawable.GradientDrawable;
import java.io.*;

public final class MainActivity extends Activity {
 private final int ink=0xff153531,green=0xff006b58,muted=0xff506962;
 private LinearLayout root; private TextView status,account,endpoint;
 private Button scan,select,toggle,clear,battery,mode;private TextView modeInfo; private Profile current;private boolean busy;
 private int px(int n){return Math.round(n*getResources().getDisplayMetrics().density);}
 private GradientDrawable bg(int color,int r){GradientDrawable g=new GradientDrawable();g.setColor(color);g.setCornerRadius(px(r));return g;}
 private TextView text(LinearLayout box,String title,int size,int color,int top,boolean bold){
  TextView v=new TextView(this);v.setText(title);v.setTextColor(color);v.setTextSize(size);v.setPadding(0,px(top),0,0);if(bold)v.setTypeface(Typeface.DEFAULT_BOLD);box.addView(v);return v;
 }
 private Button button(String label,int color,int fg){Button v=new Button(this);v.setText(label);v.setTextColor(fg);v.setBackground(bg(color,13));v.setTextSize(16);v.setAllCaps(false);LinearLayout.LayoutParams lp=new LinearLayout.LayoutParams(-1,px(54));lp.topMargin=px(12);root.addView(v,lp);return v;}
 private final Runnable update=new Runnable(){public void run(){refresh();status.postDelayed(this,800);}};
 @Override protected void onCreate(Bundle b){super.onCreate(b);
  getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
  ScrollView scroll=new ScrollView(this);scroll.setBackgroundColor(0xfff2f6f5);scroll.setFillViewport(true);
  scroll.setOnApplyWindowInsetsListener((v,in)->{v.setPadding(in.getSystemWindowInsetLeft(),in.getSystemWindowInsetTop(),in.getSystemWindowInsetRight(),in.getSystemWindowInsetBottom());return in;});
  root=new LinearLayout(this);root.setOrientation(LinearLayout.VERTICAL);root.setPadding(px(22),px(20),px(22),px(18));scroll.addView(root);setContentView(scroll);
  text(root,"FRP LAN    /    被控端",14,green,12,true);text(root,"无线调试隧道",28,ink,6,true);
  text(root,"扫描面板的配置二维码或导入 ZIP。首次用系统无线调试，请先在开发者选项里与电脑配对。",14,muted,8,false);
  LinearLayout card=new LinearLayout(this);card.setOrientation(LinearLayout.VERTICAL);card.setBackground(bg(Color.WHITE,18));card.setPadding(px(18),px(18),px(18),px(20));LinearLayout.LayoutParams lp=new LinearLayout.LayoutParams(-1,-2);lp.topMargin=px(22);lp.bottomMargin=px(8);root.addView(card,lp);
  status=text(card,"未启动",18,green,0,true);status.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
  text(card,"设备标识",12,muted,18,false);account=text(card,"—",16,ink,3,true);
  text(card,"FRP 接入地址",12,muted,14,false);endpoint=text(card,"—",16,ink,3,false);
  modeInfo=text(card,"",14,muted,12,false);
  toggle=button("启动隧道",green,Color.WHITE);mode=button("调试端口",0xffe6efec,green);mode.setOnClickListener(v->chooseMode());scan=button("扫码导入",0xffd9ece6,green);select=button("从 ZIP 文件导入",0xffe6efec,green);battery=button("允许后台运行",0xffe6efec,green);clear=button("移除本机配置",0xfff2f6f5,muted);
  text(root,"请在面板添加 TCP 服务。端口会随系统变化时，选「自动识别」并填写相同的服务名。切换模式前请先停止隧道。",13,muted,14,false);
  text(root,"连接期间请保留通知。停止隧道不会关闭系统无线调试。不再使用时请在系统中关闭它。",13,muted,10,false);
  if(!TunnelService.active)TunnelService.cleanup(new File(getCacheDir(),"session"));
  try{current=Vault.load(this);}catch(Exception e){note("本机配置读取失败，请重新导入");}
  toggle.setOnClickListener(v->{if(TunnelService.active){startService(new Intent(this,TunnelService.class).setAction("stop"));return;}
   if(current==null)return;
   if(Build.VERSION.SDK_INT>=33&&checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS)!=android.content.pm.PackageManager.PERMISSION_GRANTED){requestPermissions(new String[]{android.Manifest.permission.POST_NOTIFICATIONS},91);return;}
   new AlertDialog.Builder(this).setTitle("确认允许远程调试？").setMessage("仅通过你信任的服务器使用。已获授权的管理端可以连接本机调试端口。\n\n"+current.host+":"+current.port).setNegativeButton("取消",null).setPositiveButton("启动",(d,w)->{if(!TunnelService.active)startForegroundService(new Intent(this,TunnelService.class).setAction("start"));}).show();});
  scan.setOnClickListener(v->startActivityForResult(new Intent(this,ScanActivity.class),18));
  select.setOnClickListener(v->{Intent pick=new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*");try{startActivityForResult(pick,17);}catch(ActivityNotFoundException e){note("系统未提供文件选择器");}});
  battery.setOnClickListener(v->askBattery());
  clear.setOnClickListener(v->new AlertDialog.Builder(this).setTitle("移除本机保存的配置？").setMessage("不会删除面板中的设备或原始导出包。").setNegativeButton("取消",null).setPositiveButton("移除",(d,w)->{if(!TunnelService.active){Vault.clear(this);getSharedPreferences("adb",MODE_PRIVATE).edit().clear().apply();current=null;TunnelService.state="未启动";refresh();}}).show());
 }
 private String selected(){return current==null?"":TunnelService.selection(this,current.id);}
 private void chooseMode(){
  if(current==null||busy||TunnelService.active)return;
  String name=selected();
  String[] options={"固定端口 · 使用面板配置","自动识别 · 系统无线调试"};
  new AlertDialog.Builder(this).setTitle("调试端口").setSingleChoiceItems(options,name.isEmpty()?0:1,(dialog,index)->{
   dialog.dismiss();
   if(index==0){saveMode("");return;}
   if(Build.VERSION.SDK_INT<30){note("系统无线调试需要 Android 11 或更新版本");return;}
   EditText field=new EditText(this);field.setSingleLine();field.setText(name.isEmpty()?"wadb":name);
   field.setHint("面板上的 TCP 服务名");field.selectAll();
   LinearLayout wrap=new LinearLayout(this);wrap.setPadding(px(22),px(4),px(22),0);wrap.addView(field,new LinearLayout.LayoutParams(-1,-2));
   AlertDialog prompt=new AlertDialog.Builder(this).setTitle("自动识别无线调试端口")
    .setMessage("填入面板里专门用于调试的 TCP 服务名。该服务已获授权的设备将能连接本机 ADB。只替换手机端口，电脑的连接地址不变。找不到时等待，不使用固定端口。")
    .setView(wrap).setNegativeButton("取消",null).setPositiveButton("保存",null).show();
   prompt.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v->{
    String value=field.getText().toString().trim();
    if(!AdbPort.validName(value)){field.setError("请输入面板中的服务名，不是 IP 或端口");return;}
    saveMode(value);prompt.dismiss();
   });
  }).setNegativeButton("取消",null).show();
 }
 private void saveMode(String service){
  if(current==null||busy||TunnelService.active)return;
  getSharedPreferences("adb",MODE_PRIVATE).edit().putString("device",current.id).putString("service",service).apply();refresh();
 }
 private boolean unrestricted(){return getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(getPackageName());}
 // The system shows its own confirmation. Some builds lack it, so fall back to the full list.
 private void askBattery(){
  try{startActivity(new Intent(android.provider.Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,android.net.Uri.parse("package:"+getPackageName())));}
  catch(ActivityNotFoundException|SecurityException e){
   try{startActivity(new Intent(android.provider.Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS));note("请在列表中找到 FRP · WADB，设为不优化");}
   catch(ActivityNotFoundException x){note("请在系统设置的电池选项里允许本应用后台运行");}
  }
 }
 private void refresh(){boolean active=TunnelService.active;String title=busy?"正在读取配置…":current==null?"等待导入":TunnelService.state;
  if(!title.contentEquals(status.getText()))status.setText(title);
  account.setText(current==null?"未配置":current.id);endpoint.setText(current==null?"—":current.host+":"+current.port);
  String auto=selected();mode.setVisibility(current==null?View.GONE:View.VISIBLE);mode.setEnabled(!active&&!busy);
  mode.setText(auto.isEmpty()?"调试端口：固定端口":"调试端口：自动识别");
  modeInfo.setVisibility(current==null?View.GONE:View.VISIBLE);
  modeInfo.setText(auto.isEmpty()?"使用面板指定的设备端口":"自动识别 · "+auto+(active?(TunnelService.detected>0?" → "+TunnelService.detected:" · 等待本机无线调试"):" · 启动后识别"));
  toggle.setText(active?"停止隧道":"启动隧道");toggle.setEnabled(!busy&&(active||current!=null));toggle.setAlpha(toggle.isEnabled()?1f:.45f);for(Button b:new Button[]{scan,select}){b.setEnabled(!active&&!busy);b.setAlpha(b.isEnabled()?1f:.45f);}battery.setVisibility(unrestricted()?View.GONE:View.VISIBLE);clear.setVisibility(active||current==null||busy?View.GONE:View.VISIBLE);
 }
 private void note(String s){Toast.makeText(this,s,Toast.LENGTH_LONG).show();}
 @Override public void onRequestPermissionsResult(int r,String[] p,int[] a){super.onRequestPermissionsResult(r,p,a);if(r==91){if(a.length>0&&a[0]==0)toggle.performClick();else note("需允许通知才能提供随时停止入口");}}
 private void confirm(Profile p){
  new AlertDialog.Builder(this).setTitle("导入被控端配置").setMessage("设备："+p.id+"\n接入："+p.host+":"+p.port+"\n\n请确认来源可信。导入后不会自动连接。").setNegativeButton("取消",null).setPositiveButton("保存",(dialog,which)->{if(TunnelService.active)return;try{Vault.save(this,p);if(current==null||!current.id.equals(p.id)||!current.key.equals(p.key))getSharedPreferences("adb",MODE_PRIVATE).edit().clear().apply();current=p;TunnelService.state="准备就绪";refresh();}catch(Exception e){note("未能安全保存配置");}}).show();
 }
 @Override protected void onActivityResult(int r,int result,Intent data){super.onActivityResult(r,result,data);
  if(r==18){Profile p=ScanActivity.take();if(result==RESULT_OK&&p!=null&&!TunnelService.active)confirm(p);return;}
  if(r!=17||result!=RESULT_OK||data==null||data.getData()==null||TunnelService.active)return;
  busy=true;refresh();new Thread(()->{try(InputStream in=getContentResolver().openInputStream(data.getData())){
   Profile p=Profile.read(in);runOnUiThread(()->{if(isDestroyed()||isFinishing())return;busy=false;refresh();confirm(p);});
  }catch(Exception e){runOnUiThread(()->{busy=false;if(!isDestroyed()){refresh();note(e.getMessage()==null?"无法读取这个文件":e.getMessage());}});}},"import").start();
 }
 @Override protected void onResume(){super.onResume();update.run();}
 @Override protected void onPause(){status.removeCallbacks(update);super.onPause();}
}

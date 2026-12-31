package io.github.jiemo9527.frpwadb;

import java.util.Map;
import java.util.concurrent.Executor;
import java.util.function.BiConsumer;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

// One instance per child. frpc may reconnect many times within that child.
final class AutoStatus {
 private static final Pattern START=Pattern.compile("\\[([^\\[\\] ]+)\\] (start proxy success$|start error:)");
 private final String name;
 private final Executor main;
 private final BiConsumer<String,Integer> display;
 private Map<String,String> services;
 private boolean loggedIn,closed;
 private int port;
 private long version;

 AutoStatus(String name,int port,Executor main,BiConsumer<String,Integer> display){
  this.name=name;this.port=port;this.main=main;this.display=display;
 }
 synchronized void line(String line){
  if(closed)return;
  if(line.contains("connect to server error")||line.contains("control message dispatcher exited")||
     line.contains("heartbeat timeout")||line.contains("pong message contains error")||line.contains("new control error")){
   loggedIn=false;services=null;show("连接中断，正在重连…",0);return;
  }
  if(line.contains("login to server success")){
   loggedIn=true;services=null;show("登录成功，等待面板下发服务…",0);return;
  }
  if(!loggedIn)return;
  if(line.contains("managed config rejected:")){
   services=null;show("服务配置失败，请在面板检查服务",0);return;
  }
  if(line.contains("managed publish: ")){
   services=null;show("正在同步面板服务…",0);return;
  }
  Map<String,String> snapshot=Profile.registrations(line);
  if(snapshot!=null){services=snapshot;render();return;}
  if(services==null)return;
  Matcher start=START.matcher(line);
  if(!start.find()||line.contains("ignored obsolete start response")||line.contains("status not wait start, ignore start message"))return;
  String service=start.group(1);
  String key=services.containsKey("stcp:"+service)?"stcp:"+service:"sudp:"+service;
  if(!services.containsKey(key))return;
  services.put(key,start.group(2).equals("start proxy success")?"running":"failed");
  render();
 }
 private void render(){
  String selected=services.get("stcp:"+name);
  if(services.containsValue("failed"))show("服务注册失败，请在面板检查服务",0);
  else if(selected==null)show("已连接 · 未找到 "+name+"，请检查面板中的 TCP 服务名或暂停状态",0);
  else if(!"running".equals(selected))show("正在注册服务 · "+name,0);
  else showPort();
 }
 synchronized void port(int value){
  port=value;
  if(services!=null&&!services.containsValue("failed")&&"running".equals(services.get("stcp:"+name)))showPort();
 }
 private void showPort(){
  show(port==0?"已连接 · 等待本机无线调试，请检查 Wi-Fi 和系统开关":"已连接 · "+name+" 自动端口 "+port,port);
 }
 // A callback queued before a failure, re-push or exit must not restore its old text.
 private void show(String text,int value){
  long ticket=++version;
  main.execute(()->{synchronized(this){if(ticket==version)display.accept(text,value);}});
 }
 synchronized void close(){closed=true;services=null;version++;}
}

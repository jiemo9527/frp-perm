package io.github.jiemo9527.frpwadb;

import java.util.ArrayDeque;
import org.junit.Test;
import static org.junit.Assert.*;

public class AutoStatusTest {
 private final ArrayDeque<Runnable> queue=new ArrayDeque<>();
 private String text="正在连接";
 private int shown;
 private final AutoStatus status=new AutoStatus("手机",41000,queue::add,(s,p)->{text=s;shown=p;});
 private void flush(){while(!queue.isEmpty())queue.remove().run();}
 private void line(String s){status.line(s);flush();}
 private void login(){line("[I] login to server success, get run id [abc]");}
 private void push(String list){line("managed registrations: "+list);}
 private void ready(){login();push("stcp:手机=running");assertEquals(41000,shown);}

 @Test public void onlyExplicitTcpCanUseThePort(){
  login();line("[I] managed publish: 手机=127.0.0.1:5001");
  status.port(42000);flush();assertEquals(0,shown);
  push("sudp:手机=running stcp:其他=running");
  assertTrue(text,text.contains("未找到"));assertEquals(0,shown);
  line("[abc] [手机] start proxy success");assertEquals(0,shown);
  push("stcp:手机=running sudp:手机.udp=running");
  assertEquals(42000,shown);assertTrue(text,text.contains("手机 自动端口 42000"));
  status.port(0);flush();assertTrue(text,text.contains("等待本机"));
  push("none");status.port(44000);flush();assertEquals(0,shown);assertTrue(text,text.contains("未找到"));
 }

 @Test public void portCannotRestoreAnInterruptedLogin(){
  ready();
  for(String problem:new String[]{"[D] control message dispatcher exited","[W] connect to server error: refused","[W] heartbeat timeout","[E] pong message contains error: closed"}){
   status.port(42001);status.line(problem);status.port(42002);
   flush();assertTrue(text,text.contains("中断"));assertEquals(0,shown);
   push("stcp:手机=running");line("[手机] start proxy success");assertTrue(text,text.contains("中断"));
   login();status.port(42003);flush();assertFalse(text,text.contains("已连接"));assertEquals(0,shown);
   push("stcp:手机=pending");assertFalse(text,text.contains("已连接"));
   line("[abc] [手机] start proxy success");assertEquals(42003,shown);
  }
  login();status.port(43000);flush();assertEquals(0,shown);
 }
 @Test public void failuresRequireMatchingRecoveryOrRemoval(){
  ready();push("stcp:手机=running sudp:手机.udp=pending stcp:web=pending");
  line("[W] [control.go:203] [abc] [手机] start error: denied");
  status.port(42000);flush();assertTrue(text,text.contains("服务注册失败"));assertEquals(0,shown);
  line("[abc] [手机.udp] start proxy success");assertTrue(text,text.contains("服务注册失败"));
  line("[abc] [web] start error: denied");line("[abc] [手机] start proxy success");
  assertTrue(text,text.contains("服务注册失败"));
  push("stcp:手机=running stcp:web=failed");status.port(43000);flush();assertEquals(0,shown);
  push("stcp:手机=running");assertEquals(43000,shown);
  line("[abc] [web] start error: proxy [web] not found");assertEquals(43000,shown);
  push("stcp:手机=pending");assertEquals(0,shown);
  line("[abc] [手机] start error: ignored obsolete start response for [手机]");
  assertFalse(text,text.contains("失败"));assertEquals(0,shown);
  line("[abc] [手机] start error: denied");status.port(44000);flush();assertTrue(text,text.contains("服务注册失败"));
  line("[abc] [手机] start proxy success");assertEquals(44000,shown);
  line("[E] managed config rejected: invalid");status.port(45000);flush();assertEquals(0,shown);
  assertTrue(text,text.contains("失败"));
 }
 @Test public void queuedUpdatesCannotReviveOldState(){
  ready();status.port(42000);status.line("[abc] [手机] start error: denied");
  queue.removeLast().run();assertTrue(text,text.contains("失败"));
  flush();assertTrue(text,text.contains("失败"));assertEquals(0,shown);
  status.line("[手机] start proxy success");status.close();flush();assertEquals(0,shown);
 }
}

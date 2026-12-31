package io.github.jiemo9527.frpwadb;

import android.content.Context;
import android.net.*;
import android.net.nsd.*;
import android.os.*;
import java.net.InetAddress;
import java.util.*;
import java.util.concurrent.*;
import java.util.function.IntConsumer;

// All discovery state lives on the main thread. NSD callbacks may arrive after stop.
@SuppressWarnings("deprecation")
final class AdbDiscovery implements AutoCloseable {
 private final NsdManager nsd;
 private final ConnectivityManager networks;
 private final Handler handler=new Handler(Looper.getMainLooper());
 private final ExecutorService checks=Executors.newSingleThreadExecutor();
 private final AdbPort route=new AdbPort();
 private final IntConsumer changed;
 private final ArrayDeque<NsdServiceInfo> queue=new ArrayDeque<>();
 private final Map<String,Integer> pending=new HashMap<>();
 private Round current;
 private boolean closed,watching,busy;
 private int port;
 private final ConnectivityManager.NetworkCallback wifi=new ConnectivityManager.NetworkCallback(){
  @Override public void onAvailable(Network n){restart();}
  @Override public void onLost(Network n){restart();}
 };
 AdbDiscovery(Context c,IntConsumer changed){
  nsd=c.getSystemService(NsdManager.class);networks=c.getSystemService(ConnectivityManager.class);this.changed=changed;
 }
 void start(){
  try{
   NetworkRequest req=new NetworkRequest.Builder().addTransportType(NetworkCapabilities.TRANSPORT_WIFI).build();
   networks.registerNetworkCallback(req,wifi,handler);watching=true;
  }catch(RuntimeException ignored){}
  restart();
 }
 private void publish(int p){if(!closed&&p!=port){port=p;changed.accept(p);}}
 private void restart(){
  if(closed)return;
  endRound();publish(0);handler.removeCallbacks(begin);handler.postDelayed(begin,400);
 }
 private void endRound(){
  Round old=current;current=null;queue.clear();pending.clear();route.reset();busy=false;
  if(old!=null){handler.removeCallbacksAndMessages(old);try{nsd.stopServiceDiscovery(old);}catch(RuntimeException ignored){}}
 }
 private final Runnable begin=this::discover;
 private void discover(){
  if(closed)return;
  Round r=current=new Round();
  try{nsd.discoverServices(AdbPort.TYPE,NsdManager.PROTOCOL_DNS_SD,r);}
  catch(RuntimeException e){endRound();handler.postDelayed(begin,10000);return;}
  handler.postDelayed(r::check,r,10000);
 }
 private Set<InetAddress> local(){
  Set<InetAddress> out=new HashSet<>();
  try{
   for(Network n:networks.getAllNetworks()){
    NetworkCapabilities caps=networks.getNetworkCapabilities(n);
    if(caps==null||!caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)||caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN))continue;
    LinkProperties lp=networks.getLinkProperties(n);
    if(lp!=null)for(LinkAddress a:lp.getLinkAddresses())out.add(a.getAddress());
   }
  }catch(RuntimeException ignored){}
  return out;
 }
 private final class Round implements NsdManager.DiscoveryListener {
  void post(Runnable action){handler.postDelayed(()->{if(current==this&&!closed)action.run();},this,0);}
  public void onDiscoveryStarted(String type){}
  public void onDiscoveryStopped(String type){post(this::failed);}
  public void onStartDiscoveryFailed(String type,int error){post(this::failed);}
  public void onStopDiscoveryFailed(String type,int error){}
  void failed(){endRound();publish(0);handler.postDelayed(begin,10000);}
  public void onServiceFound(NsdServiceInfo info){post(()->{
   String name=info.getServiceName();
   if(name==null||pending.containsKey(name)||queue.size()>=32)return;
   pending.put(name,route.found(name));queue.add(info);next();
  });}
  public void onServiceLost(NsdServiceInfo info){post(()->{
   String name=info.getServiceName();if(name==null)return;
   queue.removeIf(q->name.equals(q.getServiceName()));pending.remove(name);publish(route.lost(name));
  });}
  // Pre-34 NSD can only resolve one instance at a time. Keep the queue bounded.
  void next(){
   if(busy||queue.isEmpty())return;
   NsdServiceInfo found=queue.remove();String name=found.getServiceName();int id=pending.get(name);busy=true;
   NsdManager.ResolveListener callback=new NsdManager.ResolveListener(){
    public void onResolveFailed(NsdServiceInfo info,int error){post(()->finish(name,id,0));}
    public void onServiceResolved(NsdServiceInfo info){post(()->{
     if(!name.equals(info.getServiceName())||!Objects.equals(pending.get(name),id)){finish(name,id,0);return;}
     Set<InetAddress> own=local();List<InetAddress> hosts=Build.VERSION.SDK_INT>=34?info.getHostAddresses():Collections.singletonList(info.getHost());
     for(InetAddress addr:hosts){
      int p=AdbPort.select(found.getServiceType(),addr,own,info.getPort());
      if(p==0)continue;
      checks.execute(()->{boolean ok=AdbPort.verify(p);post(()->finish(name,id,ok&&local().contains(addr)?p:0));});return;
     }
     finish(name,id,0);
    });}
   };
   try{nsd.resolveService(found,callback);}catch(RuntimeException e){finish(name,id,0);}
  }
  void finish(String name,int id,int p){
   pending.remove(name,id);publish(route.confirm(name,id,p));busy=false;next();
  }
  void check(){
   if(current!=this||closed)return;
   // mDNS loss notifications are not reliable on all ROMs. Retry even if a resolve hung.
   if(port==0){restart();return;}
   int before=port;
   checks.execute(()->{boolean ok=AdbPort.verify(before);post(()->{
    if(port==before&&!ok){restart();return;}
    handler.postDelayed(this::check,this,15000);
   });});
  }
 }
 @Override public void close(){
  if(closed)return;closed=true;endRound();handler.removeCallbacksAndMessages(null);checks.shutdownNow();
  if(watching)try{networks.unregisterNetworkCallback(wifi);}catch(RuntimeException ignored){}
 }
}

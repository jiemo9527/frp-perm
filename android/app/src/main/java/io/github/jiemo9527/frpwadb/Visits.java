package io.github.jiemo9527.frpwadb;
import java.net.*;
import java.util.*;
import java.util.regex.*;

// No saved targets. Object identity is a lease, invalid even after revoke + regrant.
final class Visits {
 private static final Pattern ITEM=Pattern.compile("[a-z][a-z0-9_-]{0,30}\\.([^@]{1,62})@127\\.20\\.(0|[1-9][0-9]{0,2})\\.([1-9][0-9]{0,2}):([1-9][0-9]{0,4})");
 static final class Target {
  volatile String label;
  final String id=UUID.randomUUID().toString();
  final InetSocketAddress address;
  private Target(int x,int y,int port)throws UnknownHostException{
   address=new InetSocketAddress(InetAddress.getByAddress(new byte[]{127,20,(byte)x,(byte)y}),port);
  }
 }
 private Map<String,Target> live=new LinkedHashMap<>();
 synchronized Target[] list(){return live.values().toArray(new Target[0]);}
 synchronized boolean matches(Target[] shown,String[] labels){
  if(!Arrays.equals(shown,list())||shown.length!=labels.length)return false;
  for(int i=0;i<shown.length;i++)if(!shown[i].label.equals(labels[i]))return false;
  return true;
 }
 synchronized Target find(String id){for(Target t:live.values())if(t.id.equals(id))return t;return null;}
 synchronized void update(String line){
  Map<String,Target> next=new LinkedHashMap<>();
  try{
   if(!line.isEmpty())for(String item:line.split(" ",-1)){
    int split=item.indexOf('#');String label="";
    if(split>=0){
     String encoded=item.substring(split+1);item=item.substring(0,split);
     if(encoded.length()>128)throw new IllegalArgumentException();
     label=new String(Base64.getUrlDecoder().decode(encoded),java.nio.charset.StandardCharsets.UTF_8)
       .replaceAll("[\\p{Cc}\\p{Cf}\\p{Zl}\\p{Zp}]"," ").trim();
    }
    Matcher match=ITEM.matcher(item);
    if(!match.matches()||!AdbPort.validName(match.group(1)))throw new IllegalArgumentException();
    int x=Integer.parseInt(match.group(2)),y=Integer.parseInt(match.group(3)),port=Integer.parseInt(match.group(4));
    if(x>255||y>254||port>65535)throw new IllegalArgumentException();
    String name=match.group(1),owner=item.substring(0,item.indexOf('.'));
    if(name.contains("远程桌面")||name.matches("(?i)(?:.*[-_])?(?:rdp|mstsc|remote[-_]?desktop)\\d*(?:[-_].*)?"))continue;
    Target target=live.get(item);
    if(target==null)target=new Target(x,y,port);
    target.label=label.isEmpty()?name+" · "+owner:label+" · "+name;
    next.put(item,target);
   }
  }catch(IllegalArgumentException|UnknownHostException e){next.clear();}
  live=next;
 }
}
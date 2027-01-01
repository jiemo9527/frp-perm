package io.github.jiemo9527.frpwadb;
final class MirrorLife {
 // Only the control writer knows which touches actually reached the wire.
 // A null queue entry is a barrier, not stale UI input: release before new gestures.
 interface Sink {boolean write(byte[] data,java.util.function.BooleanSupplier allowed)throws Exception;}
 static final class Output {
  private final Sink sink;
  private byte[] held;
  Output(Sink sink){this.sink=sink;}
  void send(MirrorLife life,int ticket,byte[] data)throws Exception{
   if(data==null){
    if(held!=null){
     byte[] up=held.clone();up[1]=1;up[22]=up[23]=0;
     sink.write(up,life::live);held=null;
    }
    return;
   }
   if(!life.allowed(ticket)||!sink.write(data,()->life.allowed(ticket)))return;
   if(data[0]==2)held=data[1]==0||data[1]==2?data:null;
  }
 }
 volatile boolean visible,attached,pip,closed;
 private volatile boolean resumed;
 private final Visits visits;
 final Visits.Target target;
 MirrorLife(Visits visits,Visits.Target target){this.visits=visits;this.target=target;}
 private volatile int epoch;
 int ticket(){return epoch;}
 boolean allowed(int ticket){return input()&&ticket==epoch;}
 // A dismissal can deliver the PiP exit callback before onStop. Expansion
 // resumes the Activity instead, in either callback order.
 private boolean leavingPip;
 void picture(boolean small){leavingPip=pip&&!small&&!resumed;pip=small;if(small)epoch++;}
 void detach(){attached=false;epoch++;}
 void pause(){resumed=false;epoch++;}
 void resume(){leavingPip=false;resumed=true;}
 void stop(boolean finishing){visible=false;closed|=finishing||pip||leavingPip;}
 boolean live(){return !closed&&target!=null&&visits.find(target.id)==target;}
 boolean input(){return live()&&visible&&attached&&!pip&&resumed;}
 // Display thread owns the pending codec index; keep at most one during detachment.
 int present(Video.Output frames){
  if(!visible||!attached||!live())return -1;
  int index=frames.latest;frames.latest=-1;return index;
 }
}
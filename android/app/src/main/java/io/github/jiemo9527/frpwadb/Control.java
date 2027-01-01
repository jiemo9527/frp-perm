package io.github.jiemo9527.frpwadb;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;

final class Control {
 static byte[] key(int code){
  ByteBuffer b=ByteBuffer.allocate(28);
  for(int action=0;action<2;action++)b.put((byte)0).put((byte)action).putInt(code).putLong(0);
  return b.array();
 }
 static int[] fit(int w,int h,int vw,int vh){
  float scale=Math.min((float)w/vw,(float)h/vh);
  return new int[]{Math.round(scale*vw),Math.round(scale*vh)};
 }
 // SurfaceView itself is fitted to the stream. Never begin a gesture in a black bar.
 static byte[] touch(int action,float x,float y,int w,int h,int vw,int vh){
  if(w<=0||h<=0||vw<=0||vh<=0||action==0&&(x<0||y<0||x>=w||y>=h))return null;
  int px=Math.min(vw-1,Math.max(0,(int)(x*vw/w)));
  int py=Math.min(vh-1,Math.max(0,(int)(y*vh/h)));
  return ByteBuffer.allocate(32).put((byte)2).put((byte)action).putLong(-2)
    .putInt(px).putInt(py).putShort((short)vw).putShort((short)vh)
    .putShort((short)(action==1||action==3?0:-1)).putLong(0).array();
 }
 static byte[] text(String text){
  byte[] bytes=text.getBytes(StandardCharsets.UTF_8);
  return ByteBuffer.allocate(14+bytes.length).put((byte)9).putLong(0).put((byte)1).putInt(bytes.length).put(bytes).array();
 }
}

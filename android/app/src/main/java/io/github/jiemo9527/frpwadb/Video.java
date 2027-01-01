package io.github.jiemo9527.frpwadb;
import java.io.*;
import java.math.BigInteger;
import java.security.MessageDigest;
import java.util.Locale;

final class Video {
 static final class Timing {
  private long previous=-1,arrival,lag;
  // Only compare intervals: the source and receiver clocks have different origins.
  long drift(long pts,long now){
   lag=previous<0||pts<previous?0:Math.max(0,lag+(now-arrival)-(pts-previous));
   previous=pts;arrival=now;return lag;
  }
 }
 static final class Output {
  int latest=-1;
  // Return the buffer to release without rendering, never a compressed packet.
  int accept(int index,boolean config){
   if(config)return index;
   int old=latest;latest=index;return old;
  }
 }

 static boolean valid(byte[] bytes)throws Exception{
  byte[] sha=MessageDigest.getInstance("SHA-256").digest(bytes);
  return String.format(Locale.ROOT,"%064x",new BigInteger(1,sha)).equals(
    "8588238c9a5a00aa542906b6ec7e6d5541d9ffb9b5d0f6e1bc0e365e2303079e");
 }
 static int[] size(DataInputStream in)throws IOException{
  if(in.readInt()!=0x68323634)throw new IOException();
  int w=in.readInt(),h=in.readInt();
  if(w<=0||h<=0||w>1280||h>1280)throw new IOException();
  return new int[]{w,h};
 }
}

package io.github.jiemo9527.frpwadb;
import com.google.zxing.*;
import com.google.zxing.common.*;
import com.google.zxing.qrcode.QRCodeReader;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.*;

final class QrCode {
 // Reads the centre square of a camera frame. The luminance plane comes first in NV21. Returns null when no code is visible.
 // Each combination copes with a different mix of blur, noise and module size.
 static String read(byte[] luma,int w,int h){
  int side=Math.min(w,h);
  LuminanceSource full=new PlanarYUVLuminanceSource(luma,w,h,(w-side)/2,(h-side)/2,side,side,false),half=half(luma,w,h,side);
  for(Binarizer b:new Binarizer[]{new HybridBinarizer(half),new HybridBinarizer(full),new GlobalHistogramBinarizer(half)}){
   Map<DecodeHintType,Object> hints=new EnumMap<>(DecodeHintType.class);hints.put(DecodeHintType.TRY_HARDER,true);
   try{return new QRCodeReader().decode(new BinaryBitmap(b),hints).getText();}catch(ReaderException e){/* try the next one */}
  }
  return null;
 }
 private static LuminanceSource half(byte[] luma,int w,int h,int side){
  int n=side/2,x0=(w-side)/2,y0=(h-side)/2;byte[] out=new byte[n*n];
  for(int y=0;y<n;y++)for(int x=0,p=(y0+2*y)*w+x0;x<n;x++,p+=2)out[y*n+x]=(byte)(((luma[p]&255)+(luma[p+1]&255)+(luma[p+w]&255)+(luma[p+w+1]&255))>>2);
  return new PlanarYUVLuminanceSource(out,n,n,0,0,n,n,false);
 }
 // Collects the codes the panel cycles through, see identityParts in server/lan/qr.go.
 static final class Parts {
  private String tag="";private String[] got=new String[0];
  synchronized int count(){int n=0;for(String s:got)if(s!=null)n++;return n;}
  synchronized int total(){return got.length;}
  // Returns the whole code once every part is in, null before that.
  synchronized String add(String text)throws Exception{
   if(text==null||!text.matches("(?s)FRP2:[1-9][1-9].{4,}"))throw new IOException("这不是面板的配置二维码");
   int i=text.charAt(5)-'0',n=text.charAt(6)-'0';String t=text.substring(6,10);
   if(i>n)throw new IOException("这不是面板的配置二维码");
   if(!t.equals(tag)){tag=t;got=new String[n];}
   got[i-1]=text.substring(10);
   if(count()<n)return null;
   String body=String.join("",got);byte[] sum=MessageDigest.getInstance("SHA-256").digest(body.getBytes(StandardCharsets.UTF_8));
   if(!t.substring(1).equals(Profile.encode45(sum[0]&255,sum[1]&255))){tag="";got=new String[0];throw new IOException("读取有误，请继续对准");}
   return "FRP1:"+body;
  }
 }
}

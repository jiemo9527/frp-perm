package io.github.jiemo9527.frpwadb;
import com.google.zxing.*;
import com.google.zxing.common.*;
import com.google.zxing.qrcode.QRCodeReader;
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
}

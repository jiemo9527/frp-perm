package io.github.jiemo9527.frpwadb;
import com.google.zxing.*;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;
import java.util.*;

final class QrCode {
 // Reads the centre square of a camera frame. The luminance plane comes first in NV21. Returns null when no code is visible.
 static String read(byte[] luma,int w,int h){
  int side=Math.min(w,h);
  LuminanceSource src=new PlanarYUVLuminanceSource(luma,w,h,(w-side)/2,(h-side)/2,side,side,false);
  Map<DecodeHintType,Object> hints=new EnumMap<>(DecodeHintType.class);hints.put(DecodeHintType.TRY_HARDER,true);
  try{return new QRCodeReader().decode(new BinaryBitmap(new HybridBinarizer(src)),hints).getText();}
  catch(ReaderException e){return null;}
 }
}

package io.github.jiemo9527.frpwadb;
import java.io.*;
import java.math.BigInteger;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.time.*;
import java.time.format.DateTimeFormatter;
import java.util.*;

// Rebuilds the certificates and key from the parts in the QR code, byte for byte as server/lan/qr.go checks them.
final class Der {
 static final String CA="FRP device CA";
 private static final byte[] SIG=hex("300a06082a8648ce3d040302"),KEY=hex("301306072a8648ce3d020106082a8648ce3d030107");
 private static byte[] hex(String s){byte[] b=new byte[s.length()/2];for(int i=0;i<b.length;i++)b[i]=(byte)Integer.parseInt(s.substring(2*i,2*i+2),16);return b;}
 private static byte[] join(byte[]... parts){ByteArrayOutputStream o=new ByteArrayOutputStream();for(byte[] p:parts)o.write(p,0,p.length);return o.toByteArray();}
 private static byte[] der(int tag,byte[]... parts){
  byte[] b=join(parts);int n=b.length;
  byte[] head=n<128?new byte[]{(byte)tag,(byte)n}:n<256?new byte[]{(byte)tag,(byte)0x81,(byte)n}:new byte[]{(byte)tag,(byte)0x82,(byte)(n>>8),(byte)n};
  return join(head,b);
 }
 private static byte[] integer(byte[] b){return der(2,new BigInteger(1,b).toByteArray());}
 private static byte[] name(String cn){return der(0x30,der(0x31,der(0x30,hex("0603550403"),der(cn.contains("_")?0x0c:0x13,cn.getBytes(StandardCharsets.UTF_8)))));}
 private static byte[] time(long t){return der(0x17,DateTimeFormatter.ofPattern("yyMMddHHmmss'Z'",Locale.ROOT).withZone(ZoneOffset.UTC).format(Instant.ofEpochSecond(t)).getBytes(StandardCharsets.US_ASCII));}
 // Kind 1 marks a CA from before Go moved key IDs from SHA-1 to SHA-256.
 static byte[] keyId(byte[] root,int kind)throws Exception{
  if(kind!=0&&kind!=1)throw new IOException("二维码内容不正确，请在面板重新显示");
  return Arrays.copyOf(MessageDigest.getInstance(kind==1?"SHA-1":"SHA-256").digest(root),20);
 }
 static byte[] tbs(String subject,byte[] serial,long from,long to,byte[] point,byte[] id,boolean ca){
  byte[] ext=ca?der(0x30,hex("300e0603551d0f0101ff040403020284"),hex("30120603551d130101ff040830060101ff020100"),hex("301d0603551d0e04160414"),id)
   :der(0x30,hex("300e0603551d0f0101ff040403020780"),hex("30130603551d25040c300a06082b06010505070302"),hex("300c0603551d130101ff04023000"),hex("301f0603551d23041830168014"),id);
  return der(0x30,hex("a003020102"),integer(serial),SIG,name(CA),der(0x30,time(from),time(to)),name(subject),der(0x30,KEY,der(3,new byte[1],point)),der(0xa3,ext));
 }
 static byte[] cert(byte[] tbs,byte[] sig){return der(0x30,tbs,SIG,der(3,new byte[1],der(0x30,integer(Arrays.copyOf(sig,32)),integer(Arrays.copyOfRange(sig,32,64)))));}
 static byte[] key(byte[] d,byte[] point){return der(0x30,hex("020100"),KEY,der(4,der(0x30,hex("020101"),der(4,d),der(0xa1,der(3,new byte[1],point)))));}
 // Compressed P-256 point to the uncompressed form.
 static byte[] point(byte[] c)throws IOException{
  BigInteger one=BigInteger.ONE,p=one.shiftLeft(256).subtract(one.shiftLeft(224)).add(one.shiftLeft(192)).add(one.shiftLeft(96)).subtract(one);
  BigInteger b=new BigInteger("5ac635d8aa3a93e7b3ebbd55769886bc"+"651d06b0cc53b0f63bce3c3e27d2604b",16),x=new BigInteger(1,Arrays.copyOfRange(c,1,33));
  BigInteger square=x.pow(3).subtract(x.multiply(BigInteger.valueOf(3))).add(b).mod(p),y=square.modPow(p.add(one).shiftRight(2),p);
  if(c[0]!=2&&c[0]!=3||x.compareTo(p)>=0||!y.multiply(y).mod(p).equals(square))throw new IOException("二维码内容不正确，请在面板重新显示");
  if(y.testBit(0)!=(c[0]==3))y=p.subtract(y);
  byte[] out=new byte[65],v=y.toByteArray();out[0]=4;System.arraycopy(c,1,out,1,32);
  int n=Math.min(32,v.length);System.arraycopy(v,v.length-n,out,65-n,n);return out;
 }
}

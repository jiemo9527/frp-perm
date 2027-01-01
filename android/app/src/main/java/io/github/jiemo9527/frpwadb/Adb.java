package io.github.jiemo9527.frpwadb;
import java.io.*;
import java.math.BigInteger;
import java.nio.*;
import java.security.*;
import java.security.interfaces.RSAPublicKey;
import java.util.Base64;
import static java.nio.charset.StandardCharsets.US_ASCII;

// Classic ADB AUTH. No unauthenticated hosts, pairing operations or TLS downgrade.
final class Adb {
 static final byte[] EMPTY=new byte[0];
 static byte[] publicKey(RSAPublicKey key){
  BigInteger n=key.getModulus(),word=BigInteger.ONE.shiftLeft(32);
  ByteBuffer out=ByteBuffer.allocate(524).order(ByteOrder.LITTLE_ENDIAN);
  out.putInt(64).putInt(n.modInverse(word).negate().intValue());
  for(BigInteger value:new BigInteger[]{n,BigInteger.ONE.shiftLeft(4096).mod(n)}){
   for(int i=0;i<64;i++)out.putInt(value.shiftRight(32*i).intValue());
  }
  return out.putInt(key.getPublicExponent().intValue()).array();
 }
 static void send(OutputStream out,String name,int a,int b,byte[] data)throws IOException{
  ByteBuffer h=ByteBuffer.allocate(24+data.length).order(ByteOrder.LITTLE_ENDIAN);
  int sum=0;for(byte v:data)sum+=v&255;
  h.put(name.getBytes(US_ASCII)).putInt(a).putInt(b).putInt(data.length).putInt(sum).putInt(~h.getInt(0)).put(data);
  synchronized(out){out.write(h.array());out.flush();}
 }
 static final class Packet {
  final String tag;final int a,b;final byte[] data;
  Packet(InputStream in)throws IOException{
   DataInputStream d=new DataInputStream(in);
   byte[] header=new byte[24];d.readFully(header);
   ByteBuffer h=ByteBuffer.wrap(header).order(ByteOrder.LITTLE_ENDIAN);
   tag=new String(header,0,4,US_ASCII);a=h.getInt(4);b=h.getInt(8);
   int size=h.getInt(12);
   if(size<0||size>1024*1024||h.getInt(20)!=~h.getInt(0))throw new IOException();
   data=new byte[size];d.readFully(data);
  }
 }
 static final class Session {
  final int chunk;
  final boolean window;
  Session(int chunk,boolean window){this.chunk=chunk;this.window=window;}
 }
 static Session login(InputStream in,OutputStream out,KeyPair key)throws Exception{
  send(out,"CNXN",0x01000001,1024*1024,"host::features=delayed_ack".getBytes(US_ASCII));
  for(int step=0;;step++){
   Packet p=new Packet(in);
   if(p.tag.equals("CNXN")&&step>0&&p.b>=4096){
    String banner=new String(p.data,US_ASCII).replace("\0","");
    boolean window=false;
    int properties=banner.indexOf("::");
    if(properties>=0)for(String field:banner.substring(properties+2).split(";")){
     if(field.startsWith("features="))window=java.util.Arrays.asList(field.substring(9).split(",")).contains("delayed_ack");
    }
    return new Session(Math.min(p.b,65536),window);
   }
   if(p.tag.equals("STLS"))throw new IOException("该服务要求无线配对 TLS，请选择已启用 RSA 授权的固定 ADB 服务");
   if(!p.tag.equals("AUTH")||p.a!=1||p.data.length!=20||step>1)throw new IOException("未通过 ADB 授权");
   if(step==0){
    // adbd supplies the digest, not the message. Sign the SHA-1 DigestInfo once.
    Signature signer=Signature.getInstance("NONEwithRSA");signer.initSign(key.getPrivate());
    signer.update(new byte[]{48,33,48,9,6,5,43,14,3,2,26,5,0,4,20});signer.update(p.data);
    send(out,"AUTH",2,0,signer.sign());
   }else{
    String pub=Base64.getEncoder().encodeToString(publicKey((RSAPublicKey)key.getPublic()));
    send(out,"AUTH",3,0,(pub+" frp@android\0").getBytes(US_ASCII));
   }
  }
 }
}
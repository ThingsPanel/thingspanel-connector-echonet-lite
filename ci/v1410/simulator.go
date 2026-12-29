package main
import (
 "net"
 "encoding/binary"
 "log"
 "bytes"
)
func main(){
 c,err:=net.ListenUDP("udp4",&net.UDPAddr{Port:3610});if err!=nil{log.Fatal(err)}
 defer c.Close()
 buf:=make([]byte,512)
 for{
 n,from,err:=c.ReadFromUDP(buf);if err!=nil{log.Fatal(err)}
 r:=buf[:n];if n<12 || r[0]!=0x10 || r[1]!=0x81 || r[10]!=0x62 || !bytes.Equal(r[4:7],[]byte{5,255,1}){continue}
 var body []byte
 switch {
 case bytes.Equal(r[7:10],[]byte{2,0x88,1}) && bytes.Equal(r[11:],[]byte{1,0xe7,0}):
   body=[]byte{1,0xe7,4,0,0,0,0};v:=int32(-125);binary.BigEndian.PutUint32(body[3:],uint32(v))
 case bytes.Equal(r[7:10],[]byte{1,0x30,1}) && bytes.Equal(r[11:],[]byte{4,0x80,0,0xb0,0,0xb3,0,0xbb,0}):
   body=[]byte{4,0x80,1,0x31,0xb0,1,0x43,0xb3,1,24,0xbb,1,251}
 default:continue
 }
 out:=append([]byte{0x10,0x81,r[2],r[3],r[7],r[8],r[9],r[4],r[5],r[6],0x72},body...)
 from.Port=3610;if _,err=c.WriteToUDP(out,from);err!=nil{log.Print("reply failed")}
 }
}

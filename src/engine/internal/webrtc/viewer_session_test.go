package webrtc
import (
 "net/http/httptest"
 "testing"
 "time"
 "github.com/AlexxIT/go2rtc/internal/api/ws"
 "github.com/AlexxIT/go2rtc/pkg/webrtc"
 pion "github.com/pion/webrtc/v4"
)
func TestViewerSessionClosesPeer(t *testing.T){
 for _,bound:=range []bool{false,true}{
  pc,err:=pion.NewPeerConnection(pion.Configuration{});if err!=nil{t.Fatal(err)}
  conn:=webrtc.NewConn(pc);defer conn.Close()
  query:="";if bound{query="?viewer_session=1"}
  tr:=&ws.Transport{Request:httptest.NewRequest("GET","http://localhost/api/ws"+query,nil)}
  bindViewerSession(tr,conn);tr.Close()
  end:=time.Now().Add(time.Second);for bound&&pc.ConnectionState()!=pion.PeerConnectionStateClosed&&time.Now().Before(end){time.Sleep(time.Millisecond)}
  if (pc.ConnectionState()==pion.PeerConnectionStateClosed)!=bound{t.Fatal("peer lifecycle not bound as requested")}
 }
}

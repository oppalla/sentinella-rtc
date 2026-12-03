package webrtc
import (
 "github.com/AlexxIT/go2rtc/internal/api/ws"
 "github.com/AlexxIT/go2rtc/pkg/webrtc"
)
func bindViewerSession(tr *ws.Transport,conn *webrtc.Conn){
 if tr.Request.URL.Query().Get("viewer_session")=="1"{tr.OnClose(func(){_ = conn.Close()})}
}

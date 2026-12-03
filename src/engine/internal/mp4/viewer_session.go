package mp4
import "github.com/AlexxIT/go2rtc/internal/api/ws"
func stopViewerMSE(tr *ws.Transport,_ *ws.Message)error{
 if tr.Request.URL.Query().Get("viewer_session")!="1"{return nil}
 tr.WithContext(func(ctx map[any]any){ctx["viewer_prefer_rtc"]=true;if stop,ok:=ctx["viewer_mse_stop"].(func());ok{stop()}})
 return nil
}

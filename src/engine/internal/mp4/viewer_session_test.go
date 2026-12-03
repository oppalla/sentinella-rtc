package mp4
import (
 "net/http/httptest"
 "testing"
 "github.com/AlexxIT/go2rtc/internal/api/ws"
)
func TestViewerMSEStop(t *testing.T){
 tr:=&ws.Transport{Request:httptest.NewRequest("GET","http://localhost/api/ws?viewer_session=1",nil)}
 called:=false;tr.WithContext(func(ctx map[any]any){ctx["viewer_mse_stop"]=func(){called=true}})
 if err:=stopViewerMSE(tr,nil);err!=nil||!called{t.Fatal("MSE not released")}
 tr=&ws.Transport{Request:httptest.NewRequest("GET","http://localhost/api/ws?viewer_session=1",nil)}
 _ = stopViewerMSE(tr,nil)
 tr.WithContext(func(ctx map[any]any){if value,_:=ctx["viewer_prefer_rtc"].(bool);!value{t.Fatal("early stop not remembered")}})
}

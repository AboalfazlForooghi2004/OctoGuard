package neutron
import("context";"fmt";"net/http";"net/http/httptest";"testing";"strings";"crypto/tls")
func TestClient(t *testing.T){
 id:="00000000-0000-0000-0000-000000000001"
 s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.Method!="GET"||r.URL.Path!="/v2.0/ports/"+id||r.Header.Get("X-Auth-Token")!="test"{t.Error("wrong request")}
  fmt.Fprintf(w,`{"port":{"id":%q,"project_id":"project","binding:host_id":"host","device_owner":"compute:nova","binding:vif_type":"ovs","binding:vnic_type":"normal","status":"ACTIVE","revision_number":1,"binding:profile":{}}}`,id)
 }))
 defer s.Close()
 c,e:=New(s.URL+"/v2.0","test",true);if e!=nil{t.Fatal(e)}
 p,e:=c.Get(context.Background(),id);if e!=nil||p.Project!="project"{t.Fatal(p,e)}
 if _,e=New(s.URL+"/v2.0","test",false);e==nil{t.Fatal("insecure endpoint accepted")}
}
func TestRedirectAndMissingBinding(t *testing.T){
 id:="00000000-0000-0000-0000-000000000001"
 for _,redirect:=range []bool{false,true}{
  s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   if redirect{http.Redirect(w,r,"/other",302);return}
   fmt.Fprintf(w,`{"port":{"id":%q,"project_id":"project"}}`,id)
  }))
  c,e:=New(s.URL+"/v2.0","test",true);if e!=nil{t.Fatal(e)}
  if _,e=c.Get(context.Background(),id);e==nil{t.Fatal("accepted unverified response")}
  s.Close()
 }
}

func TestCatalogEndpointPrefix(t *testing.T){
 id:="00000000-0000-0000-0000-000000000001"
 s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.URL.Path!="/networking/v2.0/ports/"+id{t.Fatal(r.URL.Path)}
  fmt.Fprintf(w,`{"port":{"id":%q,"project_id":"project","binding:host_id":"host","device_owner":"compute:nova","binding:vif_type":"ovs","binding:vnic_type":"normal","status":"ACTIVE","revision_number":1,"binding:profile":{}}}`,id)
 }))
 defer s.Close()
 c,e:=New(s.URL+"/networking/v2.0","test",true);if e!=nil{t.Fatal(e)}
 if _,e=c.Get(context.Background(),id);e!=nil{t.Fatal(e)}
 for _,suffix:=range []string{"/v2.0/ports","/networking/../v2.0","/networking//v2.0"}{if _,e=New(s.URL+suffix,"test",true);e==nil{t.Fatal("accepted invalid endpoint",suffix)}}
}

func TestBoundedResponseAndTLS(t *testing.T){
 id:="00000000-0000-0000-0000-000000000001"
 s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  fmt.Fprintf(w,`{"port":{"id":%q,"project_id":"project","binding:host_id":"host","device_owner":"compute:nova","binding:vif_type":"ovs","binding:vnic_type":"normal","status":"ACTIVE","revision_number":1,"binding:profile":{}}}`,id)
  fmt.Fprint(w,strings.Repeat(" ",1<<20))
 }))
 defer s.Close()
 c,e:=New(s.URL+"/v2.0","test",true);if e!=nil{t.Fatal(e)}
 if tr,ok:=c.http.Transport.(*http.Transport);!ok||tr.Proxy!=nil||tr.TLSClientConfig.MinVersion!=tls.VersionTLS12||tr.TLSClientConfig.InsecureSkipVerify{t.Fatal("unsafe transport")}
 if _,e=c.Get(context.Background(),id);e==nil||!strings.Contains(e.Error(),"size limit"){t.Fatal("oversized response accepted",e)}
 for _,token:=range []string{"token\r\nInjected: x","token with space",strings.Repeat("x",16385)}{
  if _,e:=New(s.URL+"/v2.0",token,true);e==nil{t.Fatal("invalid token accepted")}
 }
 ts:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){t.Error("untrusted TLS reached server")}))
 defer ts.Close()
 c,e=New(ts.URL+"/v2.0","test",false);if e!=nil{t.Fatal(e)}
 if _,e=c.Get(context.Background(),id);e==nil{t.Fatal("untrusted TLS accepted")}
}

package neutron
import("context";"fmt";"net/http";"net/http/httptest";"testing")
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

package neutron

import(
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "net/http"
 "net/http/httptest"
 "reflect"
 "strings"
 "testing"
 "sync"
)

func TestCandidateQuotaContract(t *testing.T){
 const id="00000000-0000-0000-0000-000000000001"
 for _,scenario:=range []string{"success","missing extension","foreign project","absent quota","no-op","over max","stale before PUT","conditional conflict","forbidden","wrong readback","unverified update","redirect"}{
  t.Run(scenario,func(t *testing.T){
   var mu sync.Mutex
   puts,gets:=0,0
   revision:=int64(7);limit:=uint32(20)
   scope:=quotaScope{PortID:id,Project:"project",Host:"host",Max:40}
   target:=uint32(30)
   if scenario=="over max"{target=41}
   if scenario=="no-op"{target=20}
   s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
    mu.Lock();defer mu.Unlock()
    if r.Header.Get("X-Auth-Token")!="token"{t.Error("missing token")}
    if strings.HasPrefix(r.URL.Path,"/v2.0/extensions/"){
     a:=strings.TrimPrefix(r.URL.Path,"/v2.0/extensions/")
     if r.Method!=http.MethodGet{t.Error("extension mutation")}
     if scenario=="missing extension"&&a==candidateQuotaAlias{w.WriteHeader(404);return}
     fmt.Fprintf(w,`{"extension":{"alias":%q}}`,a);return
    }
    if r.URL.Path!="/v2.0/ports/"+id{t.Error("unexpected path");w.WriteHeader(404);return}
    project:="project";if scenario=="foreign project"{project="foreign"}
    if r.Method==http.MethodGet{
     gets++
     if scenario=="stale before PUT"&&gets==2{revision++}
     if scenario=="wrong readback"&&puts>0{limit=25}
    }else if r.Method==http.MethodPut{
     puts++
     if r.Header.Get("If-Match")!=`"revision_number=7"`{t.Error("wrong revision match")}
     var body map[string]map[string]uint32
     if json.NewDecoder(r.Body).Decode(&body)!=nil||!reflect.DeepEqual(body,map[string]map[string]uint32{"port":{"ovn_ct_zone_limit":30}}){t.Error("unexpected update body")}
     switch scenario{
     case "conditional conflict": w.WriteHeader(412);return
     case "forbidden":w.WriteHeader(403);return
     case "redirect":http.Redirect(w,r,"/elsewhere",307);return
     case "unverified update":w.WriteHeader(200);fmt.Fprint(w,`{"port":{}}`);return
     }
     limit=30;revision++
    }else{t.Error("unexpected method");w.WriteHeader(405);return}
    p:=map[string]any{"id":id,"project_id":project,"binding:host_id":"host","device_owner":"compute:nova","binding:vif_type":"ovs","binding:vnic_type":"normal","status":"ACTIVE","revision_number":revision,"binding:profile":map[string]any{}}
    if scenario!="absent quota"{p["ovn_ct_zone_limit"]=limit}
    json.NewEncoder(w).Encode(map[string]any{"port":p})
   }))
   defer s.Close()
   c,err:=New(s.URL+"/v2.0","token",true);if err!=nil{t.Fatal(err)}
   plan,err:=c.planCandidateQuota(context.Background(),scope,target)
   switch scenario{
   case "missing extension","foreign project","absent quota","over max","no-op":
    if err==nil{t.Fatal("invalid plan accepted")}
   default:
    if err!=nil{t.Fatal(err)}
    got,err:=c.applyCandidateQuota(context.Background(),plan)
    switch scenario{
    case "success":
     if err!=nil||got.Limit==nil||*got.Limit!=30{t.Fatal("valid update failed",err)}
    case "stale before PUT","conditional conflict":
     if !errors.Is(err,errQuotaStale){t.Fatal("expected stale",err)}
    default:
     if !errors.Is(err,errQuotaUncertain){t.Fatal("expected uncertain",err)}
    }
   }
   mu.Lock();defer mu.Unlock()
   want:=1
   switch scenario{case "missing extension","foreign project","absent quota","over max","no-op","stale before PUT":want=0}
   if puts!=want{t.Fatalf("PUT count=%d expected %d",puts,want)}
  })
 }
}

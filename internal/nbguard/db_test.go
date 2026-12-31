package nbguard

import (
 "context"
 "encoding/json"
 "testing"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/neutron"
)

func TestCASWaitsBeforeUpdates(t *testing.T){
 b:=[]Row{{"_uuid":[]any{"uuid","one"},"name":"p","type":"","options":encodeMap(map[string]string{"ct-zone-limit":"20","other":"keep"}),"external_ids":encodeMap(map[string]string{})}}
 a:=[]Row{{"_uuid":b[0]["_uuid"],"name":"p","type":"","options":encodeMap(map[string]string{"ct-zone-limit":"30","other":"keep"}),"external_ids":b[0]["external_ids"]}}
 for _,fail:=range []bool{false,true}{
  d:=DB{NB:"unix:/test",Run:func(_ context.Context,cmd string,args ...string)([]byte,error){
   if cmd!="ovsdb-client"||args[0]!="transact"||args[1]!="unix:/test"{t.Fatal(cmd,args)}
   var req []any;if err:=json.Unmarshal([]byte(args[2]),&req);err!=nil{t.Fatal(err)}
   if len(req)!=3||req[0]!="OVN_Northbound"{t.Fatal(req)}
   w:=req[1].(map[string]any);u:=req[2].(map[string]any)
   if w["op"]!="wait"||w["timeout"]!=float64(0)||u["op"]!="update"{t.Fatal(req)}
   m,err:=mapValues(u["row"].(map[string]any)["options"]);if err!=nil||m["other"]!="keep"||m["ct-zone-limit"]!="30"{t.Fatal(m,err)}
   if fail{return []byte(`[{"error":"timed out"},null]`),nil}
   return []byte(`[{},{"count":1}]`),nil
  }}
  if (d.CAS(context.Background(),b,a)!=nil)!=fail{t.Fatal("unexpected CAS result")}
 }
}
func TestValidateRejectsOverlap(t *testing.T){
 id:="00000000-0000-0000-0000-000000000001"
 p:=Policy{Capacity:100,Reserve:20,Tenants:[]Tenant{{Project:"a",Ports:[]string{id},Budget:40},{Project:"b",Ports:[]string{id},Budget:40}}}
 if validate(p)==nil{t.Fatal("accepted duplicate ownership")}
}

func TestVerifyExternalIDs(t *testing.T){
 r:=int64(7)
 n:=neutron.Port{Project:"project-a",Host:"host-a",Owner:"compute:nova",Revision:&r}
 good:=map[string]string{"neutron:revision_number":"7","neutron:device_owner":"compute:nova","neutron:project_id":"project-a","neutron:host_id":"host-a"}
 if err:=verifyExternalIDs(good,n);err!=nil{t.Fatal(err)}
 for k,v:=range good{
  delete(good,k)
  if verifyExternalIDs(good,n)==nil{t.Fatalf("missing %s accepted",k)}
  good[k]="foreign"
  if verifyExternalIDs(good,n)==nil{t.Fatalf("mismatched %s accepted",k)}
  good[k]=v
 }
 n.Revision=nil
 if verifyExternalIDs(good,n)==nil{t.Fatal("missing Neutron revision accepted")}
}

package nbguard

import (
 "context"
 "encoding/json"
 "os"
 "testing"
 "time"

 "github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
)

// TestRealClusterCAS is intentionally opt-in. The harness provisions three
// actual clustered OVSDB servers, kills leaders and removes quorum.
func TestRealClusterCAS(t *testing.T) {
 endpoint:=os.Getenv("OCTOGUARD_HA_NB")
 if endpoint=="" {t.Skip("requires isolated clustered NB lab")}
 mode:=os.Getenv("OCTOGUARD_HA_MODE")
 snapshot:=os.Getenv("OCTOGUARD_HA_SNAPSHOT")
 d:=DB{Run:ovs.RunCommand,NB:endpoint}
 deadline:=10*time.Second
 if mode=="noquorum"{deadline=4*time.Second}
 ctx,cancel:=context.WithTimeout(context.Background(),deadline);defer cancel()
 collect:=func()[]Row{
  rows:=[]Row{}
  for _,id:=range []string{"ha-p1","ha-p2"}{
   r,err:=d.logical(ctx,id);if err!=nil{t.Fatal(err)}
   rows=append(rows,r)
  }
  return rows
 }
 limits:=func(rows []Row)[]string{
  out:=[]string{}
  for _,r:=range rows{
   opts,err:=mapValues(r["options"]);if err!=nil||opts["octoguard-ha"]!="preserve"{t.Fatalf("unrelated option changed: %v %v",opts,err)}
   out=append(out,opts["ct-zone-limit"])
  }
  return out
 }
 target:=func(rows []Row,limit string)[]Row{
  out:=[]Row{}
  for _,r:=range rows{
   copy:=Row{};for k,v:=range r{copy[k]=v}
   m,err:=mapValues(r["options"]);if err!=nil{t.Fatal(err)}
   m["ct-zone-limit"]=limit;copy["options"]=encodeMap(m)
   out=append(out,copy)
  }
  return out
 }
 assertLimit:=func(rows []Row,want string){t.Helper();for _,v:=range limits(rows){if v!=want{t.Fatalf("wanted %s, got %v",want,limits(rows))}}}
 switch mode{
 case "initial":
  before:=collect();assertLimit(before,"20")
  if err:=d.CAS(ctx,before,target(before,"30"));err!=nil{t.Fatal(err)}
  assertLimit(collect(),"30")
 case "failover":
  before:=collect();assertLimit(before,"30")
  // Only the second row has a stale precondition. The first update must
  // not be applied if any later wait fails.
  stale:=append([]Row(nil),before...)
  stale[1]=target(before[1:],"20")[0]
  if err:=d.CAS(ctx,stale,target(before,"99"));err==nil{t.Fatal("stale CAS unexpectedly succeeded")}
  assertLimit(collect(),"30")
  if err:=d.CAS(ctx,before,target(before,"40"));err!=nil{t.Fatal(err)}
  fresh:=collect();assertLimit(fresh,"40")
  raw,err:=json.Marshal(fresh);if err!=nil{t.Fatal(err)}
  if err=os.WriteFile(snapshot,raw,0600);err!=nil{t.Fatal(err)}
 case "noquorum":
  raw,err:=os.ReadFile(snapshot);if err!=nil{t.Fatal(err)}
  var before []Row;if err=json.Unmarshal(raw,&before);err!=nil{t.Fatal(err)}
  assertLimit(before,"40")
  if err=d.CAS(ctx,before,target(before,"45"));err==nil{t.Fatal("CAS acknowledged without quorum")}
  // Error or timeout means indeterminate outcome, NOT proof of no write.
 case "recovered":
  rows:=collect()
  got:=limits(rows)
  if len(got)!=2||got[0]!=got[1]||(got[0]!="40"&&got[0]!="45"){t.Fatalf("non-atomic or foreign recovery state: %v",got)}
  t.Logf("RECOVERED_CLUSTER_LIMITS=%v",got)
 default:t.Fatal("unknown cluster test mode")
 }
}

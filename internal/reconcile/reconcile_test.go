package reconcile

import (
 "context"
 "errors"
 "testing"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/allocator"
)
type fake struct { s ovs.Snapshot; fail uint16; writes []uint16 }
func (f *fake) Read(_ context.Context,_ []uint16)(ovs.Snapshot,error){return f.s,nil}
func(f *fake) Set(_ context.Context,z uint16,l uint32)error{
 f.writes=append(f.writes,z)
 if z==f.fail{return errors.New("injected")}
 v:=f.s.Zones[z];v.Limit=l;f.s.Zones[z]=v;return nil
}
func fixture()*fake{return &fake{s:ovs.Snapshot{Zones:map[uint16]ovs.Zone{1:{ID:1,Limit:40,Count:5},2:{ID:2,Limit:40,Count:5}}}}}
func TestApplyAndRollback(t *testing.T){
 for _,fail:=range []uint16{0,2}{
  f:=fixture();f.fail=fail
  p,e:=Build(f.s,[]allocator.Limit{{Tenant:"a",Zone:1,Entries:20},{Tenant:"a",Zone:2,Entries:60}},80)
  if e!=nil||len(p)!=2||p[0].Zone!=1{t.Fatalf("%+v %v",p,e)}
  e=Apply(context.Background(),f,p)
  if fail==0 {if e!=nil||f.s.Zones[2].Limit!=60{t.Fatal(e)}} else {if e==nil||f.s.Zones[1].Limit!=40{t.Fatal("rollback failed",e)}}
 }
}
func TestRejectUnsafe(t *testing.T){
 f:=fixture()
 for _,l:=range []allocator.Limit{{Zone:1,Entries:0},{Zone:1,Entries:4},{Zone:3,Entries:10}}{
  if _,e:=Build(f.s,[]allocator.Limit{l},80);e==nil{t.Fatalf("accepted %+v",l)}
 }
}

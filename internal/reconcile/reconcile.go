// Package reconcile implements guarded, one-shot reconciliation of explicit
// standalone OVS zone limits. It is not a distributed transaction.
package reconcile

import (
 "context"
 "errors"
 "fmt"
 "sort"
 "time"

 "github.com/AboalfazlForooghi2004/OctoGuard/internal/allocator"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
)

type Backend interface {
 Read(context.Context, []uint16)(ovs.Snapshot,error)
 Set(context.Context,uint16,uint32)error
}
type Change struct {
 Zone uint16 `json:"zone"`
 Before uint32 `json:"before"`
 After uint32 `json:"after"`
}

// Build plans only explicit nonzero overrides. Unknown/inherited settings
// require operator provisioning. Both endpoint sums must fit the budget.
func Build(s ovs.Snapshot, desired []allocator.Limit, budget uint32)([]Change,error){
 out:=[]Change{}
 seen:=map[uint16]bool{}
 var oldSum,newSum uint64
 for _,l:=range desired {
  z,ok:=s.Zones[l.Zone]
  if !ok || z.Limit==0 || l.Entries==0 || seen[l.Zone] {return nil,fmt.Errorf("invalid or unprovisioned zone %d",l.Zone)}
  seen[l.Zone]=true
  if l.Entries<z.Count {return nil,fmt.Errorf("zone %d: desired limit below observed occupancy",l.Zone)}
  oldSum+=uint64(z.Limit);newSum+=uint64(l.Entries)
  if z.Limit!=l.Entries {out=append(out,Change{l.Zone,z.Limit,l.Entries})}
 }
 if oldSum>uint64(budget)||newSum>uint64(budget){return nil,fmt.Errorf("endpoint budget exceeded")}
 sort.Slice(out,func(i,j int)bool{
  a,b:=out[i],out[j]
  if (a.After<a.Before)!=(b.After<b.Before){return a.After<a.Before}
  return a.Zone<b.Zone
 })
 return out,nil
}

// Apply re-reads explicit limits before each write, verifies the result, and
// attempts reverse-order rollback on failure. Never overwrites observed drift.
func Apply(ctx context.Context,b Backend,changes []Change) error {
 attempted:=[]Change{}
 var failure error
 for _,c:=range changes {
  s,e:=b.Read(ctx,nil)
  if e!=nil{failure=e;break}
  z,ok:=s.Zones[c.Zone]
  if !ok||z.Limit!=c.Before||z.Count>c.After{failure=fmt.Errorf("zone %d changed or exceeds target",c.Zone);break}
  attempted=append(attempted,c)
  if e=b.Set(ctx,c.Zone,c.After);e!=nil{failure=e;break}
  s,e=b.Read(ctx,nil)
  if e!=nil{failure=e;break}
  z,ok=s.Zones[c.Zone]
  if !ok||z.Limit!=c.After{failure=fmt.Errorf("zone %d verification failed",c.Zone);break}
 }
 if failure==nil{return nil}
 rollbackCtx,cancel:=context.WithTimeout(context.Background(),15*time.Second)
 defer cancel()
 errs:=[]error{failure}
 for i:=len(attempted)-1;i>=0;i-- {
  c:=attempted[i]
  s,e:=b.Read(rollbackCtx,nil)
  if e!=nil {errs=append(errs,fmt.Errorf("rollback read: %w",e));break}
  z,ok:=s.Zones[c.Zone]
  if ok&&z.Limit==c.Before {continue}
  if !ok||z.Limit!=c.After||z.Count>c.Before {errs=append(errs,fmt.Errorf("rollback skipped zone %d: drift or occupancy; manual recovery required",c.Zone));break}
  if e=b.Set(rollbackCtx,c.Zone,c.Before);e!=nil{errs=append(errs,fmt.Errorf("rollback write: %w",e));break}
  s,e=b.Read(rollbackCtx,nil)
  if e!=nil || s.Zones[c.Zone].Limit!=c.Before{errs=append(errs,fmt.Errorf("rollback verification failed for zone %d",c.Zone));break}
 }
 return errors.Join(errs...)
}

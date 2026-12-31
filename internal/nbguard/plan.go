// Package nbguard implements an explicitly enrolled, single-chassis
// experimental native OVN writer. It never writes local datapath limits.
package nbguard

import (
 "context"
 "fmt"
 "reflect"
 "sort"
 "strconv"
 "strings"

 "github.com/AboalfazlForooghi2004/OctoGuard/internal/allocator"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/neutron"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/ovn"
)

type Tenant struct{Project string `json:"project_id"`;Ports []string `json:"ports"`;Budget uint32 `json:"budget"`}
type Policy struct{Capacity uint32 `json:"capacity"`;Reserve uint32 `json:"reserve"`;Tenants []Tenant `json:"tenants"`}
type PortReader interface{Get(context.Context,string)(neutron.Port,error)}
type Engine struct{DB DB;Neutron PortReader;OVS ovn.Reader;List ovn.ListFunc}
type State struct{
 ID,Project,Host string
 Revision int64
 Zone uint16
 Count,Limit uint32
 NB,SB Row
}
type Change struct{Before State;After Row;Target uint32}
type Plan struct{Policy Policy;Chassis Row;Changes []Change}

func validate(p Policy)error{
 if p.Reserve>=p.Capacity||len(p.Tenants)==0{return fmt.Errorf("invalid capacity or empty policy")}
 seen,projects:=map[string]bool{},map[string]bool{};var total uint64
 for _,t:=range p.Tenants{
  if t.Project==""||projects[t.Project]||len(t.Ports)==0||t.Budget<uint32(len(t.Ports)){return fmt.Errorf("invalid tenant policy")}
  projects[t.Project]=true;total+=uint64(t.Budget)
  for _,id:=range t.Ports{if !neutron.ValidID(id)||seen[id]{return fmt.Errorf("invalid or duplicate enrolled port")};seen[id]=true}
 }
 if total>uint64(p.Capacity-p.Reserve)||len(seen)>256{return fmt.Errorf("budget exceeded or more than 256 enrolled ports")}
 return nil
}
// A live Neutron response and the NB representation must agree on every
// ownership and placement field, not just revision and device owner.
func verifyExternalIDs(ext map[string]string,n neutron.Port)error{
 if n.Revision==nil||ext["neutron:revision_number"]!=strconv.FormatInt(*n.Revision,10)||ext["neutron:device_owner"]!=n.Owner||ext["neutron:project_id"]!=n.Project||ext["neutron:host_id"]!=n.Host{return fmt.Errorf("NB/Neutron revision, project, owner or placement mismatch")}
 return nil
}
func (e Engine) Collect(ctx context.Context,p Policy)(Row,[]State,error){
 if err:=validate(p);err!=nil{return nil,nil,err}
 ch,err:=e.DB.localChassis(ctx);if err!=nil{return nil,nil,err}
 host,ok:=ch["hostname"].(string);if !ok||host==""{return nil,nil,fmt.Errorf("unknown chassis hostname")}
 obs,err:=ovn.Inspect(ctx,e.OVS,e.List);if err!=nil{return nil,nil,err}
 local:=map[string]ovn.Observation{};for _,o:=range obs{local[o.Owner]=o}
 states:=[]State{}
 for _,t:=range p.Tenants{for _,id:=range t.Ports{
  n,err:=e.Neutron.Get(ctx,id);if err!=nil{return nil,nil,err}
  if n.Project!=t.Project||n.Host!=host{return nil,nil,fmt.Errorf("Neutron ownership or placement mismatch")}
  sb,err:=e.DB.binding(ctx,id,ch);if err!=nil{return nil,nil,err}
  nb,err:=e.DB.logical(ctx,id);if err!=nil{return nil,nil,err}
  ext,err:=mapValues(nb["external_ids"]);if err!=nil{return nil,nil,err}
  if err:=verifyExternalIDs(ext,n);err!=nil{return nil,nil,err}
  opts,err:=mapValues(nb["options"]);if err!=nil{return nil,nil,err}
  if requested:=opts["requested-chassis"];requested!=""&&requested!=host&&requested!=ch["name"]{return nil,nil,fmt.Errorf("NB requested chassis not exclusively local")}
  if strings.Contains(opts["requested-chassis"],","){return nil,nil,fmt.Errorf("multiple requested chassis")}
  v,err:=strconv.ParseUint(opts["ct-zone-limit"],10,32)
  o,ok:=local[id]
  if err!=nil||v==0||!ok||!o.Explicit||o.Limit!=uint32(v)||o.Count>o.Limit{return nil,nil,fmt.Errorf("positive native NB/local convergence not established for %s",id)}
  // Canonicalize maps for semantic comparisons across reads.
  nb["options"]=encodeMap(opts);nb["external_ids"]=encodeMap(ext)
  states=append(states,State{ID:id,Project:n.Project,Host:n.Host,Revision:*n.Revision,Zone:o.Zone,Count:o.Count,Limit:o.Limit,NB:nb,SB:sb})
 }}
 sort.Slice(states,func(i,j int)bool{return states[i].ID<states[j].ID})
 return ch,states,nil
}
func (e Engine) Plan(ctx context.Context,p Policy,adaptive bool)(Plan,error){
 ch,states,err:=e.Collect(ctx,p);if err!=nil{return Plan{},err}
 byProject:=map[string][]uint16{};counts:=map[uint16]uint32{};used:=map[string]uint64{}
 for _,s:=range states{byProject[s.Project]=append(byProject[s.Project],s.Zone);counts[s.Zone]=s.Count;used[s.Project]+=uint64(s.Limit)}
 tenants:=[]allocator.Tenant{}
 for _,t:=range p.Tenants{
  if used[t.Project]>uint64(t.Budget){return Plan{},fmt.Errorf("baseline tenant limit above budget")}
  tenants=append(tenants,allocator.Tenant{ID:t.Project,Zones:byProject[t.Project],Budget:t.Budget})
 }
 var limits []allocator.Limit
 if adaptive{limits,err=allocator.Adaptive(p.Capacity,p.Reserve,tenants,counts)}else{limits,err=allocator.Plan(p.Capacity,p.Reserve,tenants)}
 if err!=nil{return Plan{},err}
 desired:=map[uint16]uint32{};for _,l:=range limits{desired[l.Zone]=l.Entries}
 out:=Plan{Policy:p,Chassis:ch,Changes:[]Change{}}
 for _,s:=range states{
  target:=desired[s.Zone];if target==0||target<s.Count{return Plan{},fmt.Errorf("target below occupancy")}
  after:=Row{};for k,v:=range s.NB{after[k]=v}
  m,_:=mapValues(s.NB["options"]);m["ct-zone-limit"]=strconv.FormatUint(uint64(target),10);after["options"]=encodeMap(m)
  // Include unchanged enrolled ports in the CAS waits as well.
  out.Changes=append(out.Changes,Change{Before:s,After:after,Target:target})
 }
 return out,nil
}
func sameIdentity(a,b State)bool{return a.ID==b.ID&&a.Project==b.Project&&a.Host==b.Host&&a.Revision==b.Revision&&a.Zone==b.Zone&&reflect.DeepEqual(a.SB,b.SB)}
// Match verifies exact enrolled identities, placement and NB/local state.
// The count is dynamic; callers check decreases against the latest count.
func (e Engine) Match(ctx context.Context,p Plan,after bool,rollback bool)error{
 ch,states,err:=e.Collect(ctx,p.Policy);if err!=nil{return err}
 if !reflect.DeepEqual(ch,p.Chassis)||len(states)!=len(p.Changes){return fmt.Errorf("chassis or enrollment drift")}
 for i,s:=range states{
  c:=p.Changes[i];want,limit:=c.Before.NB,c.Before.Limit
  if after{want,limit=c.After,c.Target}
  if !sameIdentity(s,c.Before)||!reflect.DeepEqual(s.NB,want)||s.Limit!=limit{return fmt.Errorf("port identity, revision, placement or NB drift")}
  if !after&&!rollback&&s.Count>c.Target{return fmt.Errorf("target below fresh occupancy")}
  if after&&rollback&&s.Count>c.Before.Limit{return fmt.Errorf("rollback below fresh occupancy")}
 }
 return nil
}
func(p Plan) Rows(reverse bool)([]Row,[]Row){
 before,after:=[]Row{},[]Row{};for _,c:=range p.Changes{before=append(before,c.Before.NB);after=append(after,c.After)}
 if reverse{return after,before};return before,after
}
func(p Plan) Changed()bool{for _,c:=range p.Changes{if c.Before.Limit!=c.Target{return true}};return false}

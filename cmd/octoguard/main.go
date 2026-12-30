package main

import (
 "context"
 "encoding/json"
 "flag"
 "fmt"
 "io"
 "os"
 "syscall"
 "time"

 "github.com/AboalfazlForooghi2004/OctoGuard/internal/allocator"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/reconcile"
)

type policy struct {
 Capacity uint32 `json:"capacity"`
 Reserve uint32 `json:"reserve"`
 Tenants []allocator.Tenant `json:"tenants"`
}

func run() error {
 dp:=flag.String("datapath","system@ovs-system","explicit kernel datapath")
 mode:=flag.String("mode","inspect","inspect, plan, or apply")
 config:=flag.String("config","","JSON policy")
 adaptive:=flag.Bool("adaptive",false,"redistribute each tenant's fixed budget according to occupancy")
 lab:=flag.Bool("allow-lab-write",false,"confirm exclusive control of a disposable standalone OVS datapath")
 journal:=flag.String("journal","","new recovery journal path (required for apply)")
 flag.Parse()
 ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
 defer cancel()
 backend:=ovs.Backend{Datapath:*dp}
 if *mode=="inspect" {
  s,e:=backend.Read(ctx,nil);if e!=nil{return e}
  return json.NewEncoder(os.Stdout).Encode(s)
 }
 if *mode!="plan"&&*mode!="apply"{return fmt.Errorf("unknown mode")}
 if *mode=="apply" {
  if !*lab||*journal==""{return fmt.Errorf("apply requires -allow-lab-write and a new -journal path")}
  lock,e:=os.OpenFile("/run/lock/octoguard.lock",os.O_CREATE|os.O_RDWR,0600);if e!=nil{return e}
  defer lock.Close()
  if e=syscall.Flock(int(lock.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);e!=nil{return fmt.Errorf("another OctoGuard apply is active: %w",e)}
  defer syscall.Flock(int(lock.Fd()),syscall.LOCK_UN)
 }
 f,e:=os.Open(*config);if e!=nil{return e};defer f.Close()
 var p policy
 dec:=json.NewDecoder(f);dec.DisallowUnknownFields()
 if e=dec.Decode(&p);e!=nil{return e}
 var extra any
 if e=dec.Decode(&extra);e!=io.EOF{return fmt.Errorf("policy must contain one JSON object")}
 if len(p.Tenants)==0{return fmt.Errorf("empty policy")}
 desired,e:=allocator.Plan(p.Capacity,p.Reserve,p.Tenants);if e!=nil{return e}
 explicit,e:=backend.Read(ctx,nil);if e!=nil{return e}
 if *mode=="apply" {
  // All explicit overrides must be owned; unmanaged traffic and the default
  // limit still require separately provisioned headroom.
  if len(explicit.Zones)!=len(desired){return fmt.Errorf("apply requires exactly the configured explicit zones")}
  for _,t:=range p.Tenants {
   var total uint64
   for _,id:=range t.Zones {z,ok:=explicit.Zones[id];if !ok{return fmt.Errorf("unprovisioned zone %d",id)};total+=uint64(z.Limit)}
   if total>uint64(t.Budget){return fmt.Errorf("existing tenant %s limits exceed budget; stage changes manually",t.ID)}
  }
 }
 if *adaptive {
  counts:=map[uint16]uint32{}
  for id,z:=range explicit.Zones{counts[id]=z.Count}
  desired,e=allocator.Adaptive(p.Capacity,p.Reserve,p.Tenants,counts);if e!=nil{return e}
 }
 changes,e:=reconcile.Build(explicit,desired,p.Capacity-p.Reserve);if e!=nil{return e}
 report:=struct { Datapath string `json:"datapath"`; Desired []allocator.Limit `json:"desired"`; Changes []reconcile.Change `json:"changes"` }{*dp,desired,changes}
 if e=json.NewEncoder(os.Stdout).Encode(report);e!=nil{return e}
 if *mode=="plan"{return nil}
 j,e:=os.OpenFile(*journal,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{return e}
 e=json.NewEncoder(j).Encode(report)
 if e==nil{e=j.Sync()}
 ce:=j.Close();if e!=nil{return e};if ce!=nil{return ce}
 return reconcile.Apply(ctx,backend,changes)
}
func main(){if e:=run();e!=nil{fmt.Fprintln(os.Stderr,e);os.Exit(1)}}

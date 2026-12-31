package main

import (
 "context"
 "encoding/json"
 "flag"
 "fmt"
 "io"
 "os"
 "os/signal"
 "syscall"
 "time"

 "github.com/AboalfazlForooghi2004/OctoGuard/internal/allocator"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/compat"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/nbguard"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/ovn"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/transaction"
)

type policy struct {
 Capacity uint32 `json:"capacity"`
 Reserve uint32 `json:"reserve"`
 Tenants []allocator.Tenant `json:"tenants"`
}

func run() error {
 dp:=flag.String("datapath","system@ovs-system","explicit kernel datapath")
 mode:=flag.String("mode","inspect","capabilities, auto-inspect, inspect, ovn-inspect, preflight, plan, shadow, apply, recover, ovn-plan, ovn-apply, or ovn-recover")
 config:=flag.String("config","","JSON policy")
 adaptive:=flag.Bool("adaptive",false,"redistribute each tenant's fixed budget according to occupancy")
 lab:=flag.Bool("allow-lab-write",false,"confirm exclusive control of a disposable standalone OVS datapath")
 ovnLab:=flag.Bool("allow-ovn-lab-write",false,"acknowledge disposable local OVN control-plane lab")
 journal:=flag.String("journal","/var/lib/octoguard-lab/transaction.json","fixed host-wide journal path")
 nativePort:=flag.String("ovn-native-port","","optional local logical port for read-only NB/local limit comparison in capabilities mode")
 samples:=flag.Int("samples",10,"number of read-only shadow samples")
 interval:=flag.Duration("interval",5*time.Second,"read-only shadow sample interval")
 flag.Parse()
 ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
 defer cancel()
 backend:=ovs.Backend{Datapath:*dp,GuardWrites:true}
 if *mode=="ovn-plan"||*mode=="ovn-apply"||*mode=="ovn-recover"{return ovnMode(ctx,*mode,*config,*adaptive,*ovnLab,backend)}
 probe:=func()compat.Report{return compat.Probe(ctx,*dp,ovs.RunCommand,backend.Read,ovs.ReadKernelCapacity,ovn.List)}
 if *mode=="capabilities" {
  report:=probe()
  if *nativePort!=""&&report.ReadBackend=="ovn-read-only"{
   report.OVNNativeLimit=compat.ProbeNativePort(ctx,*nativePort,ovs.RunCommand,backend,ovn.List)
  }
  return json.NewEncoder(os.Stdout).Encode(report)
 }
 if *mode=="auto-inspect" {
  report:=probe()
  switch report.ReadBackend {
  case "ovn-read-only":
   obs,e:=ovn.Inspect(ctx,backend,ovn.List);if e!=nil{return e}
   return json.NewEncoder(os.Stdout).Encode(struct{Backend string `json:"backend"`; Observations any `json:"observations"`}{report.ReadBackend,obs})
  case "standalone-ovs","ovs-read-only":
   obs,e:=backend.Read(ctx,nil);if e!=nil{return e}
   return json.NewEncoder(os.Stdout).Encode(struct{Backend string `json:"backend"`; Observations any `json:"observations"`}{report.ReadBackend,obs})
  default:return fmt.Errorf("automatic inspection blocked: run -mode capabilities for evidence")
  }
 }
 if *mode=="ovn-inspect" {
  obs,e:=ovn.Inspect(ctx,backend,ovn.List);if e!=nil{return e}
  return json.NewEncoder(os.Stdout).Encode(obs)
 }
 if *mode=="preflight" {
  if e:=probe().RequireWrite(false);e!=nil{return e}
  k,e:=ovs.ReadKernelCapacity();if e!=nil{return e}
  return json.NewEncoder(os.Stdout).Encode(k)
 }
 if *mode=="inspect" {
  s,e:=backend.Read(ctx,nil);if e!=nil{return e}
  return json.NewEncoder(os.Stdout).Encode(s)
 }
 if *mode!="plan"&&*mode!="shadow"&&*mode!="apply"&&*mode!="recover"{return fmt.Errorf("unknown mode")}
 if *mode=="apply"||*mode=="recover" {
  if os.Geteuid()!=0{return fmt.Errorf("write modes require root")}
  if !*lab||*journal!="/var/lib/octoguard-lab/transaction.json"{return fmt.Errorf("write modes require -allow-lab-write and the fixed host-wide journal path")}
  lock,e:=os.OpenFile("/run/octoguard.lock",os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW,0600);if e!=nil{return e}
  defer lock.Close()
  if e=syscall.Flock(int(lock.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);e!=nil{return fmt.Errorf("another OctoGuard apply is active: %w",e)}
  defer syscall.Flock(int(lock.Fd()),syscall.LOCK_UN)
  if e=probe().RequireWrite(*mode=="recover");e!=nil{return e}
  nbj,err:=nbguard.Load(ovnJournal);if err==nil&&nbj.State=="pending"{return fmt.Errorf("OVN pending journal blocks standalone operation")};if err!=nil&&!os.IsNotExist(err){return err}
 }
 if *mode=="apply" {
  if e:=transaction.ArchiveTerminal(*journal);e!=nil{return e}
 }
 if *mode=="recover" {
  identity,e:=transaction.Identity();if e!=nil{return e}
  return transaction.Recover(ctx,backend,*journal,identity,*dp)
 }
 f,e:=os.Open(*config);if e!=nil{return e};defer f.Close()
 var p policy
 dec:=json.NewDecoder(f);dec.DisallowUnknownFields()
 if e=dec.Decode(&p);e!=nil{return e}
 var extra any
 if e=dec.Decode(&extra);e!=io.EOF{return fmt.Errorf("policy must contain one JSON object")}
 if len(p.Tenants)==0{return fmt.Errorf("empty policy")}
 desired,e:=allocator.Plan(p.Capacity,p.Reserve,p.Tenants);if e!=nil{return e}
 if *mode=="shadow" {
  watch,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM);defer stop()
  return shadow(watch,backend,p,*dp,*adaptive,*samples,*interval,os.Stdout,ovs.ReadKernelCapacity)
 }
 explicit,e:=backend.Read(ctx,nil);if e!=nil{return e}
 if *mode=="apply" {
  k,e:=ovs.ReadKernelCapacity();if e!=nil{return e}
  if e=k.Check(p.Capacity,p.Reserve);e!=nil{return e}
  // All explicit overrides must be owned; unmanaged traffic and the default
  // limit still require separately provisioned headroom.
  if len(explicit.Zones)!=len(desired){return fmt.Errorf("apply requires exactly the configured explicit zones")}
  for _,t:=range p.Tenants {
   var total uint64
   for _,id:=range t.Zones {z,ok:=explicit.Zones[id];if !ok{return fmt.Errorf("unprovisioned zone %d",id)};total+=uint64(z.Limit)}
   if total>uint64(t.Budget){return fmt.Errorf("existing tenant %s limits exceed budget; stage changes manually",t.ID)}
  }
 }
 report,e:=makePlan(p,explicit,*dp,*adaptive);if e!=nil{return e}
 if e=json.NewEncoder(os.Stdout).Encode(report);e!=nil{return e}
 if *mode=="plan"{return nil}
 identity,e:=transaction.Identity();if e!=nil{return e}
 return transaction.Execute(ctx,backend,*journal,transaction.Journal{Identity:identity,Datapath:*dp,Baseline:explicit,Changes:report.Changes})
}
func main(){if e:=run();e!=nil{fmt.Fprintln(os.Stderr,e);os.Exit(1)}}

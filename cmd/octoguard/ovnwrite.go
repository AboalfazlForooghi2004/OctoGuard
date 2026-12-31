package main

import(
 "context"
 "encoding/json"
 "fmt"
 "io"
 "os"
 "syscall"

 "github.com/AboalfazlForooghi2004/OctoGuard/internal/nbguard"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/neutron"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/ovn"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/transaction"
)
const ovnJournal="/var/lib/octoguard-lab/ovn-transaction.json"
func ovnMode(ctx context.Context,mode,config string,adaptive,lab bool,backend ovs.Backend)error{
 owner,err:=ovs.InspectOwnership(ctx,ovs.RunCommand);if err!=nil||owner.Kind!="ovn"||!owner.Schema.CTZoneLimit{return fmt.Errorf("native OVN ownership and OVSDB limit schema not verified")}
 client,err:=neutron.New(os.Getenv("OS_NETWORK_ENDPOINT"),os.Getenv("OS_AUTH_TOKEN"),lab);if err!=nil{return err}
 e:=nbguard.Engine{DB:nbguard.DB{Run:ovs.RunCommand,NB:"unix:/var/run/ovn/ovnnb_db.sock",SB:"unix:/var/run/ovn/ovnsb_db.sock"},Neutron:client,OVS:backend,List:ovn.List}
 if mode!="ovn-plan"{
  if !lab||os.Geteuid()!=0{return fmt.Errorf("OVN writes require root and -allow-ovn-lab-write; disposable local chassis only")}
  lock,err:=os.OpenFile("/run/octoguard.lock",os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW,0600);if err!=nil{return err};defer lock.Close()
  if err=syscall.Flock(int(lock.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);err!=nil{return fmt.Errorf("another OctoGuard write active")};defer syscall.Flock(int(lock.Fd()),syscall.LOCK_UN)
  old,err:=transaction.Load("/var/lib/octoguard-lab/transaction.json")
  if err==nil&&old.State=="pending"{return fmt.Errorf("standalone pending journal blocks OVN operation")}
  if err!=nil&&!os.IsNotExist(err){return err}
  if mode=="ovn-recover"{return e.Recover(ctx,ovnJournal)}
  if err=nbguard.Archive(ovnJournal);err!=nil{return err}
 }
 f,err:=os.Open(config);if err!=nil{return err};defer f.Close()
 var p nbguard.Policy;dec:=json.NewDecoder(f);dec.DisallowUnknownFields()
 if err=dec.Decode(&p);err!=nil{return err};var extra any;if dec.Decode(&extra)!=io.EOF{return fmt.Errorf("policy must contain one object")}
 plan,err:=e.Plan(ctx,p,adaptive);if err!=nil{return err}
 if mode=="ovn-plan"{return json.NewEncoder(os.Stdout).Encode(plan)}
 k,err:=ovs.ReadKernelCapacity();if err!=nil{return err};if err=k.Check(p.Capacity,p.Reserve);err!=nil{return err}
 if err=e.Apply(ctx,ovnJournal,plan);err!=nil{return err}
 return json.NewEncoder(os.Stdout).Encode(plan)
}

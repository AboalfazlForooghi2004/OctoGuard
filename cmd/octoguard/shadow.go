package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/AboalfazlForooghi2004/OctoGuard/internal/allocator"
	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
	"github.com/AboalfazlForooghi2004/OctoGuard/internal/reconcile"
)

type planReport struct {
	Datapath string `json:"datapath"`
	Desired []allocator.Limit `json:"desired"`
	Changes []reconcile.Change `json:"changes"`
}

func makePlan(p policy,s ovs.Snapshot,dp string,adaptive bool)(planReport,error){
	report:=planReport{Datapath:dp}
	if len(p.Tenants)==0{return report,fmt.Errorf("empty policy")}
	var err error
	if adaptive {
		counts:=map[uint16]uint32{}
		for id,z:=range s.Zones{counts[id]=z.Count}
		report.Desired,err=allocator.Adaptive(p.Capacity,p.Reserve,p.Tenants,counts)
	}else{
		report.Desired,err=allocator.Plan(p.Capacity,p.Reserve,p.Tenants)
	}
	if err!=nil{return report,err}
	report.Changes,err=reconcile.Build(s,report.Desired,p.Capacity-p.Reserve)
	return report,err
}

type readBackend interface{Read(context.Context,[]uint16)(ovs.Snapshot,error)}
type shadowSample struct {
	ObservedAt time.Time `json:"observed_at"`
	Snapshot *ovs.Snapshot `json:"snapshot,omitempty"`
	Kernel *ovs.KernelCapacity `json:"kernel,omitempty"`
	Plan *planReport `json:"plan,omitempty"`
	Error string `json:"error,omitempty"`
}

// shadow is deliberately read-only: its backend interface has no Set method.
// A plan is not an enforcement authorization.
func shadow(ctx context.Context,b readBackend,p policy,dp string,adaptive bool,
	samples int,interval time.Duration,out io.Writer,capacity func()(ovs.KernelCapacity,error))error{
	if samples<1||samples>10000||interval<time.Second||interval>time.Hour{
		return fmt.Errorf("samples must be 1..10000 and interval 1s..1h")
	}
	enc:=json.NewEncoder(out)
	failed:=0
	for i:=0;i<samples;i++{
		if i>0{
			timer:=time.NewTimer(interval)
			select{
			case <-ctx.Done():timer.Stop();return ctx.Err()
			case <-timer.C:
			}
		}
		sample:=shadowSample{ObservedAt:time.Now().UTC()}
		call,cancel:=context.WithTimeout(ctx,30*time.Second)
		s,err:=b.Read(call,nil);cancel()
		if err==nil{
			sample.Snapshot=&s
			k,e:=capacity()
			if e!=nil{err=e}else{
				sample.Kernel=&k
				r,e:=makePlan(p,s,dp,adaptive)
				if e!=nil{err=e}else{sample.Plan=&r}
			}
		}
		if err!=nil{sample.Error=err.Error();failed++}
		if err=enc.Encode(sample);err!=nil{return err}
	}
	if failed>0{return fmt.Errorf("%d/%d shadow samples failed",failed,samples)}
	return nil
}

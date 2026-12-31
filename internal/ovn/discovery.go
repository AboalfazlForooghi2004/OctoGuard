// Package ovn discovers local controller zone allocations without writing.
// Owner keys are opaque OVN identifiers, not authoritative tenant identities.
package ovn

import (
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
)

type Allocation struct {
	Owner string `json:"owner"`
	Zone uint16 `json:"zone"`
}
type Observation struct {
	Allocation
	Limit uint32 `json:"limit"`
	Count uint32 `json:"count"`
	Explicit bool `json:"explicit"`
}

// ParseAllocations implements ovn-controller's ct-zone-list output, as
// emitted by ct_zone_list in controller/ovn-controller.c (OVN 24.03).
func ParseAllocations(raw string)([]Allocation,error){
	out:=[]Allocation{}
	owners:=map[string]bool{};zones:=map[uint16]bool{}
	for _,line:=range strings.Split(raw,"\n"){
		fields:=strings.Fields(line)
		if len(fields)==0{continue}
		if len(fields)!=2{return nil,fmt.Errorf("invalid OVN zone row")}
		n,err:=strconv.ParseUint(fields[1],10,16)
		z:=uint16(n)
		if err!=nil||z==0||owners[fields[0]]||zones[z]{return nil,fmt.Errorf("invalid or duplicate OVN allocation")}
		owners[fields[0]]=true;zones[z]=true
		out=append(out,Allocation{Owner:fields[0],Zone:z})
	}
	sort.Slice(out,func(i,j int)bool{return out[i].Owner<out[j].Owner})
	return out,nil
}

func List(ctx context.Context)([]Allocation,error){
	out,err:=exec.CommandContext(ctx,"ovn-appctl","-t","ovn-controller","ct-zone-list").Output()
	if err!=nil{return nil,fmt.Errorf("read OVN controller allocations: %w",err)}
	return ParseAllocations(string(out))
}

type Reader interface{Read(context.Context,[]uint16)(ovs.Snapshot,error)}
type ListFunc func(context.Context)([]Allocation,error)

// Inspect cross-checks the allocation map before and after batched accounting.
// It never infers tenant identity or writes. Observations are non-atomic.
func Inspect(ctx context.Context,b Reader,list ListFunc)([]Observation,error){
	a,err:=list(ctx);if err!=nil{return nil,err}
	explicit,err:=b.Read(ctx,nil);if err!=nil{return nil,err}
	out:=make([]Observation,0,len(a))
	for i:=0;i<len(a);i+=128{
		end:=i+128;if end>len(a){end=len(a)}
		ids:=make([]uint16,end-i)
		for x,z:=range a[i:end]{ids[x]=z.Zone}
		target,err:=b.Read(ctx,ids);if err!=nil{return nil,err}
		if target.Default!=explicit.Default{return nil,fmt.Errorf("OVS default changed during discovery")}
		for _,alloc:=range a[i:end]{
			z,ok:=target.Zones[alloc.Zone];if !ok{return nil,fmt.Errorf("missing zone %d",alloc.Zone)}
			e,owned:=explicit.Zones[alloc.Zone]
			if (owned&&e.Limit!=z.Limit)||(!owned&&target.Default!=z.Limit){return nil,fmt.Errorf("limit changed during discovery")}
			out=append(out,Observation{Allocation:alloc,Limit:z.Limit,Count:z.Count,Explicit:owned})
		}
	}
	after,err:=list(ctx);if err!=nil{return nil,err}
	if len(a)!=len(after){return nil,fmt.Errorf("OVN allocation map changed")}
	for i,v:=range a{if v!=after[i]{return nil,fmt.Errorf("OVN allocation map changed")}}
	// Detect explicit membership/limit changes that may have happened during
	// targeted reads, without comparing dynamic counters.
	final,err:=b.Read(ctx,nil);if err!=nil{return nil,err}
	if final.Default!=explicit.Default||len(final.Zones)!=len(explicit.Zones){return nil,fmt.Errorf("OVS limits changed during discovery")}
	for id,z:=range explicit.Zones{v,ok:=final.Zones[id];if !ok||v.Limit!=z.Limit{return nil,fmt.Errorf("OVS limits changed during discovery")}}
	return out,nil
}

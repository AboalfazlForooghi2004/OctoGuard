package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/AboalfazlForooghi2004/OctoGuard/internal/allocator"
	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
)
type shadowReader struct{}
func(shadowReader) Read(context.Context,[]uint16)(ovs.Snapshot,error){
	return ovs.Snapshot{Zones:map[uint16]ovs.Zone{1:{ID:1,Limit:20,Count:5}}},nil
}
func TestShadow(t *testing.T){
	p:=policy{Capacity:100,Reserve:20,Tenants:[]allocator.Tenant{{ID:"t",Zones:[]uint16{1},Budget:40}}}
	var out bytes.Buffer
	k:=func()(ovs.KernelCapacity,error){return ovs.KernelCapacity{Count:5,Max:100},nil}
	if err:=shadow(context.Background(),shadowReader{},p,"system@ovs-system",true,1,time.Second,&out,k);err!=nil{t.Fatal(err)}
	var sample shadowSample
	if err:=json.Unmarshal(out.Bytes(),&sample);err!=nil||sample.Plan==nil||sample.Kernel==nil||sample.Plan.Desired[0].Entries!=40{t.Fatal(sample,err)}
	if err:=shadow(context.Background(),shadowReader{},p,"system@ovs-system",true,0,time.Second,&out,k);err==nil{t.Fatal("invalid sample count")}
}

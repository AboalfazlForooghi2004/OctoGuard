package compat

import (
	"context"
	"testing"

	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovn"
	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
)

type nativeReader struct{limit uint32}
func (r nativeReader)Read(context.Context,[]uint16)(ovs.Snapshot,error){
	return ovs.Snapshot{Zones:map[uint16]ovs.Zone{1:{ID:1,Limit:r.limit}}},nil
}
func TestNativePort(t *testing.T){
	for _,tc:=range []struct{limit uint32;changed bool;state string}{
		{123,false,"observed-converged"},{122,false,"unknown"},{123,true,"unknown"},
	}{
		calls:=0
		run:=func(_ context.Context,cmd string,args ...string)([]byte,error){
			if cmd!="ovn-nbctl"||args[len(args)-1]!="name=port1"||args[3]!="find"{t.Fatal("unexpected command",cmd,args)}
			calls++
			v:="123";if calls>1&&tc.changed{v="124"}
			return []byte(`{"headings":["name","options"],"data":[["port1",["map",[["ct-zone-limit","`+v+`"]]]]]}`),nil
		}
		list:=func(context.Context)([]ovn.Allocation,error){return []ovn.Allocation{{Owner:"port1",Zone:1}},nil}
		e:=ProbeNativePort(context.Background(),"port1",run,nativeReader{tc.limit},list)
		if e.State!=tc.state{t.Fatal(e)}
	}
}
func TestNativeOptionRejectsAmbiguity(t *testing.T){
	for _,s:=range []string{
		`{"headings":["name","options"],"data":[["port1",["map",[]]]]}`,
		`{"headings":["name","options"],"data":[["port1",["map",[["ct-zone-limit","0"]]]]]}`,
		`{"headings":["name","options"],"data":[["other",["map",[["ct-zone-limit","123"]]]]]}`,
	}{
		if _,err:=nativeOption([]byte(s),"port1");err==nil{t.Fatal("accepted",s)}
	}
}

package compat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovn"
	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
)

func TestProbeSelection(t *testing.T){
	for _,tc:=range []struct{name,marker,commands,backend string; schemaOK,readOK,ovnOK,kernelOK,write bool}{
		{"legacy schema","","both","standalone-ovs",true,true,false,true,true},
		{"ovn","ovn-remote","both","ovn-read-only",true,true,true,true,false},
		{"ovn unavailable","ovn-remote","both","blocked",true,true,false,true,false},
        {"active controller","","both","ovn-read-only",true,true,true,true,false},
		{"neutron","neutron:owner","both","ovs-read-only",true,true,false,true,false},
		{"bad schema","","both","blocked",false,true,false,true,false},
		{"missing set","","read","standalone-ovs",true,true,false,true,false},
		{"unknown read","","both","blocked",true,false,false,true,false},
		{"unknown kernel","","both","standalone-ovs",true,true,false,false,false},
	}{
		t.Run(tc.name,func(t *testing.T){
			run:=func(_ context.Context,cmd string,args ...string)([]byte,error){
				switch cmd{
				case "uname":return []byte("6.8.0"),nil
				case "ovsdb-client":
					if !tc.schemaOK{return nil,errors.New("permission denied")}
					return []byte(`{"name":"Open_vSwitch","version":"8.3.0","tables":{"Open_vSwitch":{"columns":{"external_ids":{}}},"Datapath":{"columns":{"ct_zones":{}}},"CT_Zone":{"columns":{}}}}`),nil
				case "ovs-vsctl":
					if args[len(args)-1]=="Open_vSwitch"{
						pairs:="[]";if tc.marker!=""{pairs=`[["`+tc.marker+`","value"]]`}
						return []byte(`{"headings":["external_ids"],"data":[[["map",`+pairs+`]]]}`),nil
					}
					if !strings.Contains(strings.Join(args," "),"--columns=ct_zones list Datapath"){t.Fatal("queried absent column",args)}
					return []byte(`{"headings":["ct_zones"],"data":[[["map",[]]]]}`),nil
				case "ovs-appctl":
					if args[0]=="version"{return []byte("Open vSwitch 99.99"),nil}
					if args[0]!="list-commands"{t.Fatal("unexpected mutation",args)}
					cmds:="The available commands are:\n  list-commands\n  dpctl/ct-get-limits [dp]\n"
					if tc.commands=="both"{cmds+="  dpctl/ct-set-limits [dp]\n"}
					return []byte(cmds),nil
				case "ovn-appctl":
                    if tc.marker=="ovn-remote"||tc.name=="active controller"{return []byte("OVN 24.03"),nil};return nil,errors.New("controller unavailable")
				default:t.Fatal("unexpected command",cmd);return nil,nil
				}
			}
			read:=func(context.Context,[]uint16)(ovs.Snapshot,error){if !tc.readOK{return ovs.Snapshot{},errors.New("kernel denied")};return ovs.Snapshot{},nil}
			capacity:=func()(ovs.KernelCapacity,error){if !tc.kernelOK{return ovs.KernelCapacity{},errors.New("missing counters")};return ovs.KernelCapacity{Max:100},nil}
			list:=func(context.Context)([]ovn.Allocation,error){if !tc.ovnOK{return nil,errors.New("controller unavailable")};return []ovn.Allocation{},nil}
			r:=Probe(context.Background(),"system@ovs-system",run,read,capacity,list)
			if r.ReadBackend!=tc.backend||(r.RequireWrite(false)==nil)!=tc.write{t.Fatalf("%+v",r)}
		})
	}
}

func TestCommandListing(t *testing.T){
	m,err:=parseCommands("The available commands are:\n list-commands\n test dpctl/ct-set-limits\n")
	if err!=nil||m["dpctl/ct-set-limits"]{t.Fatal(m,err)}
	for _,s:=range []string{"dpctl/ct-set-limits","The available commands are:\n other","The available commands are:\n list-commands\n list-commands"}{
		if _,err:=parseCommands(s);err==nil{t.Fatal("accepted malformed listing",s)}
	}
}

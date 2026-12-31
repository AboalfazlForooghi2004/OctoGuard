// Package compat selects read backends from observed capabilities, not
// version thresholds. It does not probe write support by changing the host.
package compat

import (
	"context"
	"fmt"
	"strings"

	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovn"
	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
)

type Evidence struct {
	State string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

type Report struct {
	Datapath string `json:"datapath"`
	Versions map[string]string `json:"versions"`
	Ownership ovs.Ownership `json:"ownership"`
	Commands Evidence `json:"commands"`
	Accounting Evidence `json:"accounting"`
	SetCommand Evidence `json:"set_command"`
	Kernel Evidence `json:"kernel_capacity"`
	OVNDiscovery Evidence `json:"ovn_discovery"`
	OVNNativeLimit Evidence `json:"ovn_native_limit"`
	ReadBackend string `json:"read_backend"`
	LabWrite Evidence `json:"lab_write"`
}

type ReadFunc func(context.Context,[]uint16)(ovs.Snapshot,error)
type CapacityFunc func()(ovs.KernelCapacity,error)

// parseCommands uses the first token of the unixctl list-commands output.
// It never treats substring matches in descriptions as command support.
func parseCommands(raw string)(map[string]bool,error){
	lines:=strings.Split(strings.TrimSpace(raw),"\n")
	if len(lines)<2||strings.TrimSpace(lines[0])!="The available commands are:"{
		return nil,fmt.Errorf("unexpected unixctl command listing")
	}
	out:=map[string]bool{}
	for _,line:=range lines[1:]{
		f:=strings.Fields(line);if len(f)==0{continue}
		if out[f[0]]{return nil,fmt.Errorf("duplicate unixctl command")}
		out[f[0]]=true
	}
	if !out["list-commands"]{return nil,fmt.Errorf("incomplete unixctl command listing")}
	return out,nil
}

func yes() Evidence {return Evidence{State:"available"}}
func no(reason string)Evidence{return Evidence{State:"unavailable",Reason:reason}}
func uncertain(reason string)Evidence{return Evidence{State:"unknown",Reason:reason}}
func na()Evidence{return Evidence{State:"not-applicable"}}

// Probe invokes read-only commands only. In particular, a registered set
// command is not proof of successful or safe writes on the datapath.
func Probe(ctx context.Context,dp string,run ovs.CommandRunner,read ReadFunc,
	capacity CapacityFunc,list ovn.ListFunc) Report {
	r:=Report{Datapath:dp,Versions:map[string]string{},ReadBackend:"blocked",
		Ownership:ovs.Ownership{Kind:"unknown"},Commands:uncertain("not observed"),
		Accounting:uncertain("not observed"),SetCommand:uncertain("not observed"),
		Kernel:uncertain("not observed"),OVNDiscovery:na(),OVNNativeLimit:na(),
		LabWrite:no("insufficient compatibility evidence")}
	version:=func(key,cmd string,args ...string){
		if raw,err:=run(ctx,cmd,args...);err==nil&&strings.TrimSpace(string(raw))!=""{
			r.Versions[key]=strings.TrimSpace(string(raw))
		}
	}
	version("kernel","uname","-r")
	version("ovs_daemon","ovs-appctl","version")
	owner,err:=ovs.InspectOwnership(ctx,run)
	if err==nil{r.Ownership=owner;r.Versions["ovsdb_schema"]=owner.Schema.Version}else{r.Ownership.Reason=err.Error()}
	raw,err:=run(ctx,"ovs-appctl","list-commands")
	if err==nil {
		cmds,e:=parseCommands(string(raw))
		if e==nil {
			r.Commands=yes()
			if cmds["dpctl/ct-set-limits"]{r.SetCommand=yes()}else{r.SetCommand=no("dpctl/ct-set-limits not registered")}
			if cmds["dpctl/ct-get-limits"]{
				if _,e=read(ctx,nil);e==nil{r.Accounting=yes()}else{r.Accounting=uncertain(e.Error())}
			}else{r.Accounting=no("dpctl/ct-get-limits not registered")}
		}else{r.Commands=uncertain(e.Error())}
	}else{r.Commands=uncertain(err.Error())}
	if k,e:=capacity();e==nil&&k.Max>0{r.Kernel=yes()}else{r.Kernel=uncertain("kernel conntrack counters unavailable")}
	if r.Ownership.Kind=="ovn" {
		version("ovn_controller","ovn-appctl","-t","ovn-controller","version")
		r.OVNNativeLimit=uncertain("native NB limit semantics require version-qualified control-plane convergence tests; map keys alone are not proof")
		if _,e:=list(ctx);e==nil{r.OVNDiscovery=yes()}else{r.OVNDiscovery=uncertain(e.Error())}
	}
	if r.Accounting.State=="available" {
		switch r.Ownership.Kind {
		case "standalone-candidate":
			r.ReadBackend="standalone-ovs"
		case "ovn":
			if r.OVNDiscovery.State=="available"{r.ReadBackend="ovn-read-only"}
		case "orchestrated","ovsdb-managed":
			r.ReadBackend="ovs-read-only"
		}
	}
	if r.Ownership.Kind!="standalone-candidate"{
		r.LabWrite=no("standalone writes refused: "+r.Ownership.Reason)
	}else if r.ReadBackend=="standalone-ovs"&&r.SetCommand.State=="available"&&r.Kernel.State=="available"{
		r.LabWrite=Evidence{State:"eligible",Reason:"read-only prerequisites met; lab acknowledgement, lock, policy, journal and per-write guards still required"}
	}
	return r
}

// RequireWrite is a compatibility gate, not an authorization. Recovery
// requires the same ownership/accounting evidence but not a capacity read.
func (r Report) RequireWrite(recover bool)error{
	if r.Ownership.Kind!="standalone-candidate"{
		return fmt.Errorf("standalone writes refused: %s",r.Ownership.Reason)
	}
	if r.ReadBackend!="standalone-ovs"||r.SetCommand.State!="available"||(!recover&&r.Kernel.State!="available"){
		return fmt.Errorf("standalone write compatibility prerequisites not verified")
	}
	return nil
}

package ovs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type table struct {
	Headings []string            `json:"headings"`
	Data [][]json.RawMessage     `json:"data"`
}

func readTable(raw []byte, columns []string)(table,error){
	var t table
	if err:=json.Unmarshal(raw,&t);err!=nil{return t,err}
	if len(t.Headings)!=len(columns) || t.Data==nil{return t,fmt.Errorf("unexpected OVSDB response")}
	for i,c:=range columns{if t.Headings[i]!=c{return t,fmt.Errorf("unexpected heading %q",t.Headings[i])}}
	for _,r:=range t.Data{if len(r)!=len(columns){return t,fmt.Errorf("malformed OVSDB row")}}
	return t,nil
}

func mapPairs(raw json.RawMessage)([][]json.RawMessage,error){
	var a []json.RawMessage
	if err:=json.Unmarshal(raw,&a);err!=nil||len(a)!=2||string(a[0])!="\"map\""{return nil,fmt.Errorf("invalid OVSDB map")}
	var pairs [][]json.RawMessage
	if err:=json.Unmarshal(a[1],&pairs);err!=nil||pairs==nil{return nil,fmt.Errorf("invalid OVSDB map values")}
	for _,p:=range pairs{if len(p)!=2{return nil,fmt.Errorf("invalid OVSDB map entry")}}
	return pairs,nil
}

func checkExternalIDs(raw []byte)error{
	t,err:=readTable(raw,[]string{"external_ids"});if err!=nil{return err}
	if len(t.Data)!=1{return fmt.Errorf("expected one Open_vSwitch row")}
	pairs,err:=mapPairs(t.Data[0][0]);if err!=nil{return err}
	for _,p:=range pairs{
		var key,value string
		if json.Unmarshal(p[0],&key)!=nil||json.Unmarshal(p[1],&value)!=nil{return fmt.Errorf("invalid external_ids entry")}
		if strings.HasPrefix(key,"ovn-")||strings.HasPrefix(key,"neutron") {return fmt.Errorf("external orchestrator marker %q: standalone writes refused",key)}
	}
	return nil
}

func checkDatapaths(raw []byte)error{
	t,err:=readTable(raw,[]string{"ct_zones","ct_zone_default_limit"});if err!=nil{return err}
	for _,r:=range t.Data{
		pairs,err:=mapPairs(r[0]);if err!=nil{return err}
		if len(pairs)>0{return fmt.Errorf("OVSDB-managed CT zones detected")}
		// Optional OVSDB scalar is an empty set when absent, or an integer
		// when present. Reject every value other than the canonical empty set.
		var a []json.RawMessage
		if json.Unmarshal(r[1],&a)!=nil||len(a)!=2||string(a[0])!="\"set\""{return fmt.Errorf("OVSDB-managed default or malformed response")}
		var values []json.RawMessage
		if json.Unmarshal(a[1],&values)!=nil||values==nil||len(values)!=0{return fmt.Errorf("OVSDB-managed default limit detected")}
	}
	return nil
}

// GuardStandalone detects known OVSDB/OVN ownership markers. Absence of a
// marker does not prove exclusive control: the operator must still arrange it.
func GuardStandalone(ctx context.Context)error{
	query:=func(columns,table string)([]byte,error){
		out,err:=exec.CommandContext(ctx,"ovs-vsctl","--timeout=5","--format=json","--columns="+columns,"list",table).Output()
		if err!=nil{return nil,fmt.Errorf("OVSDB ownership query: %w",err)}
		return out,nil
	}
	raw,err:=query("external_ids","Open_vSwitch");if err!=nil{return err}
	if err=checkExternalIDs(raw);err!=nil{return err}
	raw,err=query("ct_zones,ct_zone_default_limit","Datapath");if err!=nil{return err}
	return checkDatapaths(raw)
}

type KernelCapacity struct {
	Count uint64 `json:"count"`
	Max uint64 `json:"max"`
}
func ReadKernelCapacity()(KernelCapacity,error){
	read:=func(name string)(uint64,error){
		b,err:=os.ReadFile("/proc/sys/net/netfilter/nf_conntrack_"+name);if err!=nil{return 0,err}
		return strconv.ParseUint(strings.TrimSpace(string(b)),10,64)
	}
	count,err:=read("count");if err!=nil{return KernelCapacity{},err}
	max,err:=read("max");if err!=nil{return KernelCapacity{},err}
	if max==0{return KernelCapacity{},fmt.Errorf("invalid kernel conntrack maximum")}
	return KernelCapacity{Count:count,Max:max},nil
}

// Check rejects impossible configured capacity or inadequate observed kernel
// headroom. Counts are not atomic reservations and do not prove isolation.
func (k KernelCapacity) Check(capacity,reserve uint32)error{
	if reserve>=capacity||uint64(capacity)>k.Max||k.Max==0{return fmt.Errorf("policy capacity exceeds kernel bounds")}
	if k.Count>=k.Max-uint64(reserve){return fmt.Errorf("kernel conntrack headroom exhausted")}
	return nil
}

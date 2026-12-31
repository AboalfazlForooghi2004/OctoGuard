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

// Ownership is evidence about the local OVSDB, not proof of exclusivity.
type Ownership struct {
	Kind string `json:"kind"`
	Reason string `json:"reason,omitempty"`
	Schema SchemaFeatures `json:"schema"`
}

type SchemaFeatures struct {
	Version string `json:"version"`
	CTZones bool `json:"ct_zones"`
	CTZoneLimit bool `json:"ct_zone_limit"`
	CTDefaultLimit bool `json:"ct_default_limit"`
}

func ParseSchema(raw []byte) (SchemaFeatures,error) {
	var doc struct {
		Name string `json:"name"`
		Version string `json:"version"`
		Tables map[string]struct {
			Columns map[string]json.RawMessage `json:"columns"`
		} `json:"tables"`
	}
	if err:=json.Unmarshal(raw,&doc);err!=nil{return SchemaFeatures{},err}
	if doc.Name!="Open_vSwitch"||doc.Version==""{return SchemaFeatures{},fmt.Errorf("unexpected OVSDB schema")}
	dp,ok:=doc.Tables["Datapath"];if !ok||dp.Columns==nil{return SchemaFeatures{},fmt.Errorf("missing Datapath schema")}
	ct,ok:=doc.Tables["CT_Zone"];if !ok||ct.Columns==nil{return SchemaFeatures{},fmt.Errorf("missing CT_Zone schema")}
	root,ok:=doc.Tables["Open_vSwitch"];if !ok||root.Columns==nil||len(root.Columns["external_ids"])==0{return SchemaFeatures{},fmt.Errorf("missing external_ids schema")}
	_,zones:=dp.Columns["ct_zones"]
	_,limit:=ct.Columns["limit"]
	_,def:=dp.Columns["ct_zone_default_limit"]
	if !zones{return SchemaFeatures{},fmt.Errorf("missing CT zone ownership schema")}
	return SchemaFeatures{Version:doc.Version,CTZones:zones,CTZoneLimit:limit,CTDefaultLimit:def},nil
}

func externalOwner(raw []byte)(Ownership,error){
	t,err:=readTable(raw,[]string{"external_ids"});if err!=nil{return Ownership{},err}
	if len(t.Data)!=1{return Ownership{},fmt.Errorf("expected one Open_vSwitch row")}
	pairs,err:=mapPairs(t.Data[0][0]);if err!=nil{return Ownership{},err}
	var found Ownership
	for _,p:=range pairs{
		var key,value string
		if json.Unmarshal(p[0],&key)!=nil||json.Unmarshal(p[1],&value)!=nil{return Ownership{},fmt.Errorf("invalid external_ids entry")}
		if strings.HasPrefix(key,"ovn-") {found=Ownership{Kind:"ovn",Reason:fmt.Sprintf("external orchestrator marker %q",key)}}
		if strings.HasPrefix(key,"neutron") && found.Kind!="ovn" {found=Ownership{Kind:"orchestrated",Reason:fmt.Sprintf("external orchestrator marker %q",key)}}
	}
	if found.Kind==""{found.Kind="standalone-candidate"}
	return found,nil
}
func checkExternalIDs(raw []byte)error{
	o,err:=externalOwner(raw);if err!=nil{return err}
	if o.Kind!="standalone-candidate"{return fmt.Errorf("%s: standalone writes refused",o.Reason)}
	return nil
}

func datapathOwner(raw []byte, hasDefault bool)(string,error){
	columns:=[]string{"ct_zones"}
	if hasDefault {columns=append(columns,"ct_zone_default_limit")}
	t,err:=readTable(raw,columns);if err!=nil{return "",err}
	for _,r:=range t.Data{
		pairs,err:=mapPairs(r[0]);if err!=nil{return "",err}
		if len(pairs)>0{return "OVSDB-managed CT zones detected",nil}
		if !hasDefault{continue}
		var a []json.RawMessage
		if json.Unmarshal(r[1],&a)!=nil||len(a)!=2||string(a[0])!="\"set\""{return "OVSDB-managed default or malformed response",nil}
		var values []json.RawMessage
		if json.Unmarshal(a[1],&values)!=nil||values==nil||len(values)!=0{return "OVSDB-managed default limit detected",nil}
	}
	return "",nil
}
func checkDatapaths(raw []byte)error{
	reason,err:=datapathOwner(raw,true);if err!=nil{return err}
	if reason!=""{return fmt.Errorf("%s",reason)}
	return nil
}

type CommandRunner func(context.Context,string,...string)([]byte,error)
func RunCommand(ctx context.Context,name string,args ...string)([]byte,error){
	return exec.CommandContext(ctx,name,args...).Output()
}

// InspectOwnership queries the actual local schema first. An absent optional
// column is accepted only if the schema itself was successfully read, never
// by interpreting command failure as missing support.
func InspectOwnership(ctx context.Context,run CommandRunner)(Ownership,error){
	schema,err:=func()(SchemaFeatures,error){
		raw,err:=run(ctx,"ovsdb-client","get-schema","Open_vSwitch")
		if err!=nil{return SchemaFeatures{},fmt.Errorf("read local OVSDB schema: %w",err)}
		return ParseSchema(raw)
	}()
	if err!=nil{return Ownership{},err}
	query:=func(columns,table string)([]byte,error){
		out,err:=run(ctx,"ovs-vsctl","--timeout=5","--format=json","--columns="+columns,"list",table)
		if err!=nil{return nil,fmt.Errorf("OVSDB ownership query: %w",err)}
		return out,nil
	}
	raw,err:=query("external_ids","Open_vSwitch");if err!=nil{return Ownership{},err}
	o,err:=externalOwner(raw);if err!=nil{return Ownership{},err}
	o.Schema=schema
	// Known external ownership is already a conclusive denial.
	if o.Kind!="standalone-candidate"{return o,nil}
	// A responsive local OVN controller is positive ownership evidence even
	// if external_ids were removed. Failure is not proof of absence; the
	// explicit lab exclusivity acknowledgement is still required.
	if raw,e:=run(ctx,"ovn-appctl","-t","ovn-controller","version");e==nil&&strings.TrimSpace(string(raw))!=""{
		o.Kind="ovn";o.Reason="active local OVN controller detected";return o,nil
	}
	columns:="ct_zones";if schema.CTDefaultLimit{columns+=",ct_zone_default_limit"}
	raw,err=query(columns,"Datapath");if err!=nil{return Ownership{},err}
	reason,err:=datapathOwner(raw,schema.CTDefaultLimit);if err!=nil{return Ownership{},err}
	if reason!=""{o.Kind="ovsdb-managed";o.Reason=reason}
	return o,nil
}

// GuardStandalone detects known ownership. Absence of markers is not proof
// of exclusive control; the operator must still arrange it.
func GuardStandalone(ctx context.Context)error{
	o,err:=InspectOwnership(ctx,RunCommand);if err!=nil{return err}
	if o.Kind!="standalone-candidate"{return fmt.Errorf("%s: standalone writes refused",o.Reason)}
	return nil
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

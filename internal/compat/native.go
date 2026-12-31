package compat

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovn"
	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
)

// nativeOption reads an explicitly named LSP from the default NB database.
// A map key alone is not evidence that the controller implements its meaning.
func nativeOption(raw []byte, name string)(uint32,error){
	var doc struct {
		Headings []string `json:"headings"`
		Data [][]json.RawMessage `json:"data"`
	}
	if err:=json.Unmarshal(raw,&doc);err!=nil{return 0,err}
	if len(doc.Headings)!=2||doc.Headings[0]!="name"||doc.Headings[1]!="options"||len(doc.Data)!=1||len(doc.Data[0])!=2{return 0,fmt.Errorf("expected exactly one logical switch port")}
	var found string
	if err:=json.Unmarshal(doc.Data[0][0],&found);err!=nil||found!=name{return 0,fmt.Errorf("logical port identity mismatch")}
	var a []json.RawMessage
	if err:=json.Unmarshal(doc.Data[0][1],&a);err!=nil||len(a)!=2||string(a[0])!="\"map\""{return 0,fmt.Errorf("invalid port options")}
	var pairs [][]string
	if err:=json.Unmarshal(a[1],&pairs);err!=nil||pairs==nil{return 0,fmt.Errorf("invalid port options map")}
	var limit uint32
	seen:=map[string]bool{}
	for _,p:=range pairs{
		if len(p)!=2||seen[p[0]]{return 0,fmt.Errorf("invalid or duplicate port option")}
		seen[p[0]]=true
		if p[0]!="ct-zone-limit"{continue}
		n,err:=strconv.ParseUint(p[1],10,32);if err!=nil||n==0{return 0,fmt.Errorf("positive explicit native limit required")}
		limit=uint32(n)
	}
	if limit==0{return 0,fmt.Errorf("no positive explicit native limit configured")}
	return limit,nil
}

func validPort(name string)bool{
	if len(name)==0||len(name)>256{return false}
	for _,c:=range name{if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.:-",c){return false}}
	return true
}

// ProbeNativePort cross-checks one operator-selected NB port option with
// the matching local OVN allocation and explicit OVS limit. It is read-only.
// A match is positive observation, not proof of causality, authorization,
// support for every logical object, or global consistency.
func ProbeNativePort(ctx context.Context,name string,run ovs.CommandRunner,
	b ovn.Reader,list ovn.ListFunc)Evidence{
	if !validPort(name){return uncertain("invalid logical port name for native probe")}
	query:=func()(uint32,error){
		raw,err:=run(ctx,"ovn-nbctl","--timeout=5","--format=json","--columns=name,options","find","Logical_Switch_Port","name="+name)
		if err!=nil{return 0,fmt.Errorf("read-only NB query failed: %w",err)}
		return nativeOption(raw,name)
	}
	limit,err:=query();if err!=nil{return uncertain(err.Error())}
	obs,err:=ovn.Inspect(ctx,b,list);if err!=nil{return uncertain(err.Error())}
	for _,o:=range obs{
		if o.Owner!=name{continue}
		if !o.Explicit||o.Limit!=limit{return uncertain("local explicit limit does not match NB port option")}
		after,err:=query();if err!=nil||after!=limit{return uncertain("NB port option changed during observation")}
		return Evidence{State:"observed-converged",Reason:"positive NB port option matches local explicit OVS zone limit; read-only observation, not write authorization"}
	}
	return uncertain("logical port not found in local OVN allocations")
}

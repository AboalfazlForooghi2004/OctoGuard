// Package ovs provides read-only connection tracking accounting.
package ovs

import (
 "context"
 "fmt"
 "os/exec"
 "strconv"
 "strings"
)

type Zone struct { ID uint16; Limit, Count uint32 }
type Snapshot struct { Default uint32; Zones map[uint16]Zone }

// ParseLimits rejects incomplete or ambiguous output rather than guessing.
func ParseLimits(raw string) (Snapshot,error) {
 s:=Snapshot{Zones:map[uint16]Zone{}}
 seenDefault:=false
 for _,line:=range strings.Split(raw,"\n"){
  line=strings.TrimSpace(line)
  if line==""{continue}
  if strings.HasPrefix(line,"default limit="){
   n,e:=strconv.ParseUint(strings.TrimPrefix(line,"default limit="),10,32)
   if e!=nil || seenDefault{return Snapshot{},fmt.Errorf("invalid default limit")}
   s.Default=uint32(n);seenDefault=true;continue
  }
  fields:=strings.Split(line,",")
  if len(fields)!=3{return Snapshot{},fmt.Errorf("unexpected OVS line: %q",line)}
  values:=map[string]uint64{}
  for _,field:=range fields{
   k,v,ok:=strings.Cut(strings.TrimSpace(field),"=")
   if !ok{return Snapshot{},fmt.Errorf("invalid field")}
   if k!="zone" && k!="limit" && k!="count"{return Snapshot{},fmt.Errorf("unknown field %q",k)}
   if _,exists:=values[k];exists{return Snapshot{},fmt.Errorf("duplicate field %q",k)}
   n,e:=strconv.ParseUint(v,10,32);if e!=nil{return Snapshot{},e};values[k]=n
  }
  if values["zone"]>65535{return Snapshot{},fmt.Errorf("zone out of range")}
  z:=uint16(values["zone"])
  if _,ok:=s.Zones[z];ok{return Snapshot{},fmt.Errorf("duplicate zone %d",z)}
  s.Zones[z]=Zone{z,uint32(values["limit"]),uint32(values["count"])}
 }
 if !seenDefault{return Snapshot{},fmt.Errorf("missing default limit")}
 return s,nil
}

// ReadLimits uses an explicit datapath and never writes to OVS.
func ReadLimits(ctx context.Context, datapath string) (Snapshot,error) {
 if !strings.HasPrefix(datapath,"system@") || len(datapath)<=7{return Snapshot{},fmt.Errorf("explicit kernel datapath required")}
 out,err:=exec.CommandContext(ctx,"ovs-appctl","dpctl/ct-get-limits",datapath).Output()
 if err!=nil{return Snapshot{},fmt.Errorf("read OVS limits: %w",err)}
 return ParseLimits(string(out))
}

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

// Backend addresses one standalone kernel datapath; OVN-managed limits are
// intentionally outside the MVP's write scope.
type Backend struct { Datapath string; GuardWrites bool }

func (b Backend) command(ctx context.Context, action string, args ...string) ([]byte,error) {
 if !strings.HasPrefix(b.Datapath,"system@") || len(b.Datapath)<=7 { return nil,fmt.Errorf("explicit kernel datapath required") }
 argv:=append([]string{action,b.Datapath},args...)
 out,err:=exec.CommandContext(ctx,"ovs-appctl",argv...).CombinedOutput()
 if err!=nil {return nil,fmt.Errorf("%s: %w: %s",action,err,strings.TrimSpace(string(out)))}
 return out,nil
}

// Read returns explicit overrides when ids is empty, otherwise queries each
// requested zone (including inherited limits). Missing rows are errors.
func (b Backend) Read(ctx context.Context, ids []uint16) (Snapshot,error) {
 args:=[]string{}
 if len(ids)>0 {
  parts:=make([]string,len(ids))
  for i,z:=range ids {parts[i]=strconv.FormatUint(uint64(z),10)}
  args=append(args,"zone="+strings.Join(parts,","))
 }
 out,err:=b.command(ctx,"dpctl/ct-get-limits",args...)
 if err!=nil {return Snapshot{},err}
 s,err:=ParseLimits(string(out));if err!=nil{return Snapshot{},err}
 for _,z:=range ids {if _,ok:=s.Zones[z];!ok{return Snapshot{},fmt.Errorf("missing requested zone %d",z)}}
 return s,nil
}

func (b Backend) Set(ctx context.Context, id uint16, limit uint32) error {
 if limit==0 {return fmt.Errorf("zero means unlimited")}
 if b.GuardWrites {if err:=GuardStandalone(ctx);err!=nil{return err}}
 _,err:=b.command(ctx,"dpctl/ct-set-limits",fmt.Sprintf("zone=%d,limit=%d",id,limit))
 return err
}

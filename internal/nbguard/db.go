package nbguard

import (
 "context"
 "encoding/json"
 "fmt"
 "reflect"
 "sort"
 "strings"

 "github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
)

type Row map[string]any
type DB struct{Run ovs.CommandRunner; NB,SB string}
func (d DB) transact(ctx context.Context,nb bool,ops ...Row)([]Row,error){
 socket,name:=d.SB,"OVN_Southbound";if nb{socket,name=d.NB,"OVN_Northbound"}
 request:=[]any{name};for _,o:=range ops{request=append(request,o)}
 raw,e:=json.Marshal(request);if e!=nil{return nil,e}
 out,e:=d.Run(ctx,"ovsdb-client","transact",socket,string(raw));if e!=nil{return nil,fmt.Errorf("OVSDB transaction transport failure")}
 var result []Row
 if e=json.Unmarshal(out,&result);e!=nil||len(result)!=len(ops){return nil,fmt.Errorf("invalid OVSDB transaction response")}
 for _,r:=range result{if r==nil||r["error"]!=nil{return nil,fmt.Errorf("OVSDB transaction rejected")}}
 return result,nil
}
func (d DB) selectOne(ctx context.Context,nb bool,table,col string,value any,columns []string)(Row,error){
 r,e:=d.transact(ctx,nb,Row{"op":"select","table":table,"where":[][]any{{col,"==",value}},"columns":columns})
 if e!=nil{return nil,e}
 a,ok:=r[0]["rows"].([]any);if !ok||len(a)!=1{return nil,fmt.Errorf("expected one %s row",table)}
 row,ok:=a[0].(map[string]any);if !ok{return nil,fmt.Errorf("invalid row")}
 for _,c:=range columns{if _,ok=row[c];!ok{return nil,fmt.Errorf("missing column %s",c)}}
 return row,nil
}
var nbColumns=[]string{"_uuid","name","type","options","external_ids"}
func(d DB) logical(ctx context.Context,id string)(Row,error){
 r,e:=d.selectOne(ctx,true,"Logical_Switch_Port","name",id,nbColumns);if e!=nil{return nil,e}
 if r["name"]!=id||r["type"]!=""{return nil,fmt.Errorf("not an ordinary logical switch port")}
 if _,e=uuid(r["_uuid"]);e!=nil{return nil,e}
 return r,nil
}
func uuid(v any)(string,error){
 a,ok:=v.([]any);if !ok||len(a)!=2||a[0]!="uuid"{return "",fmt.Errorf("invalid UUID")}
 s,ok:=a[1].(string);if !ok||s==""{return "",fmt.Errorf("invalid UUID value")};return s,nil
}
func emptySet(v any)bool{a,ok:=v.([]any);if !ok||len(a)!=2||a[0]!="set"{return false};b,ok:=a[1].([]any);return ok&&len(b)==0}
func mapValues(v any)(map[string]string,error){
 a,ok:=v.([]any);if !ok||len(a)!=2||a[0]!="map"{return nil,fmt.Errorf("invalid OVSDB map")}
 pairs,ok:=a[1].([]any);if !ok{return nil,fmt.Errorf("invalid map pairs")}
 out:=map[string]string{}
 for _,p:=range pairs{b,ok:=p.([]any);if !ok||len(b)!=2{return nil,fmt.Errorf("invalid map pair")};k,ok:=b[0].(string);if !ok{return nil,fmt.Errorf("invalid key")};v,ok:=b[1].(string);if !ok{return nil,fmt.Errorf("invalid value")};if _,ok=out[k];ok{return nil,fmt.Errorf("duplicate map key")};out[k]=v}
 return out,nil
}
func encodeMap(m map[string]string)[]any{
 keys:=make([]string,0,len(m));for k:=range m{keys=append(keys,k)};sort.Strings(keys)
 pairs:=make([]any,0,len(m));for _,k:=range keys{pairs=append(pairs,[]any{k,m[k]})};return []any{"map",pairs}
}
func(d DB) localChassis(ctx context.Context)(Row,error){
 raw,e:=d.Run(ctx,"ovs-vsctl","get","Open_vSwitch",".","external_ids:system-id");if e!=nil{return nil,e}
 name:=strings.Trim(strings.TrimSpace(string(raw)),"\"");if name==""||strings.ContainsAny(name,"\r\n"){return nil,fmt.Errorf("invalid local chassis id")}
 return d.selectOne(ctx,false,"Chassis","name",name,[]string{"_uuid","name","hostname"})
}
func(d DB) binding(ctx context.Context,id string,chassis Row)(Row,error){
 cols:=[]string{"_uuid","logical_port","type","chassis","additional_chassis","requested_additional_chassis","requested_chassis","up"}
 r,e:=d.selectOne(ctx,false,"Port_Binding","logical_port",id,cols);if e!=nil{return nil,e}
 if r["type"]!=""||!reflect.DeepEqual(r["chassis"],chassis["_uuid"])||!emptySet(r["additional_chassis"])||!emptySet(r["requested_additional_chassis"])||r["up"]!=true{return nil,fmt.Errorf("port %s not exclusively up on local chassis",id)}
 if !emptySet(r["requested_chassis"])&&!reflect.DeepEqual(r["requested_chassis"],chassis["_uuid"]){return nil,fmt.Errorf("foreign requested chassis")}
 return r,nil
}

// CAS uses one atomic OVSDB transaction: exact full-row waits precede all
// updates. Only the options map is replaced; unrelated keys are preserved.
func(d DB) CAS(ctx context.Context,before,after []Row)error{
 ops:=[]Row{}
 for _,r:=range before{
  ops=append(ops,Row{"op":"wait","table":"Logical_Switch_Port","where":[][]any{{"_uuid","==",r["_uuid"]}},"columns":nbColumns,"until":"==","rows":[]Row{r},"timeout":0})
 }
 for _,r:=range after{
  ops=append(ops,Row{"op":"update","table":"Logical_Switch_Port","where":[][]any{{"_uuid","==",r["_uuid"]}},"row":Row{"options":r["options"]}})
 }
 if len(ops)==0{return fmt.Errorf("empty transaction")}
 result,e:=d.transact(ctx,true,ops...);if e!=nil{return e}
 for _,r:=range result[len(before):]{if r["count"]!=float64(1){return fmt.Errorf("unexpected updated row count")}}
 return nil
}

package ovn

import (
	"context"
	"testing"

	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
)

func TestParseAllocations(t *testing.T){
	a,err:=ParseAllocations("port-b 12\nrouter-a_snat 3\n")
	if err!=nil||len(a)!=2||a[0].Zone!=12||a[1].Zone!=3{t.Fatal(a,err)}
	for _,s:=range []string{"a 0","a 65536","a -1","a 1\na 2","a 1\nb 1","a 1 extra"}{
		if _,err:=ParseAllocations(s);err==nil{t.Fatal("accepted",s)}
	}
}
type reader struct{}
func(reader) Read(_ context.Context,ids []uint16)(ovs.Snapshot,error){
	z:=map[uint16]ovs.Zone{1:{ID:1,Limit:20,Count:5}}
	if len(ids)>0{z[2]=ovs.Zone{ID:2,Limit:100,Count:4}}
	return ovs.Snapshot{Default:100,Zones:z},nil
}
func TestInspectAndDrift(t *testing.T){
	for _,drift:=range []bool{false,true}{
		calls:=0
		list:=func(context.Context)([]Allocation,error){
			calls++
			if calls>1&&drift{return ParseAllocations("a 1\nb 3")}
			return ParseAllocations("a 1\nb 2")
		}
		o,err:=Inspect(context.Background(),reader{},list)
		if drift{if err==nil{t.Fatal("accepted changed map")};continue}
		if err!=nil||len(o)!=2||!o[0].Explicit||o[1].Explicit||o[1].Count!=4{t.Fatal(o,err)}
	}
}

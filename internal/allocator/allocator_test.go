package allocator

import "testing"

func TestPlan(t *testing.T) {
 got,err:=Plan(100,20,[]Tenant{{"a",[]uint16{2,1},41},{"b",[]uint16{3},39}})
 if err!=nil {t.Fatal(err)}
 if len(got)!=3 || got[0].Entries!=21 || got[1].Entries!=20 || got[2].Entries!=39 {t.Fatalf("unexpected plan: %+v",got)}
}
func TestInvalid(t *testing.T) {
 cases:=[][]Tenant{
  {{"a",[]uint16{1},81}},
  {{"a",[]uint16{1,2},1}},
  {{"a",[]uint16{1},20},{"b",[]uint16{1},20}},
  {{"a",[]uint16{1},20},{"a",[]uint16{2},20}},
 }
 for _,c:=range cases {if _,err:=Plan(100,20,c);err==nil{t.Errorf("accepted %+v",c)}}
}

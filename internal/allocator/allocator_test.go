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

func TestAdaptive(t *testing.T) {
 tenants := []Tenant{{"a", []uint16{2,1}, 60}, {"b", []uint16{3}, 20}}
 got, err := Adaptive(100,20,tenants,map[uint16]uint32{1:40,2:2,3:1})
 if err != nil || len(got)!=3 || got[0].Entries!=49 || got[1].Entries!=11 || got[2].Entries!=20 {t.Fatalf("%+v %v",got,err)}
 for _,counts:=range []map[uint16]uint32{{1:60,2:1,3:1},{1:1,3:1}} {
  if _,err:=Adaptive(100,20,tenants,counts);err==nil{t.Fatal("accepted unsafe counts")}
 }
}

func BenchmarkAdaptive(b *testing.B) {
 tenants:=make([]Tenant,100)
 counts:=map[uint16]uint32{}
 for i:=range tenants {
  zones:=make([]uint16,10)
  for j:=range zones {zones[j]=uint16(i*10+j+1); counts[zones[j]]=uint32(j*3)}
  tenants[i]=Tenant{ID:string(rune(1000+i)),Zones:zones,Budget:1000}
 }
 b.ReportAllocs()
 for i:=0;i<b.N;i++ {if _,err:=Adaptive(120000,20000,tenants,counts);err!=nil{b.Fatal(err)}}
}

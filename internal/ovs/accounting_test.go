package ovs

import "testing"

func TestParseLimits(t *testing.T){
 s,e:=ParseLimits("default limit=6\nzone=5,limit=6,count=2\nzone=6,limit=0,count=10\n")
 if e!=nil || s.Default!=6 || s.Zones[5].Count!=2 || s.Zones[6].Limit!=0{t.Fatalf("%+v %v",s,e)}
}
func TestRejectMalformed(t *testing.T){
 for _,raw:=range []string{"","default limit=1\nzone=65536,limit=1,count=0","default limit=1\nzone=1,limit=1,limit=2","default limit=1\nzone=1,limit=1,count=-1","default limit=1\nzone=1,limit=1,count=0\nzone=1,limit=1,count=0"}{
  if _,e:=ParseLimits(raw);e==nil{t.Errorf("accepted %q",raw)}
 }
}

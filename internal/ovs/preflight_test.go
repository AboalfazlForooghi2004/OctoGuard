package ovs

import "testing"

func TestOwnershipMarkers(t *testing.T){
	for _,tc:=range []struct{raw string;ok bool}{
		{`{"headings":["external_ids"],"data":[[["map",[["system-id","lab"]]]]]}`,true},
		{`{"headings":["external_ids"],"data":[[["map",[["ovn-remote","tcp:db"]]]]]}`,false},
		{`{"headings":["external_ids"],"data":[]}`,false},
		{`{"headings":["external_ids"],"data":[[["map",null]]]}`,false},
	}{
		if err:=checkExternalIDs([]byte(tc.raw));(err==nil)!=tc.ok{t.Fatal(tc.raw,err)}
	}
}
func TestDatapathOwnership(t *testing.T){
	for _,tc:=range []struct{raw string;ok bool}{
		{`{"headings":["ct_zones","ct_zone_default_limit"],"data":[[["map",[]],["set",[]]]]}`,true},
		{`{"headings":["ct_zones","ct_zone_default_limit"],"data":[]}`,true},
		{`{"headings":["ct_zones","ct_zone_default_limit"],"data":[[["map",[]],100]]}`,false},
		{`{"headings":["ct_zones","ct_zone_default_limit"],"data":[[["map",[[1,["uuid","x"]]]],["set",[]]]]}`,false},
	}{
		if err:=checkDatapaths([]byte(tc.raw));(err==nil)!=tc.ok{t.Fatal(tc.raw,err)}
	}
}
func TestKernelHeadroom(t *testing.T){
	for _,tc:=range []struct{k KernelCapacity;ok bool}{
		{KernelCapacity{Count:20,Max:100},true},
		{KernelCapacity{Count:80,Max:100},false},
		{KernelCapacity{Count:1,Max:79},false},
	}{
		if err:=tc.k.Check(80,20);(err==nil)!=tc.ok{t.Fatal(tc,err)}
	}
}

func TestSchemaFeatures(t *testing.T){
	for _,tc:=range []struct{raw string;def,limit,ok bool}{
		{`{"name":"Open_vSwitch","version":"8.3.0","tables":{"Open_vSwitch":{"columns":{"external_ids":{}}},"Datapath":{"columns":{"ct_zones":{}}},"CT_Zone":{"columns":{"timeout_policy":{}}}}}`,false,false,true},
		{`{"name":"Open_vSwitch","version":"8.5.0","tables":{"Open_vSwitch":{"columns":{"external_ids":{}}},"Datapath":{"columns":{"ct_zones":{},"ct_zone_default_limit":{}}},"CT_Zone":{"columns":{"limit":{}}}}}`,true,true,true},
		{`{"name":"Open_vSwitch","version":"8.5.0","tables":{}}`,false,false,false},
	}{
		s,err:=ParseSchema([]byte(tc.raw))
		if (err==nil)!=tc.ok||s.CTDefaultLimit!=tc.def||s.CTZoneLimit!=tc.limit{t.Fatal(s,err)}
	}
}

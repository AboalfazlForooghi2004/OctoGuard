// Package allocator plans conservative per-zone conntrack budgets.
package allocator

import (
 "fmt"
 "sort"
)

type Tenant struct {
 ID string
 Zones []uint16
 Budget uint32
}

type Limit struct {
 Tenant string
 Zone uint16
 Entries uint32
}

// Plan divides fixed tenant budgets across unique zones. Zero limits are
// rejected because OVS interprets zero as unlimited. This is an offline plan.
func Plan(capacity, reserve uint32, tenants []Tenant) ([]Limit, error) {
 if reserve >= capacity { return nil, fmt.Errorf("reserve must be below capacity") }
 var total uint64
 seen := map[uint16]bool{}
 ids := map[string]bool{}
 out := []Limit{}
 for _, t := range tenants {
  if t.ID == "" || ids[t.ID] || len(t.Zones)==0 || uint64(t.Budget)<uint64(len(t.Zones)) { return nil, fmt.Errorf("invalid tenant %q",t.ID) }
  ids[t.ID]=true
  total+=uint64(t.Budget)
  if total>uint64(capacity-reserve) { return nil,fmt.Errorf("capacity exceeded") }
  zones:=append([]uint16(nil),t.Zones...)
  sort.Slice(zones,func(i,j int)bool{return zones[i]<zones[j]})
  for i,z:=range zones {
   if seen[z] {return nil,fmt.Errorf("duplicate zone %d",z)}
   seen[z]=true
   q:=t.Budget/uint32(len(zones))
   if uint32(i)<t.Budget%uint32(len(zones)){q++}
   out=append(out,Limit{t.ID,z,q})
  }
 }
 sort.Slice(out,func(i,j int)bool{return out[i].Zone<out[j].Zone})
 return out,nil
}

// Adaptive redistributes each tenant's fixed budget according to observed
// occupancy, reserving at least one entry per zone. It never borrows from other
// tenants or proposes a limit below the supplied occupancy snapshot.
func Adaptive(capacity, reserve uint32, tenants []Tenant, counts map[uint16]uint32) ([]Limit, error) {
 base, err := Plan(capacity, reserve, tenants)
 if err != nil { return nil, err }
 groups := map[string][]int{}
 for i, l := range base { groups[l.Tenant] = append(groups[l.Tenant], i) }
 for _, t := range tenants {
  indices := groups[t.ID]
  var used uint64
  for _, i := range indices {
   n, ok := counts[base[i].Zone]
   if !ok { return nil, fmt.Errorf("missing count for zone %d", base[i].Zone) }
   if n == 0 { n = 1 }
   base[i].Entries = n
   used += uint64(n)
  }
  if used > uint64(t.Budget) { return nil, fmt.Errorf("tenant %s occupancy exceeds budget", t.ID) }
  spare := uint32(uint64(t.Budget)-used)
  for j,i := range indices {
   base[i].Entries += spare/uint32(len(indices))
   if uint32(j)<spare%uint32(len(indices)) { base[i].Entries++ }
  }
 }
 return base,nil
}

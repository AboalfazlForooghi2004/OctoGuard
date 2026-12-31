package transaction

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
	"github.com/AboalfazlForooghi2004/OctoGuard/internal/reconcile"
)

type backend struct {
	s ovs.Snapshot
	failAt int
	driftAt int
	writes int
}
func clone(s ovs.Snapshot) ovs.Snapshot {
	out:=ovs.Snapshot{Default:s.Default,Zones:map[uint16]ovs.Zone{}}
	for k,v:=range s.Zones{out.Zones[k]=v}
	return out
}
func (b *backend) Read(context.Context,[]uint16)(ovs.Snapshot,error){return clone(b.s),nil}
func (b *backend) Set(_ context.Context,id uint16,l uint32)error{
	b.writes++
	z:=b.s.Zones[id];z.Limit=l;b.s.Zones[id]=z
	if b.writes==b.driftAt {z=b.s.Zones[3];z.Limit++;b.s.Zones[3]=z}
	if b.writes==b.failAt{return errors.New("ambiguous acknowledgement after write")}
	return nil
}
func fixture()(*backend,Journal){
	s:=ovs.Snapshot{Default:100,Zones:map[uint16]ovs.Zone{
		1:{ID:1,Limit:40,Count:5},2:{ID:2,Limit:40,Count:5},3:{ID:3,Limit:10,Count:1},
	}}
	return &backend{s:clone(s)},Journal{Version:1,Identity:"boot/ns",Datapath:"system@ovs-system",State:"pending",Baseline:s,Changes:[]reconcile.Change{{Zone:1,Before:40,After:20},{Zone:2,Before:40,After:60}}}
}
func path(t *testing.T)string{
	t.Helper()
	d:=t.TempDir();if err:=os.Chmod(d,0700);err!=nil{t.Fatal(err)}
	return filepath.Join(d,"txn.json")
}
func TestCommitAndTerminalReplay(t *testing.T){
	b,j:=fixture();p:=path(t)
	if err:=Execute(context.Background(),b,p,j);err!=nil{t.Fatal(err)}
	a,err:=Load(p);if err!=nil||a.State!="committed"||b.writes!=2{t.Fatal(a,err,b.writes)}
	if err=Recover(context.Background(),b,p,j.Identity,j.Datapath);err==nil||b.writes!=2{t.Fatal("accepted replay",err)}
	if err=Execute(context.Background(),b,p,j);err==nil||b.writes!=2{t.Fatal("accepted existing",err)}
}
func TestAmbiguousWriteRollsBack(t *testing.T){
	for _,n:=range []int{1,2}{
		b,j:=fixture();b.failAt=n;p:=path(t)
		if err:=Execute(context.Background(),b,p,j);err==nil{t.Fatal("failure swallowed")}
		a,err:=Load(p);if err!=nil||a.State!="rolled_back"{t.Fatal(a,err)}
		if got,err:=j.prefix(b.s);err!=nil||got!=0{t.Fatal(got,err)}
	}
}
func TestRecoverEveryCrashBoundary(t *testing.T){
	for n:=0;n<=2;n++{
		b,j:=fixture();p:=path(t)
		if err:=save(p,j,true);err!=nil{t.Fatal(err)}
		for _,c:=range j.Changes[:n]{if err:=b.Set(context.Background(),c.Zone,c.After);err!=nil{t.Fatal(err)}}
		if err:=Recover(context.Background(),b,p,j.Identity,j.Datapath);err!=nil{t.Fatal(err)}
		if got,err:=j.prefix(b.s);err!=nil||got!=0{t.Fatal(got,err)}
	}
}
func TestDriftStopsWithoutMoreWrites(t *testing.T){
	b,j:=fixture();b.driftAt=1;p:=path(t)
	if err:=Execute(context.Background(),b,p,j);err==nil||b.writes!=1{t.Fatal(err,b.writes)}
	a,err:=Load(p);if err!=nil||a.State!="pending"{t.Fatal(a,err)}
}
func TestRecoveryRejectsOccupancyAndWrongIdentity(t *testing.T){
	b,j:=fixture();p:=path(t);if err:=save(p,j,true);err!=nil{t.Fatal(err)}
	for _,c:=range j.Changes{if err:=b.Set(context.Background(),c.Zone,c.After);err!=nil{t.Fatal(err)}}
	z:=b.s.Zones[2];z.Count=41;b.s.Zones[2]=z
	for _,id:=range []string{"other",j.Identity}{
		if err:=Recover(context.Background(),b,p,id,j.Datapath);err==nil||b.writes!=2{t.Fatal(err,b.writes)}
	}
}
func TestRecoveryRejectsNonPrefix(t *testing.T){
	b,j:=fixture();p:=path(t);if err:=save(p,j,true);err!=nil{t.Fatal(err)}
	if err:=b.Set(context.Background(),2,60);err!=nil{t.Fatal(err)}
	if err:=Recover(context.Background(),b,p,j.Identity,j.Datapath);err==nil||b.writes!=1{t.Fatal(err,b.writes)}
}
func TestRejectUnsafeJournal(t *testing.T){
	_,j:=fixture();p:=path(t);if err:=save(p,j,true);err!=nil{t.Fatal(err)}
	if err:=os.Chmod(p,0644);err!=nil{t.Fatal(err)}
	if _,err:=Load(p);err==nil{t.Fatal("accepted public journal")}
}

func TestPendingBlocksNewTransactionAndTerminalArchives(t *testing.T){
	b,j:=fixture();p:=path(t)
	if err:=save(p,j,true);err!=nil{t.Fatal(err)}
	if err:=ArchiveTerminal(p);err==nil{t.Fatal("pending transaction archived")}
	if err:=Recover(context.Background(),b,p,j.Identity,j.Datapath);err!=nil{t.Fatal(err)}
	if err:=ArchiveTerminal(p);err!=nil{t.Fatal(err)}
	if _,err:=os.Stat(p);!os.IsNotExist(err){t.Fatal(err)}
	history,err:=filepath.Glob(filepath.Join(filepath.Dir(p),"history-*"));if err!=nil||len(history)!=1{t.Fatal(history,err)}
	a,err:=Load(history[0]);if err!=nil||a.State!="rolled_back"{t.Fatal(a,err)}
	if err:=Execute(context.Background(),b,p,j);err!=nil{t.Fatal(err)}
}

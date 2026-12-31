// Package transaction manages durable, guarded transactions on an exclusively
// owned standalone OVS datapath. It cannot make OVS writes atomic.
package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
 "syscall"
	"time"

	"github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
	"github.com/AboalfazlForooghi2004/OctoGuard/internal/reconcile"
)

type Journal struct {
	Version int                `json:"version"`
	State string               `json:"state"`
	Identity string            `json:"identity"`
	Datapath string            `json:"datapath"`
	Baseline ovs.Snapshot      `json:"baseline"`
	Changes []reconcile.Change `json:"changes"`
}

// Identity binds recovery to the boot and network namespace. A recreated
// datapath within the same boot is still an operator responsibility.
func Identity() (string, error) {
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil { return "", err }
	ns, err := os.Readlink("/proc/self/ns/net")
	if err != nil { return "", err }
	return strings.TrimSpace(string(boot)) + "/" + ns, nil
}

func (j Journal) validate() error {
	if j.Version != 1 || j.Identity == "" || !strings.HasPrefix(j.Datapath,"system@") ||
		(j.State != "pending" && j.State != "committed" && j.State != "rolled_back") {
		return fmt.Errorf("invalid transaction metadata")
	}
	if len(j.Baseline.Zones)==0 { return fmt.Errorf("empty baseline") }
	for id,z := range j.Baseline.Zones {
		if id != z.ID || z.Limit == 0 { return fmt.Errorf("invalid baseline zone %d", id) }
	}
	seen:=map[uint16]bool{}
	increasing:=false
	for _,c:=range j.Changes {
		z,ok:=j.Baseline.Zones[c.Zone]
		if !ok || seen[c.Zone] || c.Before!=z.Limit || c.After==0 || c.Before==c.After || c.After<z.Count {
			return fmt.Errorf("invalid change for zone %d",c.Zone)
		}
		seen[c.Zone]=true
		if c.After>c.Before { increasing=true } else if increasing { return fmt.Errorf("decrease after increase") }
	}
	return nil
}

// prefix identifies the only valid crash states: the exact baseline plus a
// contiguous prefix of the planned writes. Counts are intentionally dynamic.
func (j Journal) prefix(s ovs.Snapshot) (int,error) {
	if s.Default!=j.Baseline.Default || len(s.Zones)!=len(j.Baseline.Zones) {
		return 0,fmt.Errorf("default or explicit zone membership drift")
	}
	changed:=map[uint16]bool{}
	n:=0
	for i,c:=range j.Changes {
		z,ok:=s.Zones[c.Zone]
		if !ok { return 0,fmt.Errorf("missing zone %d",c.Zone) }
		changed[c.Zone]=true
		if z.Limit==c.After && n==i { n++ } else if z.Limit!=c.Before {
			return 0,fmt.Errorf("non-prefix state or external drift in zone %d",c.Zone)
		}
	}
	for id,b:=range j.Baseline.Zones {
		z,ok:=s.Zones[id]
		if !ok || (!changed[id] && z.Limit!=b.Limit) { return 0,fmt.Errorf("external drift in zone %d",id) }
	}
	return n,nil
}

func privateDir(path string) error {
	d,err:=os.Lstat(filepath.Dir(path))
	if err!=nil { return err }
	owner,ok:=d.Sys().(*syscall.Stat_t)
 if !ok || owner.Uid!=uint32(os.Geteuid()) || !d.IsDir() || d.Mode().Perm()&0077!=0 { return fmt.Errorf("journal directory must be private (0700)") }
	return nil
}

// save publishes complete JSON using an atomic same-directory link (new) or
// rename (terminal state). Both the file and containing directory are synced.
func save(path string,j Journal,create bool) error {
	if err:=privateDir(path);err!=nil{return err}
	dir:=filepath.Dir(path)
	f,err:=os.CreateTemp(dir,".octoguard-");if err!=nil{return err}
	defer os.Remove(f.Name())
	err=json.NewEncoder(f).Encode(j)
	if err==nil {err=f.Sync()}
	ce:=f.Close();if err!=nil{return err};if ce!=nil{return ce}
	if create {err=os.Link(f.Name(),path)} else {err=os.Rename(f.Name(),path)}
	if err!=nil{return err}
	d,err:=os.Open(dir);if err!=nil{return err};defer d.Close()
	return d.Sync()
}

func Load(path string) (Journal,error) {
	var j Journal
	if err:=privateDir(path);err!=nil{return j,err}
	st,err:=os.Lstat(path);if err!=nil{return j,err}
	owner,ok:=st.Sys().(*syscall.Stat_t)
 if !ok || owner.Uid!=uint32(os.Geteuid()) || !st.Mode().IsRegular() || st.Mode().Perm()&0077!=0 || st.Size()>16*1024*1024 {return j,fmt.Errorf("unsafe journal file")}
	f,err:=os.Open(path);if err!=nil{return j,err};defer f.Close()
	dec:=json.NewDecoder(f);dec.DisallowUnknownFields()
	if err=dec.Decode(&j);err!=nil{return j,err}
	var extra any
	if err=dec.Decode(&extra);err!=io.EOF{return j,fmt.Errorf("trailing journal data")}
	return j,j.validate()
}

func check(ctx context.Context,b reconcile.Backend,j Journal,want int)(ovs.Snapshot,error){
	s,err:=b.Read(ctx,nil);if err!=nil{return s,err}
	got,err:=j.prefix(s);if err!=nil{return s,err}
	if got!=want{return s,fmt.Errorf("expected transaction prefix %d, got %d",want,got)}
	return s,nil
}

// Execute writes a durable pending record before any mutation. Any failure
// attempts occupancy-aware recovery using a fresh, bounded context.
func Execute(ctx context.Context,b reconcile.Backend,path string,j Journal) error {
	j.Version=1;j.State="pending"
	if err:=j.validate();err!=nil{return err}
	if _,err:=check(ctx,b,j,0);err!=nil{return err}
	if err:=save(path,j,true);err!=nil{return err}
	err:=forward(ctx,b,j)
	if err==nil {
		j.State="committed"
		// If publishing the terminal state fails, the durable pending record
		// is deliberately left for explicit operator recovery.
		return save(path,j,false)
	}
	rctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
	return errors.Join(err,Recover(rctx,b,path,j.Identity,j.Datapath))
}

func forward(ctx context.Context,b reconcile.Backend,j Journal)error{
	for i,c:=range j.Changes {
		s,err:=check(ctx,b,j,i);if err!=nil{return err}
		if s.Zones[c.Zone].Count>c.After{return fmt.Errorf("occupancy exceeds target for zone %d",c.Zone)}
		if err=b.Set(ctx,c.Zone,c.After);err!=nil{return err}
	}
	_,err:=check(ctx,b,j,len(j.Changes));return err
}

// Recover only accepts pending transactions for the same identity and
// datapath. It refuses to overwrite drift or reduce a limit below occupancy.
func Recover(ctx context.Context,b reconcile.Backend,path,identity,datapath string) error {
	j,err:=Load(path);if err!=nil{return err}
	if j.State!="pending" || j.Identity!=identity || j.Datapath!=datapath {return fmt.Errorf("journal is not pending or identity/datapath mismatch")}
	s,err:=b.Read(ctx,nil);if err!=nil{return err}
	n,err:=j.prefix(s);if err!=nil{return err}
	// Preflight the entire rollback before changing anything.
	for _,c:=range j.Changes[:n] {if s.Zones[c.Zone].Count>c.Before{return fmt.Errorf("rollback occupancy exceeds previous limit in zone %d",c.Zone)}}
	for n>0 {
		c:=j.Changes[n-1]
		s,err=check(ctx,b,j,n);if err!=nil{return err}
		if s.Zones[c.Zone].Count>c.Before{return fmt.Errorf("rollback occupancy exceeds previous limit in zone %d",c.Zone)}
		if err=b.Set(ctx,c.Zone,c.Before);err!=nil{return err}
		n--
	}
	if _,err=check(ctx,b,j,0);err!=nil{return err}
	j.State="rolled_back"
	return save(path,j,false)
}

// ArchiveTerminal preserves completed records before opening a new operation.
// Pending (or unreadable) records are a hard gate, not disposable history.
// Call with the host-wide write lock held.
func ArchiveTerminal(path string)error{
	j,err:=Load(path)
	if os.IsNotExist(err){
		// A missing file is only acceptable inside the existing private dir.
		return privateDir(path)
	}
	if err!=nil{return err}
	if j.State=="pending"{return fmt.Errorf("pending transaction blocks all new apply operations; recover first")}
	f,err:=os.CreateTemp(filepath.Dir(path),"history-")
	if err!=nil{return err}
	name:=f.Name()
	if err=f.Close();err!=nil{return err}
	// Rename replaces only our reserved, private placeholder.
	if err=os.Rename(path,name);err!=nil{os.Remove(name);return err}
	d,err:=os.Open(filepath.Dir(path));if err!=nil{return err};defer d.Close()
	return d.Sync()
}

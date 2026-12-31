package nbguard
import(
 "context"
 "encoding/json"
 "fmt"
 "io"
 "os"
 "path/filepath"
 "time"
 "syscall"
 "github.com/AboalfazlForooghi2004/OctoGuard/internal/transaction"
)
type Journal struct{Version int;State string;Identity string;Plan Plan}
func safeDir(path string)error{
 d,e:=os.Lstat(filepath.Dir(path));if e!=nil{return e}
 owner,ok:=d.Sys().(*syscall.Stat_t);if !ok||owner.Uid!=uint32(os.Geteuid())||!d.IsDir()||d.Mode().Perm()&0077!=0{return fmt.Errorf("journal directory must be private")}
 return nil
}
func save(path string,j Journal,create bool)error{
 if e:=safeDir(path);e!=nil{return e}
 f,e:=os.CreateTemp(filepath.Dir(path),".ovn-journal-");if e!=nil{return e};defer os.Remove(f.Name())
 e=json.NewEncoder(f).Encode(j);if e==nil{e=f.Sync()};ce:=f.Close();if e!=nil{return e};if ce!=nil{return ce}
 if create{e=os.Link(f.Name(),path)}else{e=os.Rename(f.Name(),path)};if e!=nil{return e}
 d,e:=os.Open(filepath.Dir(path));if e!=nil{return e};defer d.Close();return d.Sync()
}
func Load(path string)(Journal,error){
 var j Journal;if e:=safeDir(path);e!=nil{return j,e}
 st,e:=os.Lstat(path);if e!=nil{return j,e};owner,ok:=st.Sys().(*syscall.Stat_t);if !ok||owner.Uid!=uint32(os.Geteuid())||!st.Mode().IsRegular()||st.Mode().Perm()&0077!=0||st.Size()>16<<20{return j,fmt.Errorf("unsafe journal")}
 f,e:=os.Open(path);if e!=nil{return j,e};defer f.Close()
 dec:=json.NewDecoder(f);dec.DisallowUnknownFields();if e=dec.Decode(&j);e!=nil{return j,e}
 var extra any;if dec.Decode(&extra)!=io.EOF{return j,fmt.Errorf("trailing journal data")}
 if j.Version!=1||j.Identity==""||(j.State!="pending"&&j.State!="committed"&&j.State!="rolled_back")||len(j.Plan.Changes)==0{return j,fmt.Errorf("invalid journal")}
 if e=validate(j.Plan.Policy);e!=nil{return j,e}
 return j,nil
}
func Archive(path string)error{
 j,e:=Load(path);if os.IsNotExist(e){return safeDir(path)};if e!=nil{return e}
 if j.State=="pending"{return fmt.Errorf("pending OVN journal blocks apply")}
 f,e:=os.CreateTemp(filepath.Dir(path),"ovn-history-");if e!=nil{return e};name:=f.Name();if e=f.Close();e!=nil{return e}
 if e=os.Rename(path,name);e!=nil{os.Remove(name);return e}
 d,e:=os.Open(filepath.Dir(path));if e!=nil{return e};defer d.Close();return d.Sync()
}
func (e Engine) wait(ctx context.Context,p Plan,after bool)error{
 for{
  if err:=e.Match(ctx,p,after,false);err==nil{return nil}
  select{case <-ctx.Done():return fmt.Errorf("convergence not verified: %w",ctx.Err());case <-time.After(300*time.Millisecond):}
 }
}
func(e Engine) Apply(ctx context.Context,path string,p Plan)error{
 if err:=e.Match(ctx,p,false,false);err!=nil{return err}
 if !p.Changed(){return nil}
 identity,err:=transaction.Identity();if err!=nil{return err};j:=Journal{1,"pending",identity,p};if err:=save(path,j,true);err!=nil{return err}
 // Revalidate after persistence and before atomic NB transaction.
 if err:=e.Match(ctx,p,false,false);err!=nil{return err}
 b,a:=p.Rows(false);if err:=e.DB.CAS(ctx,b,a);err!=nil{return fmt.Errorf("NB outcome uncertain; recover pending journal: %w",err)}
 if err:=e.wait(ctx,p,true);err!=nil{return err}
 j.State="committed";return save(path,j,false)
}
func(e Engine) Recover(ctx context.Context,path string)error{
 j,err:=Load(path);if err!=nil{return err}
 if j.State!="pending"{return fmt.Errorf("journal is not pending")}
 identity,err:=transaction.Identity();if err!=nil||identity!=j.Identity{return fmt.Errorf("journal host/boot identity mismatch")}
 p:=j.Plan
 if err=e.Match(ctx,p,false,true);err==nil{j.State="rolled_back";return save(path,j,false)}
 if err=e.Match(ctx,p,true,true);err!=nil{return fmt.Errorf("recovery blocked by drift, placement, occupancy or unconverged state: %w",err)}
 b,a:=p.Rows(true);if err=e.DB.CAS(ctx,b,a);err!=nil{return err}
 if err=e.wait(ctx,p,false);err!=nil{return err}
 j.State="rolled_back";return save(path,j,false)
}

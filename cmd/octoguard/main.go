package main

import (
 "context"
 "encoding/json"
 "flag"
 "fmt"
 "os"
 "time"

 "github.com/AboalfazlForooghi2004/OctoGuard/internal/ovs"
)

func main(){
 dp:=flag.String("datapath","system@ovs-system","explicit kernel datapath")
 flag.Parse()
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
 defer cancel()
 s,err:=ovs.ReadLimits(ctx,*dp)
 if err==nil{err=json.NewEncoder(os.Stdout).Encode(s)}
 if err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)}
}

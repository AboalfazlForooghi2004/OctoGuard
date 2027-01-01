package neutron

// Candidate Neutron-owned quota contract. No CLI or production caller uses
// this code. The dedicated API extension is proposed, not upstream-supported.
import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "strconv"
)

const candidateQuotaAlias = "octoguard-ovn-ct-quota"
var errQuotaStale = errors.New("quota revision stale; replan explicitly")
var errQuotaUncertain = errors.New("quota outcome uncertain; read-only reconciliation required")

type quotaPort struct {
 Port
 Limit *uint32 `json:"ovn_ct_zone_limit"`
}
type quotaScope struct {
 PortID, Project, Host string
 Max uint32
}
type quotaPlan struct {
 Scope quotaScope
 Before quotaPort
 Target uint32
}

// candidateJSON deliberately uses the same bounded no-redirect TLS client
// as the existing read-only client. Error strings never include payloads.
func(c *Client) candidateJSON(ctx context.Context, method, suffix, match string, body []byte, out any)(int,error){
 req,err:=http.NewRequestWithContext(ctx,method,c.endpoint+suffix,bytes.NewReader(body));if err!=nil{return 0,fmt.Errorf("invalid request")}
 req.Header.Set("X-Auth-Token",c.token)
 if method==http.MethodPut{req.Header.Set("Content-Type","application/json");req.Header.Set("If-Match",match)}
 res,err:=c.http.Do(req);if err!=nil{return 0,fmt.Errorf("quota transport failure")}
 defer res.Body.Close()
 if res.StatusCode!=http.StatusOK{return res.StatusCode,fmt.Errorf("quota request status %d",res.StatusCode)}
 const maxBody=1<<20
 b,err:=io.ReadAll(io.LimitReader(res.Body,maxBody+1))
 if err!=nil||len(b)>maxBody{return res.StatusCode,fmt.Errorf("quota response exceeds size limit or is unreadable")}
 d:=json.NewDecoder(bytes.NewReader(b))
 if err=d.Decode(out);err!=nil{return res.StatusCode,fmt.Errorf("invalid quota response")}
 var extra any;if d.Decode(&extra)!=io.EOF{return res.StatusCode,fmt.Errorf("trailing quota data")}
 return res.StatusCode,nil
}

func(c *Client) candidateCapabilities(ctx context.Context)error{
 for _,alias:=range []string{"standard-attr-revisions","revision-if-match",candidateQuotaAlias}{
  var data struct{Extension struct{Alias string `json:"alias"`} `json:"extension"`}
  if _,err:=c.candidateJSON(ctx,http.MethodGet,"/extensions/"+alias,"",nil,&data);err!=nil||data.Extension.Alias!=alias{
   return fmt.Errorf("required quota extension unavailable: %s",alias)
  }
 }
 return nil
}

func(s quotaScope) valid()bool{return ValidID(s.PortID)&&s.Project!=""&&s.Host!=""&&s.Max>0}
func(s quotaScope) verify(p quotaPort)error{
 if err:=validateStablePort(p.Port,s.PortID);err!=nil{return err}
 if p.Project!=s.Project||p.Host!=s.Host||p.Limit==nil||*p.Limit==0||*p.Limit>s.Max{
  return fmt.Errorf("quota scope, placement or baseline mismatch")
 }
 return nil
}

func(c *Client) getCandidateQuota(ctx context.Context,s quotaScope)(quotaPort,error){
 if !s.valid(){return quotaPort{},fmt.Errorf("invalid quota enrollment")}
 var data struct{Port quotaPort `json:"port"`}
 if _,err:=c.candidateJSON(ctx,http.MethodGet,"/ports/"+s.PortID,"",nil,&data);err!=nil{return quotaPort{},err}
 if err:=s.verify(data.Port);err!=nil{return quotaPort{},err}
 return data.Port,nil
}

func(c *Client) planCandidateQuota(ctx context.Context,s quotaScope,target uint32)(quotaPlan,error){
 if !s.valid()||target==0||target>s.Max{return quotaPlan{},fmt.Errorf("quota target outside enrollment")}
 if err:=c.candidateCapabilities(ctx);err!=nil{return quotaPlan{},err}
 p,err:=c.getCandidateQuota(ctx,s);if err!=nil{return quotaPlan{},err}
 if *p.Limit==target{return quotaPlan{},fmt.Errorf("unchanged quota target")}
 return quotaPlan{Scope:s,Before:p,Target:target},nil
}

// applyCandidateQuota represents one conditional port update, not a tenant
// budget transaction. Unexported, intentionally disconnected from CLI and
// journal until the Neutron extension and real server authorization exist.
// Never fall back to raw NB writes or automatically retry a failed PUT.
func(c *Client) applyCandidateQuota(ctx context.Context,plan quotaPlan)(quotaPort,error){
 if !plan.Scope.valid()||plan.Target==0||plan.Target>plan.Scope.Max{return quotaPort{},fmt.Errorf("invalid quota plan")}
 if err:=plan.Scope.verify(plan.Before);err!=nil{return quotaPort{},err}
 if *plan.Before.Limit==plan.Target{return quotaPort{},fmt.Errorf("unchanged quota target")}
 if err:=c.candidateCapabilities(ctx);err!=nil{return quotaPort{},err}
 fresh,err:=c.getCandidateQuota(ctx,plan.Scope);if err!=nil{return quotaPort{},err}
 if *fresh.Revision!=*plan.Before.Revision||*fresh.Limit!=*plan.Before.Limit||fresh.Owner!=plan.Before.Owner{return quotaPort{},errQuotaStale}
 // Exactly one dedicated attribute. No caller-provided arbitrary JSON.
 body,err:=json.Marshal(map[string]map[string]uint32{"port":{"ovn_ct_zone_limit":plan.Target}});if err!=nil{return quotaPort{},err}
 match:=strconv.Quote("revision_number="+strconv.FormatInt(*fresh.Revision,10))
 var result struct{Port quotaPort `json:"port"`}
 status,err:=c.candidateJSON(ctx,http.MethodPut,"/ports/"+plan.Scope.PortID,match,body,&result)
 if status==http.StatusPreconditionFailed{return quotaPort{},errQuotaStale}
 if err!=nil{return quotaPort{},errQuotaUncertain}
 if plan.Scope.verify(result.Port)!=nil||*result.Port.Limit!=plan.Target||*result.Port.Revision<=*fresh.Revision||result.Port.Owner!=fresh.Owner{return quotaPort{},errQuotaUncertain}
 after,err:=c.getCandidateQuota(ctx,plan.Scope)
 if err!=nil||*after.Limit!=plan.Target||*after.Revision!=*result.Port.Revision||after.Owner!=fresh.Owner{return quotaPort{},errQuotaUncertain}
 return after,nil
}

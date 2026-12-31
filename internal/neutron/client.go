// Package neutron resolves enrolled port ownership through the Networking API.
package neutron

import (
 "context"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "path"
 "regexp"
 "strings"
 "time"
)

var uuidPattern=regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
func ValidID(s string)bool{return uuidPattern.MatchString(s)}

type Port struct {
 ID string `json:"id"`
 Project string `json:"project_id"`
 Host string `json:"binding:host_id"`
 Owner string `json:"device_owner"`
 VIF string `json:"binding:vif_type"`
 VNIC string `json:"binding:vnic_type"`
 Status string `json:"status"`
 Revision *int64 `json:"revision_number"`
 Profile map[string]any `json:"binding:profile"`
}
type Client struct{endpoint,token string;http *http.Client}
func New(endpoint,token string,lab bool)(*Client,error){
 u,e:=url.Parse(endpoint)
 if e!=nil||u.Host==""||u.User!=nil||u.RawQuery!=""||u.Fragment!=""{return nil,fmt.Errorf("invalid Neutron endpoint")}
 if u.Scheme!="https"&&!(lab&&u.Scheme=="http"&&(u.Hostname()=="127.0.0.1"||u.Hostname()=="::1")){return nil,fmt.Errorf("Neutron requires HTTPS (loopback HTTP lab only)")}
 apiPath:=strings.TrimRight(u.Path,"/")
 if u.RawPath!=""||path.Clean(apiPath)!=apiPath||!strings.HasSuffix(apiPath,"/v2.0")||token==""{return nil,fmt.Errorf("explicit Neutron /v2.0 endpoint and token required")}
 return &Client{endpoint:strings.TrimRight(endpoint,"/"),token:token,http:&http.Client{Timeout:10*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}},nil
}
func (c *Client) Get(ctx context.Context,id string)(Port,error){
 if !ValidID(id){return Port{},fmt.Errorf("invalid Neutron port UUID")}
 req,e:=http.NewRequestWithContext(ctx,http.MethodGet,c.endpoint+"/ports/"+id,nil);if e!=nil{return Port{},e}
 req.Header.Set("X-Auth-Token",c.token)
 res,e:=c.http.Do(req);if e!=nil{return Port{},fmt.Errorf("Neutron request failed")}
 defer res.Body.Close()
 if res.StatusCode!=200{return Port{},fmt.Errorf("Neutron port lookup status %d",res.StatusCode)}
 var v struct{Port Port `json:"port"`}
 d:=json.NewDecoder(io.LimitReader(res.Body,1<<20))
 if e=d.Decode(&v);e!=nil{return Port{},fmt.Errorf("invalid Neutron port response")}
 var extra any;if d.Decode(&extra)!=io.EOF{return Port{},fmt.Errorf("trailing Neutron data")}
 p:=v.Port
 if p.ID!=id||p.Project==""||p.Host==""||p.Revision==nil||*p.Revision<0||
  !strings.HasPrefix(p.Owner,"compute:")||p.VIF!="ovs"||p.VNIC!="normal"||p.Status!="ACTIVE"||p.Profile==nil||len(p.Profile)!=0 {
  return Port{},fmt.Errorf("port %s is not an eligible, stable compute VIF",id)
 }
 return p,nil
}

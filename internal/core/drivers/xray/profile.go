package xray

import (
 "encoding/json"
 "errors"
 "net/url"
 "strings"
 "veyra/internal/parser"
 "veyra/internal/storage"
)

// XHTTPProfile identifies the transport in the actual config (not its display name).
func XHTTPProfile(p storage.Profile) bool {
 c,e:=parser.DecodeNodeConfig(p.ConfigJSON)
 if e!=nil{return false}
 n:=strings.ToLower(strings.TrimSpace(c.Network))
 return n=="xhttp"||n=="splithttp"
}

// BuildXHTTPProfile preserves VLESS XHTTP link parameters in native Xray JSON.
// Unknown or security-sensitive extensions are explicitly rejected; the
// supervisor additionally performs the native version's config check.
func BuildXHTTPProfile(p storage.Profile)([]byte,error){
 c,e:=parser.DecodeNodeConfig(p.ConfigJSON)
 if e!=nil||!XHTTPProfile(p)||!strings.EqualFold(p.Protocol,"vless"){
  return nil,errors.New("Xray 节点连接与测速仅支持 VLESS XHTTP")
 }
 if c.UUID==""||p.Address==""||p.Port<1||p.Port>65535{return nil,errors.New("XHTTP 节点认证或服务器参数无效")}
 if c.Insecure{return nil,errors.New("节点要求跳过 TLS 证书验证；当前安全模式不允许")}
 if c.TLSRecordFragment{return nil,errors.New("XHTTP 不支持内嵌 TLS 记录分片设置")}
 if !c.TLS&&!c.Reality{return nil,errors.New("当前仅支持经过 TLS 或 REALITY 认证的 XHTTP 节点")}
 if c.Flow!=""{return nil,errors.New("XHTTP 节点含不兼容的 VLESS flow 参数")}
 q:=url.Values{}
 if c.RawURI!=""{
  u,err:=url.Parse(c.RawURI);if err!=nil{return nil,errors.New("XHTTP 原始链接无效")}
  q,err=url.ParseQuery(u.RawQuery);if err!=nil{return nil,errors.New("XHTTP 链接参数无效")}
 }
 for key,values:=range q{
  if len(values)!=1 {return nil,errors.New("XHTTP 链接存在重复参数")}
  switch strings.ToLower(key){
  case "type","security","sni","servername","fp","pbk","sid","spx","mode","host","path","extra","encryption","flow","alpn","allowinsecure","insecure","pqv","headertype":
  default:return nil,errors.New("XHTTP 链接存在当前未支持的扩展参数")
  }
 }
 if q.Get("headerType")!=""&&q.Get("headerType")!="none"{return nil,errors.New("XHTTP 不支持额外 RAW 头部")}
 if q.Get("pqv")!=""{return nil,errors.New("尚未支持 XHTTP REALITY 后量子验证参数")}
 if enc:=q.Get("encryption");enc!=""&&enc!="none"{return nil,errors.New("尚未支持 VLESS 扩展加密")}
 transport:=map[string]any{"path":c.Path}
 if c.Host!=""{transport["host"]=c.Host}
 mode:=q.Get("mode")
 switch mode{case "","auto","packet-up","stream-up","stream-one":default:return nil,errors.New("XHTTP mode 参数无效")}
 if mode!=""{transport["mode"]=mode}
 if raw:=q.Get("extra");raw!=""{
  var extra map[string]any
  if json.Unmarshal([]byte(raw),&extra)!=nil||extra==nil{return nil,errors.New("XHTTP extra 必须为 JSON 对象")}
  if err:=rejectUnsafe(extra);err!=nil{return nil,errors.New("XHTTP extra 包含未支持的安全敏感参数")}
  // The official core accepts hazardous ranges at config-check time. Do not
  // start arbitrary extra tuning until each parameter has bounded validation.
  for k,v:=range extra{switch k{case "noGRPCHeader","noSSEHeader":if _,ok:=v.(bool);!ok{return nil,errors.New("XHTTP extra 参数类型错误")};default:return nil,errors.New("XHTTP extra 含尚未验收的高级参数，请使用原生配置管理")}}
  transport["extra"]=extra
 }
 stream:=map[string]any{"network":"xhttp","xhttpSettings":transport,"security":"none"}
 if c.Reality{
  if c.RealityPubKey==""||c.SNI==""{return nil,errors.New("XHTTP REALITY 的公钥或 SNI 缺失")}
  fingerprint:=c.Fingerprint;if fingerprint==""{fingerprint="chrome"}
  rs:=map[string]any{"serverName":c.SNI,"fingerprint":fingerprint,"publicKey":c.RealityPubKey,"shortId":c.RealityShortID}
  if q.Get("spx")!=""{rs["spiderX"]=q.Get("spx")}
  stream["security"]="reality";stream["realitySettings"]=rs
 }else if c.TLS{
  tls:=map[string]any{"serverName":c.SNI}
  if c.Fingerprint!=""{tls["fingerprint"]=c.Fingerprint}
  if len(c.ALPN)>0{tls["alpn"]=c.ALPN}
  stream["security"]="tls";stream["tlsSettings"]=tls
 }
 out:=map[string]any{"protocol":"vless","tag":"proxy",
  "settings":map[string]any{"address":p.Address,"port":p.Port,"id":c.UUID,"encryption":"none"},
  "streamSettings":stream}
 return json.Marshal(map[string]any{"outbounds":[]any{out}})
}

package daemon

import(
 "context"
 "errors"
 "net"
 "path/filepath"
 "time"
 "veyra/internal/core/connection"
 "veyra/internal/core/drivers/xray"
 "veyra/internal/core/external"
 "veyra/internal/storage"
)

// URL probes run a separate, verified installed Xray process on a fresh
// loopback port. They never start/stop the active core, change TUN or sysproxy.
func(d *Daemon)probeXHTTP(ctx context.Context,p storage.Profile,s storage.GlobalSettings)(int,error){
 raw,err:=xray.BuildXHTTPProfile(p)
 if err!=nil{return 0,err}
 installed,err:=d.cores.List("xray")
 if err!=nil&&len(installed)==0{return 0,errors.New("无法校验已安装的官方 Xray 内核")}
 if len(installed)==0{return 0,errors.New("XHTTP 测速需要安装官方 Xray 内核，请在内核管理中安装")}
 select{case d.xrayProbeSlots<-struct{}{}:defer func(){<-d.xrayProbeSlots}();case <-ctx.Done():return 0,errors.New("测速请求已取消")}
 ln,err:=net.Listen("tcp4","127.0.0.1:0")
 if err!=nil{return 0,errors.New("无法为 Xray 测速分配独立端口")}
 port:=ln.Addr().(*net.TCPAddr).Port
 _=ln.Close()
 supervisor:=external.New(filepath.Join(d.opts.Endpoint.DataDir,"core-probes"),nil)
 defer supervisor.Stop()
 // Native process readiness and integrity checks precede network latency.
 if err=supervisor.Start(ctx,installed[0],raw,port);err!=nil{return 0,errors.New("Xray 原生配置校验或临时测速进程启动失败")}
 return connection.ProbePath(ctx,connection.Endpoint{Host:"127.0.0.1",Port:port},s.TestURL,time.Duration(s.TestTimeoutSec)*time.Second,nil)
}

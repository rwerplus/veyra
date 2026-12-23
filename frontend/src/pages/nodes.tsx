import { useMemo, useState } from "react"
import { ArrowDown, ArrowUp, ChevronDown, ClipboardPaste, Ellipsis, FolderOpen, Gauge, Globe2, Plus, Search, Server, Trash2, Pencil, Power, ListFilter, Check, Upload, ArrowUpDown } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Textarea } from "@/components/ui/textarea"
import { invoke, type Profile, type Snapshot, type PingResult } from "@/bridge"
import { cn } from "@/lib/utils"

export type RunAction = (name:string, task:()=>Promise<unknown>)=>Promise<boolean>
export const bytes = (value:number) => {
  const v=Number.isFinite(value)?Math.max(0,value):0
  const units=["B","KB","MB","GB","TB"]; let n=v, i=0
  while(n>=1024&&i<units.length-1){n/=1024;i++}
  return n.toLocaleString("zh-CN",{maximumFractionDigits:i?1:0})+" "+units[i]
}
export const rate = (n:number) => bytes(n)+"/s"
const latency = (n:number) => n<0?"未测试":n===0?"失败":n+" ms"
type Field = {key:string; label:string; kind?:"secret"|"number"|"bool"|"array"|"json"; protocols?:string[]}
const fields:Field[] = [
  {key:"uuid",label:"UUID",kind:"secret",protocols:["vless","vmess","tuic"]},
  {key:"username",label:"用户名",protocols:["socks","socks5","http","https"]},
  {key:"password",label:"密码",kind:"secret",protocols:["ss","trojan","hy2","hysteria2","tuic","socks","socks5","http","https"]},
  {key:"method",label:"加密方法",protocols:["ss"]},{key:"flow",label:"Flow",protocols:["vless"]},
  {key:"security",label:"Security",protocols:["vmess"]},{key:"alter_id",label:"Alter ID",kind:"number",protocols:["vmess"]},
  {key:"network",label:"传输类型",protocols:["vless","vmess","trojan"]},
  {key:"path",label:"Path",protocols:["vless","vmess","trojan"]},{key:"host",label:"Host",protocols:["vless","vmess","trojan"]},
  {key:"service_name",label:"gRPC ServiceName",protocols:["vless","vmess","trojan"]},{key:"headers",label:"传输 Headers",kind:"json",protocols:["vless","vmess","trojan"]},
  {key:"tls",label:"TLS",kind:"bool"},{key:"sni",label:"SNI"},{key:"alpn",label:"ALPN（逗号分隔）",kind:"array"},
  {key:"fingerprint",label:"uTLS 指纹"},{key:"tls_record_fragment",label:"TLS 记录分片",kind:"bool"},
  {key:"reality",label:"Reality",kind:"bool",protocols:["vless"]},{key:"reality_public_key",label:"Reality 公钥",protocols:["vless"]},
  {key:"reality_short_id",label:"Reality Short ID",protocols:["vless"]},
  {key:"server_ports",label:"端口跳跃（逗号分隔）",kind:"array",protocols:["hy2","hysteria2"]},
  {key:"hop_interval",label:"跳跃间隔",protocols:["hy2","hysteria2"]},{key:"obfs",label:"混淆方式",protocols:["hy2","hysteria2"]},
  {key:"obfs_password",label:"混淆密码",kind:"secret",protocols:["hy2","hysteria2"]},
  {key:"up_mbps",label:"上行 Mbps",kind:"number",protocols:["hy2","hysteria2"]},{key:"down_mbps",label:"下行 Mbps",kind:"number",protocols:["hy2","hysteria2"]},
  {key:"congestion_control",label:"拥塞控制",protocols:["tuic"]},{key:"udp_relay_mode",label:"UDP 转发",protocols:["tuic"]},{key:"zero_rtt",label:"0-RTT 握手",kind:"bool",protocols:["tuic"]},
]
function parseConfig(raw:string):Record<string,unknown>{
  const parsed:unknown=JSON.parse(raw||"{}")
  if (!parsed || typeof parsed!=="object" || Array.isArray(parsed)) throw new Error("高级参数必须为 JSON 对象")
  return parsed as Record<string,unknown>
}
function NodeEditor({profile,groups,onClose,run,pending}:{profile:Profile;groups:Snapshot["groups"];onClose:()=>void;run:RunAction;pending:boolean}){
  const [draft,setDraft]=useState(profile)
  const [advanced,setAdvanced]=useState(false)
  const [error,setError]=useState("")
  const [headerError,setHeaderError]=useState(false)
  const [raw,setRaw]=useState(profile.config_json||"{}")
  let config:Record<string,unknown>={}
  try {config=parseConfig(raw)} catch { /* repair through raw editor */ }
  const setField=(key:string,value:unknown)=>{
    try{
      const next=parseConfig(raw)
      if(value===""||value===undefined)delete next[key];else next[key]=value
      delete next.raw_uri
      setRaw(JSON.stringify(next,null,2));setError("")
    }catch{setError("请先修复高级参数 JSON")}
  }
  const save=async()=>{
    try{
      if(headerError&&!advanced)throw new Error("Headers 参数尚未通过 JSON 校验")
      if(!draft.name.trim()||!draft.address.trim()||!Number.isInteger(draft.port)||draft.port<1||draft.port>65535)throw new Error("请检查名称、服务器地址及端口")
      const next=parseConfig(raw)
      if(next.insecure===true)throw new Error("安全模式不允许跳过证书验证")
      const ok=await run("保存节点",()=>invoke("SaveProfile",{...draft,config_json:JSON.stringify(next)}))
      if(ok)onClose()
    }catch(e){setError(e instanceof Error?e.message:"节点参数无效")}
  }
  return <Dialog open onOpenChange={open=>{if(!open&&!pending)onClose()}}>
    <DialogContent className="max-h-[90dvh] overflow-auto sm:max-w-[44rem]">
      <DialogHeader><DialogTitle>{profile.id?"编辑节点":"新建节点"}</DialogTitle><DialogDescription>连接参数须通过本地核心校验后保存。</DialogDescription></DialogHeader>
      <div className="grid grid-cols-2 gap-3">
        <Label className="grid gap-1.5">名称<Input value={draft.name} onChange={e=>setDraft({...draft,name:e.target.value})}/></Label>
        <Label className="grid gap-1.5">分组<select className="native-select" value={draft.group_id} onChange={e=>setDraft({...draft,group_id:Number(e.target.value)})}>{groups.map(g=><option key={g.id} value={g.id}>{g.name}</option>)}</select></Label>
        <Label className="grid gap-1.5">服务器<Input value={draft.address} onChange={e=>setDraft({...draft,address:e.target.value})}/></Label>
        <Label className="grid gap-1.5">端口<Input type="number" min={1} max={65535} value={draft.port} onChange={e=>setDraft({...draft,port:Number(e.target.value)})}/></Label>
        <Label className="grid gap-1.5">协议<select className="native-select" value={draft.protocol} onChange={e=>setDraft({...draft,protocol:e.target.value})}>{Array.from(new Set([draft.protocol,"vless","vmess","ss","trojan","hy2","tuic","socks","http","https"])).map(p=><option key={p} value={p}>{p.toUpperCase()}</option>)}</select></Label>
        <Label className="grid gap-1.5">地区代码<Input value={draft.country_code} maxLength={8} onChange={e=>setDraft({...draft,country_code:e.target.value})}/></Label>
      </div>
      <div className="flex justify-between items-center border-t pt-3"><span className="font-semibold">协议参数</span><Button variant="outline" size="sm" onClick={()=>setAdvanced(!advanced)}>{advanced?"可视化":"高级 JSON"}<ChevronDown/></Button></div>
      {advanced?<Textarea className="font-mono min-h-52" spellCheck={false} value={raw} onChange={e=>setRaw(e.target.value)}/>:<div className="grid grid-cols-2 gap-3">
        {fields.filter(f=>!f.protocols||f.protocols.includes(draft.protocol)).map(f=>{
          const val=config[f.key]; const id="field-"+f.key
          if(f.kind==="bool")return <div key={f.key} className="flex items-center justify-between gap-2 border rounded-lg px-3 py-2"><Label htmlFor={id}>{f.label}</Label><Switch id={id} checked={val===true} onCheckedChange={v=>setField(f.key,v)}/></div>
          if(f.kind==="array"||f.kind==="json") return <Label key={f.key} className="grid gap-1.5">{f.label}<Input defaultValue={f.kind==="array"?(Array.isArray(val)?val.join(","):""):(val===undefined?"":JSON.stringify(val))} onBlur={e=>{
            const v=e.target.value
            if(f.kind==="json"){try{const h=v?JSON.parse(v):undefined;if(h!==undefined&&(!h||typeof h!=="object"||Array.isArray(h)))throw new Error("headers");setHeaderError(false);setField(f.key,h)}catch{setHeaderError(true);setError("Headers 需为 JSON 对象；可在高级 JSON 中编辑")}}
            else setField(f.key,v.split(",").map(x=>x.trim()).filter(Boolean))
          }}/></Label>
          return <Label key={f.key} className="grid gap-1.5">{f.label}<Input autoComplete="off" type={f.kind==="secret"?"password":f.kind==="number"?"number":"text"} value={String(val??"")} onChange={e=>{
            const v=e.target.value
            setField(f.key,f.kind==="number"?(v===""?undefined:Number(v)):v)
          }}/></Label>
        })}
        {config.insecure===true&&<div className="col-span-2 flex gap-3 items-center text-destructive"><span>旧配置跳过证书验证，启动前必须修复。</span><Button variant="outline" onClick={()=>setField("insecure",false)}>恢复证书验证</Button></div>}
      </div>}
      {error&&<p role="alert" className="text-sm text-destructive">{error}</p>}
      <DialogFooter><Button variant="outline" disabled={pending} onClick={onClose}>取消</Button><Button disabled={pending} onClick={save}>保存并校验</Button></DialogFooter>
    </DialogContent>
  </Dialog>
}
function emptyProfile(groupID:number):Profile{return {id:0,group_id:groupID,name:"",protocol:"vless",core_type:"singbox",address:"",port:443,config_json:"{}",latency_ms:-1,speed_dl_bps:0,speed_ul_bps:0,country_code:"",sort_order:0,created_at:0,updated_at:0}}
function TrafficChart({snapshot}:{snapshot:Snapshot}){
  const s=snapshot.status
  const dl=snapshot.download_series,ul=snapshot.upload_series
  const max=Math.max(1,...dl,...ul)
  const line=(values:number[])=>values.map((v,i)=>`${i*(420/Math.max(1,values.length-1))},${66-(Math.max(0,v)/max)*58}`).join(" ")
  return <section className="traffic-strip surface">
    <div className="traffic-metric"><span className="metric-label"><ArrowDown/> 下载</span><strong>{s.core_stats_available?rate(s.download_rate_bps):"—"}</strong><small>{s.core_stats_available?bytes(s.download_bytes):"统计不可用"}</small></div>
    <div className="traffic-metric"><span className="metric-label upload"><ArrowUp/> 上传</span><strong>{s.core_stats_available?rate(s.upload_rate_bps):"—"}</strong><small>{s.core_stats_available?bytes(s.upload_bytes):"统计不可用"}</small></div>
    <div className="traffic-metric"><span className="metric-label"><Globe2/> 活跃连接</span><strong>{s.core_connection_available?s.active_conns:"—"}</strong><small>混合端口 {s.mixed_port||"—"}</small></div>
    <div className="spark"><div className="flex justify-between gap-2 items-center text-xs text-muted-foreground"><span>实时流量</span><span>KB/s</span></div>
      <svg role="img" aria-label="实际实时上传与下载流量" viewBox="0 0 420 72" preserveAspectRatio="none">
        <path d="M0 18H420 M0 42H420 M0 66H420" stroke="var(--border)" strokeDasharray="2 5" fill="none"/>
        {s.core_stats_available&&dl.length>0&&<><polygon points={`0,66 ${line(dl)} 420,66`} fill="var(--brand)" opacity=".07"/><polyline points={line(dl)} stroke="var(--brand)" strokeWidth="1.6" vectorEffect="non-scaling-stroke" fill="none"/><polyline points={line(ul)} stroke="var(--upload)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" fill="none"/></>}
      </svg>
    </div>
  </section>
}
export function NodesPage({snapshot,run,pending,onNavigate,selectedId,setSelectedId,initialGroup=0}:{snapshot:Snapshot;run:RunAction;pending:boolean;onNavigate:(page:string)=>void;selectedId:number;setSelectedId:(id:number)=>void;initialGroup?:number}){
  const [search,setSearch]=useState("")
  const [group,setGroup]=useState(initialGroup)
  const [sort,setSort]=useState(false)
  const [editing,setEditing]=useState<Profile|null>(null)
  const [deleting,setDeleting]=useState<Profile|null>(null)
  const [importOpen,setImportOpen]=useState(false)
  const [content,setContent]=useState("")
  const [importError,setImportError]=useState("")
  const [clipboardBusy,setClipboardBusy]=useState(false)
  const [importGroup,setImportGroup]=useState(0)
  const [result,setResult]=useState("")
  const [checks,setChecks]=useState<Record<number,PingResult|undefined>>({})
  const [checking,setChecking]=useState<number[]>([])
  const [testProgress,setTestProgress]=useState<{done:number,total:number,passed:number}|null>(null)
  const needsXray=(p:Profile)=>{try{return ["xhttp","splithttp"].includes(String(JSON.parse(p.config_json||"{}").network||"").toLowerCase())}catch{return false}}
  const installXray=()=>void run("安装官方 Xray",async()=>{
    const release=await invoke<{version:string}>("CheckCoreRelease","xray")
    if(!release.version)throw Error("未找到官方 Xray 稳定版本")
    await invoke("InstallCore",{kind:"xray",version:release.version})
    setResult("官方 Xray 已安装，可重新测试 XHTTP 节点")
  })
  const testNodes=(ids:number[])=>void run("节点延迟测试",async()=>{
    const unique=[...new Set(ids)]
    setChecking(unique);setTestProgress({done:0,total:unique.length,passed:0})
    setChecks(prev=>{const next={...prev};for(const id of unique)delete next[id];return next})
    const concurrency=Math.max(1,Math.min(16,snapshot.settings.test_concurrency||8))
    let done=0,passed=0
    const pool=async(items:number[],limit:number)=>{
      let cursor=0
      const worker=async()=>{while(cursor<items.length){
        const id=items[cursor++]
        let checked:PingResult
        try{
          checked=await invoke<PingResult>("PingOne",id)
          if(checked.profile_id!==id)throw Error("测速返回了其他节点")
        }catch(e){checked={profile_id:id,latency_ms:-1,error:e instanceof Error?e.message:String(e)}}
        if(checked.latency_ms>0&&!checked.error)passed++
        done++
        setChecks(prev=>({...prev,[id]:checked}))
        setChecking(prev=>prev.filter(p=>p!==id))
        setTestProgress({done,total:unique.length,passed})
      }}
      await Promise.all(Array.from({length:Math.min(limit,items.length)},worker))
    }
    const native=unique.filter(id=>snapshot.profiles.some(p=>p.id===id&&needsXray(p)))
    const standard=unique.filter(id=>!native.includes(id))
    if(concurrency===1){await pool(standard,1);await pool(native,1)}
    else{const nativeSlots=native.length?Math.min(2,standard.length?concurrency-1:concurrency):0
      await Promise.all([pool(standard,concurrency-nativeSlots),pool(native,nativeSlots)])}
    await invoke("RefreshAll")
  })
  const shown=useMemo(()=>{
    const q=search.trim().toLowerCase()
    const list=snapshot.profiles.filter(p=>(!group||p.group_id===group)&&(!q||`${p.name} ${p.protocol} ${p.address} ${p.country_code}`.toLowerCase().includes(q)))
    if(sort)list.sort((a,b)=>(a.latency_ms>0?a.latency_ms:Infinity)-(b.latency_ms>0?b.latency_ms:Infinity))
    return list
  },[snapshot.profiles,group,search,sort])
  const s=snapshot.status
  function openImport(){setImportGroup(group||snapshot.groups[0]?.id||0);setImportError("");setContent("");setImportOpen(true)}
  const paste=async()=>{
    setClipboardBusy(true)
    try{setContent(await invoke<string>("ClipboardText"));setImportError("")}
    catch{setImportError("无法读取剪贴板，请手动粘贴。")}
    finally{setClipboardBusy(false)}
  }
  const importNodes=async()=>{
    if(!content.trim()||!importGroup)return
    let response:{imported?:Profile[];errors?:string[]}|undefined
    const ok=await run("导入节点",async()=>{response=await invoke("ImportContent",importGroup,content)})
    if(ok){
      const count=response?.imported?.length??0,failed=response?.errors?.length??0
      setResult(`已导入 ${count} 个节点${failed?` · ${failed} 项未通过校验`:""}`)
      setImportOpen(false);setContent("")
    }
  }
  return <div className="nodes-page">
    <div className="page-heading"><div><p className="eyebrow">NETWORK / WORKSPACE</p><h1>代理节点</h1><span className="text-sm text-muted-foreground">{snapshot.profiles.length} 个节点 · {snapshot.groups.length} 个分组</span></div><div className="flex gap-2 flex-wrap justify-end">
      <Button variant="outline" disabled={pending} onClick={()=>onNavigate("subscriptions")}><FolderOpen/>订阅管理</Button>
      <DropdownMenu><DropdownMenuTrigger asChild><Button disabled={pending}><Plus/> 添加节点<ChevronDown/></Button></DropdownMenuTrigger><DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={openImport}><ClipboardPaste/> 导入链接 / 配置</DropdownMenuItem>
        <DropdownMenuItem onSelect={()=>setEditing(emptyProfile(group||snapshot.groups[0]?.id||0))}><Plus/> 手动新建</DropdownMenuItem>
      </DropdownMenuContent></DropdownMenu>
    </div></div>
    <TrafficChart snapshot={snapshot}/>
    {result&&<div className="notice"><Check className="size-4"/> {result}</div>}
    <section className="node-table surface">
      <div className="node-toolbar">
        <div className="group-tabs"><button className={cn("group-tab",group===0&&"active")} onClick={()=>setGroup(0)}>全部 <span>{snapshot.profiles.length}</span></button>{snapshot.groups.map(g=><button key={g.id} className={cn("group-tab",group===g.id&&"active")} onClick={()=>setGroup(g.id)}>{g.name}<span>{snapshot.profiles.filter(p=>p.group_id===g.id).length}</span></button>)}</div>
        <div className="node-search-row">
          <div className="relative min-w-0 flex-1 sm:max-w-xs"><Search className="absolute left-2.5 top-1/2 -translate-y-1/2 size-4 text-muted-foreground"/><Input className="pl-9" placeholder="搜索节点、地址或协议" value={search} onChange={e=>setSearch(e.target.value)} aria-label="搜索节点"/></div>
          <Button variant="outline" size="sm" disabled={!shown.length||pending} onClick={()=>testNodes(shown.map(p=>p.id))}><Gauge/> 测速</Button>
          <Button variant={sort?"secondary":"outline"} size="sm" aria-pressed={sort} onClick={()=>setSort(!sort)}><ArrowUpDown/> 延迟排序</Button>
          <Badge variant="outline" className="ml-auto">{shown.length} 项</Badge>
        </div>
      </div>
      {testProgress&&<div role="status" className="flex flex-wrap gap-2 items-center border-b px-3 py-2 text-xs text-muted-foreground"><span>{snapshot.settings.test_mode==="tcp"?"TCP 握手":"URL 延迟"} · {testProgress.done}/{testProgress.total}</span><span className="text-success">{testProgress.passed} 成功</span><span className="text-destructive">{testProgress.done-testProgress.passed} 失败</span>{checking.length>0&&<span>正在测试…</span>}</div>}
      {!shown.length?<div className="empty-node"><div className="empty-icon"><Server/></div><h2>{snapshot.profiles.length?"没有匹配的节点":"还没有代理节点"}</h2><p>{snapshot.profiles.length?"调整搜索词或选择其他分组。":"从已有订阅、分享链接或配置开始。"}</p><div className="flex gap-2 justify-center flex-wrap">
        {snapshot.profiles.length?<Button variant="outline" onClick={()=>{setSearch("");setGroup(0)}}><ListFilter/>清除筛选</Button>:<><Button onClick={openImport}><Upload/> 导入节点</Button><Button variant="outline" onClick={()=>onNavigate("subscriptions")}>添加订阅</Button></>}
      </div></div>:<Table className="node-grid">
        <TableHeader><TableRow><TableHead className="w-10"></TableHead><TableHead>节点名称</TableHead><TableHead>协议</TableHead><TableHead>服务器</TableHead><TableHead>延迟</TableHead><TableHead className="text-right">操作</TableHead></TableRow></TableHeader>
        <TableBody>{shown.map(p=>{
          const active=s.running&&s.active_profile_id===p.id,selected=p.id===selectedId
          const checked=checks[p.id],busy=checking.includes(p.id)
          const value=checked?checked.latency_ms:p.latency_ms
          const requiresXray=needsXray(p)
          const fail=!!checked?.error
          return <TableRow key={p.id} data-state={selected?"selected":undefined} onClick={()=>setSelectedId(p.id)} className={cn("cursor-pointer",active&&"active-node")}>
            <TableCell><button aria-label={`选择 ${p.name}`} aria-pressed={selected} onClick={()=>setSelectedId(p.id)} className={cn("row-radio",selected&&"checked")}>{selected&&<span/>}</button></TableCell>
            <TableCell><div className="flex items-center gap-2"><div className="node-icon"><Server className="size-4"/></div><div className="min-w-0"><div className="font-medium truncate max-w-48" title={p.name}>{p.name}</div><small className="text-muted-foreground">{p.country_code||snapshot.groups.find(g=>g.id===p.group_id)?.name||"未分组"}{active&&<span className="active-note"> · 使用中</span>}</small></div></div></TableCell>
            <TableCell><Badge variant="secondary">{p.protocol.toUpperCase()}{requiresXray?" · XHTTP":""}</Badge></TableCell><TableCell className="max-w-44 truncate font-mono text-xs" title={p.address+":"+p.port}>{p.address}:{p.port}</TableCell>
            <TableCell><div className="min-w-0"><span title={checked?.error} className={cn("tabular-nums font-medium",busy?"text-muted-foreground":fail||value===0?"text-destructive":value>0&&value<150?"text-success":"text-muted-foreground")}>{busy?"测试中…":fail?(checked?.error?.includes("超时")?"超时":"失败"):latency(value)}</span>{fail&&<div title={checked?.error} className="max-w-44 truncate text-xs text-destructive">{checked?.error}</div>}{requiresXray&&!busy&&checked?.error?.includes("安装官方 Xray")&&<Button variant="link" size="sm" className="h-auto p-0 text-xs" disabled={pending} onClick={e=>{e.stopPropagation();installXray()}}>安装 Xray</Button>}</div></TableCell>
            <TableCell className="text-right"><div className="flex gap-1 justify-end"><Button size="icon-sm" variant={active?"secondary":"ghost"} title={active?"断开节点":"连接节点"} disabled={pending||!snapshot.status_verified||s.core_external&&!active} onClick={e=>{e.stopPropagation();void run(active?"断开连接":"连接节点",()=>active?invoke("StopCore"):invoke("StartProfile",p.id))}}><Power/></Button><DropdownMenu><DropdownMenuTrigger asChild><Button size="icon-sm" variant="ghost" title="节点操作"><Ellipsis/></Button></DropdownMenuTrigger><DropdownMenuContent align="end">
              <DropdownMenuItem disabled={pending} onSelect={()=>setEditing(p)}><Pencil/> 编辑</DropdownMenuItem><DropdownMenuItem disabled={pending} onSelect={()=>testNodes([p.id])}><Gauge/> 测速</DropdownMenuItem><DropdownMenuItem disabled={pending||active} variant="destructive" onSelect={()=>setDeleting(p)}><Trash2/> 删除</DropdownMenuItem>
            </DropdownMenuContent></DropdownMenu></div></TableCell>
          </TableRow>
        })}</TableBody>
      </Table>}
      <footer className="table-footer"><span>{shown.length} / {snapshot.profiles.length} 个节点</span><span className="flex items-center gap-1.5"><span className="status-dot"/> 本地节点库</span></footer>
    </section>
    {editing&&<NodeEditor key={editing.id} profile={editing} groups={snapshot.groups} pending={pending} run={run} onClose={()=>setEditing(null)}/>}
    <Dialog open={importOpen} onOpenChange={v=>{if(!pending)setImportOpen(v)}}>
      <DialogContent className="sm:max-w-[38rem]"><DialogHeader><DialogTitle>导入代理节点</DialogTitle><DialogDescription>支持分享链接、Base64 订阅内容及受支持的配置格式；不会自动连接。</DialogDescription></DialogHeader>
      <Label className="grid gap-1.5">导入至<select className="native-select" value={importGroup} onChange={e=>setImportGroup(Number(e.target.value))}>{snapshot.groups.map(g=><option key={g.id} value={g.id}>{g.name}</option>)}</select></Label>
      <Textarea aria-label="节点链接或配置" value={content} onChange={e=>setContent(e.target.value)} placeholder="粘贴节点链接或配置" className="font-mono min-h-40" spellCheck={false}/>
      <Button variant="outline" disabled={clipboardBusy||pending} onClick={paste}><ClipboardPaste/>读取剪贴板</Button>{importError&&<p className="text-destructive text-sm">{importError}</p>}
      <DialogFooter><Button variant="outline" disabled={pending} onClick={()=>setImportOpen(false)}>取消</Button><Button disabled={pending||!content.trim()||!importGroup} onClick={importNodes}>导入</Button></DialogFooter></DialogContent>
    </Dialog>
    <Dialog open={!!deleting} onOpenChange={open=>{if(!open&&!pending)setDeleting(null)}}><DialogContent><DialogHeader><DialogTitle>删除节点</DialogTitle><DialogDescription>确定删除「{deleting?.name}」？此操作不可撤销。</DialogDescription></DialogHeader><DialogFooter><Button variant="outline" disabled={pending} onClick={()=>setDeleting(null)}>取消</Button><Button variant="destructive" disabled={pending} onClick={async()=>{if(deleting&&await run("删除节点",()=>invoke("DeleteProfile",deleting.id)))setDeleting(null)}}>删除</Button></DialogFooter></DialogContent></Dialog>
  </div>
}

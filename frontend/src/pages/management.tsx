import { useEffect, useRef, useState } from "react"
import type { ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Plus, RefreshCw, Pencil, Trash2, Upload, Rss } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Tabs,TabsContent,TabsList,TabsTrigger } from "@/components/ui/tabs"
import { invoke, subscribe, type Snapshot } from "@/bridge"
import { bytes } from "./nodes"
import { MihomoGroups } from "./mihomo-groups"
import { ConfirmProvider,useConfirm } from "./management-confirm"
import { type JSONValue,type JSONRecord,asRecord,asString,asList,asNumber,Choice,Field,Toggle,JsonForm,move,parseEditorJSON } from "./management-form"

export interface ManagementPageProps {page:string;snapshot:Snapshot;refresh:()=>Promise<void>;onOpenGroup?:(id:number)=>void}
type Props=Omit<ManagementPageProps,"page">
const list=(v:unknown):JSONRecord[]=>asList(v).map(asRecord)
const str=asString
const num=asNumber
const rec=asRecord
const clone=(r:JSONRecord):JSONRecord=>JSON.parse(JSON.stringify(r))
const opts=(arr:string[])=>arr.map(value=>({value,label:value}))
const fmt=(n:unknown)=>new Intl.NumberFormat("zh-CN",{notation:"compact",maximumFractionDigits:2}).format(num(n))
const time=(n:unknown)=>num(n)?new Date(num(n)<1e12?num(n)*1000:num(n)).toLocaleString("zh-CN"):"—"
const errorText=(e:unknown)=>e instanceof Error?e.message:String(e)
function useAction(refresh:()=>Promise<void>){
 const [busy,setBusy]=useState(false),[message,setMessage]=useState(""),[error,setError]=useState("")
 const running=useRef(false)
 async function run<T>(fn:()=>Promise<T>,success="",reload=true):Promise<T|undefined>{
  if(running.current)return;running.current=true;setBusy(true);setError("");setMessage("")
  try{const value=await fn();if(success)setMessage(success);if(reload){try{await refresh()}catch(e){setError("操作已完成，刷新失败："+errorText(e))}}return value}
  catch(e){setError(errorText(e));return undefined}
  finally{running.current=false;setBusy(false)}
 }
 return {busy,error,message,run,setError,setMessage}
}
type Act=ReturnType<typeof useAction>
function Notice({a}:{a:Act}){return <>{a.error&&<div role="alert" className="rounded-md border border-destructive/40 bg-destructive/5 p-2 text-sm text-destructive break-all">{a.error}</div>}{a.message&&<div role="status" className="rounded-md border bg-muted/40 p-2 text-sm break-all">{a.message}</div>}{a.busy&&<div role="status" className="text-xs text-muted-foreground">正在处理…</div>}</>}
function Header({title,extra}:{title:string;extra?:ReactNode}){return <div className="flex flex-wrap items-center justify-between gap-2"><h2 className="font-semibold text-xl tracking-tight">{title}</h2><div className="flex flex-wrap items-center gap-2">{extra}</div></div>}
function Box({title,children,extra}:{title?:string;children:ReactNode;extra?:ReactNode}){return <section className="min-w-0 rounded-xl border bg-card p-3 space-y-3">{title&&<div className="flex flex-wrap items-center justify-between gap-2"><h3 className="font-medium text-sm">{title}</h3>{extra}</div>}{children}</section>}
function TextField({r,onChange,k,label,type="text"}:{r:JSONRecord;onChange:(r:JSONRecord)=>void;k:string;label:string;type?:string}){return <Field name={label}><Input autoComplete="off" type={type} value={str(r[k])} onChange={e=>onChange({...r,[k]:type==="number"?Number(e.target.value):e.target.value})}/></Field>}
function BoolField({r,onChange,k,label}:{r:JSONRecord;onChange:(r:JSONRecord)=>void;k:string;label:string}){return <div className="flex items-center justify-between gap-2 rounded-md border p-2"><span className="text-sm">{label}</span><Toggle value={r[k]===true} onChange={v=>onChange({...r,[k]:v})}/></div>}
function PickField({r,onChange,k,label,options}:{r:JSONRecord;onChange:(r:JSONRecord)=>void;k:string;label:string;options:{value:string;label:string}[]}){return <Field name={label}><Choice value={str(r[k])} options={options} onChange={v=>onChange({...r,[k]:v})}/></Field>}
function Download({raw,name}:{raw:string;name:string}){
 const [error,setError]=useState(""),[pending,setPending]=useState(false)
 return <div className="flex flex-col gap-1"><Button variant="outline" size="sm" disabled={pending||!raw.trim()} onClick={async()=>{setPending(true);setError("");try{await invoke("SaveJSONFile",name.includes("policy")?"policy":"groups",raw)}catch(e){setError(errorText(e))}finally{setPending(false)}}}>导出 JSON</Button>{error&&<span role="alert" className="text-xs text-destructive">{error}</span>}</div>
}
function FileJSON({onChange}:{onChange:(v:string)=>void}){
 const [error,setError]=useState(""),[pending,setPending]=useState(false)
 return <div><Button variant="outline" disabled={pending} onClick={async()=>{setPending(true);setError("");try{const raw=await invoke<string>("OpenJSONFile");if(raw)onChange(raw)}catch(e){setError(errorText(e))}finally{setPending(false)}}}>打开 JSON 文件</Button>{error&&<span role="alert" className="text-xs text-destructive">{error}</span>}</div>
}
function targets(s:JSONRecord){return [{value:"proxy",label:"代理"},{value:"direct",label:"直连"},{value:"block",label:"拦截"},...list(rec(s.policy).groups).map(g=>({value:"group:"+str(g.id),label:"分组 · "+str(g.name)})),...list(s.profiles).map(p=>({value:"profile:"+str(p.id),label:"节点 · "+str(p.name)}))]}
function subscriptionInfo(raw:unknown){
 const info:Record<string,number>={}
 for(const part of str(raw).split(";")){
  const [name,value]=part.split("=").map(s=>s.trim());if(!name||!value||!/^[0-9]+$/.test(value))continue
  const n=Number(value);if(Number.isSafeInteger(n)&&n>=0&&["upload","download","total","expire"].includes(name.toLowerCase()))info[name.toLowerCase()]=n
 }
 const used=info.upload!==undefined&&info.download!==undefined?info.upload+info.download:undefined
 return {used,total:info.total,expire:info.expire}
}
function Subscriptions({snapshot,refresh,onOpenGroup}:Props){
 const confirmAction=useConfirm()
 const s=rec(snapshot),a=useAction(refresh),[draft,setDraft]=useState<JSONRecord|null>(null),[content,setContent]=useState(""),[gid,setGid]=useState(""),[importOpen,setImportOpen]=useState(false)
 const subscriptions=list(s.groups).filter(g=>g.type==="subscription")
 const create=()=>setDraft({id:0,name:"",type:"subscription",sub_url:"",sub_auto_update_min:0,sub_use_proxy:false})
 const showImport=()=>{setGid(str(list(s.groups)[0]?.id));setContent("");setImportOpen(true)}
 return <>
 <Header title="订阅管理" extra={<>{subscriptions.length>0&&<Button variant="outline" disabled={a.busy} onClick={()=>void a.run(async()=>{let ok=0,failed=0;for(const g of subscriptions){try{await invoke("UpdateSubscription",g.id);ok++}catch{failed++}}a.setMessage(`更新 ${ok} 项，失败 ${failed} 项`)})}><RefreshCw/>更新全部</Button>}<Button variant="outline" disabled={a.busy} onClick={showImport}><Upload/>导入节点</Button><Button disabled={a.busy} onClick={create}><Plus/>新增订阅</Button></>}/>
 <Notice a={a}/>
 {subscriptions.length?<div className="grid gap-3" style={{gridTemplateColumns:"repeat(auto-fill,minmax(min(100%, 22rem),1fr))"}}>
 {subscriptions.map(g=>{const info=subscriptionInfo(g.sub_userinfo_raw),count=list(s.profiles).filter(p=>p.group_id===g.id).length,pct=info.total&&info.used!==undefined?Math.min(100,info.used/info.total*100):undefined;return <article key={str(g.id)} className="surface p-4 flex flex-col gap-3">
 <div className="flex gap-3 items-start"><span className="rounded-md bg-muted p-2"><Rss className="size-5"/></span><button className="min-w-0 flex-1 text-left" onClick={()=>onOpenGroup?.(num(g.id))} title="查看节点"><div className="truncate text-base font-semibold">{str(g.name)}</div><span className="text-xs text-muted-foreground">{count} 个节点 · {num(g.sub_auto_update_min)>0?"自动更新":"手动更新"}{g.sub_use_proxy?" · 通过代理":""}</span></button><div className="flex gap-1"><Button size="icon-sm" variant="ghost" title="更新订阅" aria-label={"更新 "+str(g.name)} disabled={a.busy} onClick={()=>void a.run(async()=>{const r=rec(await invoke("UpdateSubscription",g.id));a.setMessage("导入 "+str(r.imported)+" 个；"+asList(r.errors).join("；"))})}><RefreshCw/></Button><Button size="icon-sm" variant="ghost" title="编辑订阅" aria-label={"编辑 "+str(g.name)} disabled={a.busy} onClick={()=>setDraft(clone(g))}><Pencil/></Button><Button size="icon-sm" variant="ghost" title="删除订阅" aria-label={"删除 "+str(g.name)} disabled={a.busy} onClick={async()=>{if(await confirmAction("删除订阅及其节点？"))void a.run(()=>invoke("DeleteGroup",g.id),"已删除")}}><Trash2/></Button></div></div>
 {(info.used!==undefined||info.total!==undefined)&&<div className="space-y-2"><div className="flex justify-between text-sm"><span className="text-muted-foreground">流量使用</span><span className="font-medium tabular-nums">{info.used!==undefined?bytes(info.used):"—"}{info.total!==undefined?" / "+(info.total===0?"无限制":bytes(info.total)):""}</span></div>{pct!==undefined&&<div className="h-1.5 rounded-full bg-muted overflow-hidden" role="progressbar" aria-label="已用流量" aria-valuenow={Math.round(pct)}><div className="h-full bg-primary rounded-full" style={{width:pct+"%"}}/></div>}</div>}
 <div className="border-t pt-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground"><span>更新：{time(g.sub_last_updated_at)}</span>{info.expire!==undefined&&<span>到期：{info.expire===0?"长期有效":new Date(info.expire*1000).toLocaleDateString("zh-CN")}</span>}{num(g.sub_auto_update_min)>0&&<span>每 {num(g.sub_auto_update_min)} 分钟</span>}<Button size="sm" variant="ghost" className="ml-auto h-auto p-0" onClick={()=>onOpenGroup?.(num(g.id))}>查看节点</Button></div>
 </article>})}</div>:<div className="surface flex flex-col items-center justify-center gap-3 py-16 text-center"><div className="empty-icon"><Rss/></div><h2 className="font-semibold">暂无订阅</h2><Button onClick={create}><Plus/>新增订阅</Button></div>}
 <Dialog open={draft!==null} onOpenChange={v=>{if(!v&&!a.busy)setDraft(null)}}>
 <DialogContent className="sm:max-w-lg"><DialogHeader><DialogTitle>{num(draft?.id)?"编辑订阅":"新增订阅"}</DialogTitle><DialogDescription>配置订阅地址与更新设置</DialogDescription></DialogHeader>
 {draft&&<div className="grid gap-4"><TextField r={draft} onChange={setDraft} k="name" label="订阅名称"/><TextField r={draft} onChange={setDraft} k="sub_url" label="订阅地址（HTTPS）"/><div className="grid gap-3 sm:grid-cols-2"><TextField r={draft} onChange={setDraft} k="sub_auto_update_min" label="更新间隔（分钟，0 为手动）" type="number"/><BoolField r={draft} onChange={setDraft} k="sub_use_proxy" label="通过代理更新"/></div></div>}
 {a.error&&<div role="alert" className="text-sm text-destructive">{a.error}</div>}
 <DialogFooter><Button variant="outline" disabled={a.busy} onClick={()=>setDraft(null)}>取消</Button><Button disabled={a.busy||!str(draft?.name).trim()||!str(draft?.sub_url).trim()} onClick={()=>draft&&void a.run(async()=>{const isNew=!num(draft.id);const saved=rec(await invoke("SaveGroup",draft));setDraft(null);if(isNew){try{const r=rec(await invoke("UpdateSubscription",num(saved.id)));a.setMessage("已添加订阅，导入 "+str(r.imported)+" 个；"+asList(r.errors).join("；"))}catch(e){await refresh();throw Error("订阅已保存，但首次更新失败："+errorText(e))}}},num(draft.id)?"订阅已保存":"")}>{num(draft?.id)?"保存":"添加并更新"}</Button></DialogFooter></DialogContent></Dialog>
 <Dialog open={importOpen} onOpenChange={v=>{if(!a.busy)setImportOpen(v)}}><DialogContent className="sm:max-w-lg"><DialogHeader><DialogTitle>导入节点</DialogTitle><DialogDescription>导入到已有分组，不会自动连接</DialogDescription></DialogHeader><Field name="目标分组"><Choice value={gid} options={list(s.groups).map(g=>({value:str(g.id),label:str(g.name)}))} onChange={setGid}/></Field><Field name="节点链接或配置"><Textarea rows={5} placeholder="粘贴分享链接或配置" value={content} onChange={e=>setContent(e.target.value)}/></Field>{a.error&&<div role="alert" className="text-sm text-destructive">{a.error}</div>}<DialogFooter><Button variant="outline" disabled={a.busy} onClick={()=>setImportOpen(false)}>取消</Button><Button disabled={a.busy||!gid||!content.trim()} onClick={()=>void a.run(async()=>{const r=rec(await invoke("ImportContent",Number(gid),content));const errors=asList(r.errors);a.setMessage("导入 "+asList(r.imported).length+" 个。"+errors.join("；"));if(!errors.length){setContent("");setImportOpen(false)}})}>导入</Button></DialogFooter></DialogContent></Dialog>
 </>
}
function PolicyPage({snapshot,refresh}:Props){
 const confirmAction=useConfirm()
 const p=rec(rec(snapshot).policy),s=rec(snapshot),a=useAction(refresh)
 const [draft,setDraft]=useState<JSONRecord|null>(null),[gid,setGid]=useState(""),[raw,setRaw]=useState(""),[preview,setPreview]=useState<JSONValue|undefined>(),[previewOnly,setPreviewOnly]=useState(false),[showImport,setShowImport]=useState(false)
 const d=draft||p,groups=list(d.groups),group=groups.find(g=>g.id===gid)
 const dirty=draft!==null,stale=dirty&&draft.revision!==p.revision
 const setGroup=(g:JSONRecord)=>setDraft({...clone(d),groups:groups.map(x=>x.id===g.id?g:x)})
 const allTargets=targets({...s,policy:d}).filter(t=>t.value!=="block"&&t.value!=="group:"+gid)
 const refs=group?(asList(group.outbounds).length?asList(group.outbounds):asList(group.members).map(v=>"profile:"+v)):[]
 const setRefs=(v:JSONValue[])=>group&&setGroup({...group,members:[],selected:0,outbounds:v,default_outbound:v.includes(group.default_outbound||("profile:"+group.selected))?(group.default_outbound||("profile:"+group.selected)):""})
 const save=()=>void a.run(async()=>{await invoke("SavePolicy",d);setDraft(null);setPreview(undefined)},"代理覆写已保存")
 return <><Header title="代理组与覆写" extra={<><Button variant="outline" onClick={()=>setShowImport(!showImport)}>导入 JSON</Button><Button variant="outline" disabled={a.busy} onClick={()=>void a.run(async()=>{setRaw(await invoke<string>("ExportGroupJSON",d));setShowImport(true)}, "原生组 JSON 已生成",false)}>原生导出</Button><Download raw={JSON.stringify(d,null,2)} name="veyra-policy.json"/><Button disabled={!dirty||stale||a.busy} onClick={save}>保存覆写</Button></>}/><Notice a={a}/>{stale&&<p role="alert" className="text-destructive text-sm">服务端配置已更新，当前草稿不能覆盖。<Button variant="outline" onClick={()=>setDraft(null)}>丢弃并重载</Button></p>}
 {showImport&&<Box title="JSON 导入 / 导出"><FileJSON onChange={v=>{setRaw(v);setPreview(undefined)}}/><Textarea rows={5} value={raw} spellCheck={false} onChange={e=>{setRaw(e.target.value);setPreview(undefined)}}/><div className="flex flex-wrap gap-2"><Button disabled={a.busy||!raw.trim()} onClick={()=>void a.run(async()=>{try{const candidate=await invoke<JSONRecord>("ImportPolicyJSON",raw);setPreview(candidate);setPreviewOnly(false)}catch(e){setPreview(parseEditorJSON(raw));setPreviewOnly(true);a.setError("只读查看： "+errorText(e))}},"",false)}>解析预览</Button><Download raw={raw} name="proxy-groups.json"/><Button variant="outline" onClick={()=>setShowImport(false)}>收起</Button></div>{preview!==undefined&&<><JsonForm value={preview} readonly onChange={()=>{}}/>{!previewOnly&&<Button onClick={()=>{setDraft(rec(preview));setPreview(undefined);setShowImport(false)}}>载入草稿</Button>}</>}</Box>}
 <div className="grid gap-3 lg:grid-cols-[220px_minmax(0,1fr)]"><Box title="代理组" extra={<Button size="sm" variant="outline" onClick={()=>{const id=Array.from(crypto.getRandomValues(new Uint8Array(16)),x=>x.toString(16).padStart(2,"0")).join("");setDraft({...clone(d),groups:[...groups,{id,name:"新建分组",type:"selector",members:[],outbounds:["proxy","direct"],interrupt_exist_connections:false}]});setGid(id)}}>新增</Button>}>{groups.map(g=><button key={str(g.id)} className={"block w-full rounded-md px-3 py-2 text-left text-sm "+(gid===g.id?"bg-accent":"hover:bg-muted")} onClick={()=>setGid(str(g.id))}>{str(g.name)} <span className="float-right text-xs text-muted-foreground">{str(g.type)}</span></button>)}{!groups.length&&<div className="text-sm text-muted-foreground">尚无自定义组</div>}</Box>
 <Box title={group?str(group.name):"组参数"} extra={group&&<Button size="sm" variant="ghost" onClick={async()=>{if(await confirmAction("删除此组？")){setDraft({...clone(d),groups:groups.filter(g=>g.id!==gid)});setGid("")}}}>删除组</Button>}>{group&&<><div className="grid gap-3 md:grid-cols-2"><TextField r={group} onChange={setGroup} k="name" label="名称"/><TextField r={group} onChange={setGroup} k="tag" label="原生 tag（可选）"/><PickField r={group} onChange={g=>setGroup(g.type==="selector"?{...g,url:"",interval:"",tolerance:null,idle_timeout:""}:{...g,default_outbound:"",selected:0})} k="type" label="类型" options={opts(["selector","urltest"])}/><BoolField r={group} onChange={setGroup} k="interrupt_exist_connections" label="切换时中断旧连接"/></div>
 <Field name="出站顺序">{refs.map((v,i)=><div className="flex items-center gap-1" key={i}><Choice value={str(v)} options={allTargets} onChange={value=>setRefs(refs.map((x,j)=>i===j?value:x))}/><Button size="sm" variant="ghost" onClick={()=>setRefs(move(refs,i,-1))}>↑</Button><Button size="sm" variant="ghost" onClick={()=>setRefs(move(refs,i,1))}>↓</Button><Button size="sm" variant="ghost" onClick={()=>setRefs(refs.filter((_,j)=>i!==j))}>删除</Button></div>)}<Button variant="outline" size="sm" onClick={()=>setRefs([...refs,"proxy"])}>添加出站</Button></Field>
 {group.type==="selector"?<PickField r={{...group,default_outbound:group.default_outbound|| (group.selected?"profile:"+group.selected:"")}} onChange={g=>setGroup({...g,members:[],selected:0,outbounds:refs})} k="default_outbound" label="默认出站" options={[{value:"",label:"首项"},...allTargets.filter(t=>refs.includes(t.value))]}/>:<div className="grid gap-3 md:grid-cols-2"><TextField r={group} onChange={setGroup} k="url" label="测试 URL"/><TextField r={group} onChange={setGroup} k="interval" label="间隔（如 3m）"/><Field name="容差（ms，可选）"><Input type="number" min={0} max={65535} value={str(group.tolerance)} onChange={e=>setGroup({...group,tolerance:e.target.value===""?null:Number(e.target.value)})}/></Field><TextField r={group} onChange={setGroup} k="idle_timeout" label="闲置超时（如 30m）"/></div>}</>}</Box></div>
 <Box title="自定义覆写规则" extra={<Button size="sm" variant="outline" onClick={()=>setDraft({...clone(d),rules:[...list(d.rules),{kind:"domain",value:"",target:"proxy"}]})}>新增规则</Button>}><PickField r={d} onChange={setDraft} k="default_target" label="默认目标" options={[{value:"",label:"沿用路由配置"},...targets({...s,policy:d}).filter(t=>t.value==="proxy"||t.value.startsWith("group:"))]}/>{list(d.rules).map((r,i)=><div className="flex flex-wrap items-center gap-2" key={i}><div className="w-32"><Choice value={str(r.kind)} options={opts(["domain","domain_suffix","ip_cidr","process_name","process_path"])} onChange={v=>setDraft({...clone(d),rules:list(d.rules).map((x,j)=>i===j?{...x,kind:v}:x)})}/></div><div className="min-w-28 flex-1"><Input value={str(r.value)} onChange={e=>setDraft({...clone(d),rules:list(d.rules).map((x,j)=>i===j?{...x,value:e.target.value}:x)})}/></div><div className="w-36"><Choice value={str(r.target)} options={targets({...s,policy:d})} onChange={v=>setDraft({...clone(d),rules:list(d.rules).map((x,j)=>i===j?{...x,target:v}:x)})}/></div><Button size="sm" variant="ghost" onClick={()=>setDraft({...clone(d),rules:move(list(d.rules),i,-1)})}>↑</Button><Button size="sm" variant="ghost" onClick={()=>setDraft({...clone(d),rules:move(list(d.rules),i,1)})}>↓</Button><Button size="sm" variant="ghost" onClick={()=>setDraft({...clone(d),rules:list(d.rules).filter((_,j)=>i!==j)})}>删除</Button></div>)}</Box></>
}
function Connections({snapshot,refresh}:Props){
 const s=rec(snapshot),status=rec(s.status),a=useAction(refresh),[query,setQuery]=useState(""),[group,setGroup]=useState(true),[closed,setClosed]=useState<string[]>([]),[menu,setMenu]=useState<JSONRecord|null>(null),[kind,setKind]=useState(""),[target,setTarget]=useState("proxy"),[native,setNative]=useState<JSONRecord>({})

 const [live,setLive]=useState<JSONRecord[]|null>(null),[liveError,setLiveError]=useState(""),[readVersion,setReadVersion]=useState(0)
 const canRead=snapshot.status_verified===true&&snapshot.visible!==false&&status.running===true&&(!status.core_external||status.core_connection_available===true)
 const coreIdentity=String(status.started_at||0)+":"+str(status.core_type)+":"+str(status.active_profile_id)
 useEffect(()=>{
   let disposed=false,timer=0
   setLive(null);setLiveError("")
   if(!canRead)return
   const read=async()=>{
     try {
       const result=await invoke<unknown>("ListLiveConnections")
       if(disposed)return
       if(result!==null&&!Array.isArray(result))throw Error("连接列表格式无效")
       setLive(list(result));setLiveError("")
     }catch(e){
       if(disposed)return
       setLive(null);setLiveError(errorText(e))
     }finally{if(!disposed)timer=window.setTimeout(()=>void read(),1000)}
   }
   void read()
   return()=>{disposed=true;window.clearTimeout(timer)}
 },[canRead,coreIdentity,readVersion])
 const rows=(canRead&&live?live:[]).filter(c=>[c.host,c.domain,c.destination_ip,c.process_name,c.process_path,c.outbound,c.rule].join(" ").toLowerCase().includes(query.toLowerCase()))
 const app=(c:JSONRecord)=>str(c.process_path||c.process_name||"未知应用")
 const choices=menu?[{value:"process_path",label:"应用路径 · "+str(menu.process_path)},{value:"process_name",label:"应用名称 · "+str(menu.process_name)},{value:"domain",label:"域名 · "+str(menu.domain)},{value:"ip_cidr",label:"地址 · "+str(menu.destination_ip)}].filter(x=>!x.label.endsWith(" · ")):[]
 async function open(c:JSONRecord){setMenu(c);setKind(c.process_path?"process_path":c.process_name?"process_name":c.domain?"domain":"ip_cidr");setTarget("proxy");setNative({});if(status.core_external&&status.core_type==="mihomo"&&status.core_mode==="rule"){await a.run(async()=>{const n=rec(await invoke("NativeRuleTargets"));setNative(n);setTarget(str(asList(n.targets)[0]))},"",false)}}
 const canAssign=!status.core_external||status.core_type==="mihomo"&&status.core_mode==="rule"&&!!native.revision
 function assign(){if(!menu||!canAssign)return;const c=menu;void a.run(async()=>{if(status.core_external){await invoke("AssignNativeRule",{connection_id:c.id,kind,target,revision:native.revision})}else{const p=rec(s.policy),value=str(kind==="domain"?c.domain:kind==="ip_cidr"?c.destination_ip:c[kind]);const cidr=kind==="ip_cidr"?(value.includes(":")?value+"/128":value+"/32"):value;if(!value)throw Error("无有效连接信息");await invoke("SavePolicy",{...p,rules:[{kind,value:cidr,target},...list(p.rules).filter(r=>r.kind!==kind||r.value!==cidr)]})}setMenu(null)},"分流已保存")}
 return <><Header title="连接" extra={<><Input value={query} onChange={e=>setQuery(e.target.value)} placeholder="搜索应用、域名、节点"/><Button variant="outline" size="sm" onClick={()=>setGroup(!group)}>{group?"按应用":"全部连接"}</Button><Button variant="outline" size="sm" disabled={!canRead} onClick={()=>setReadVersion(v=>v+1)}>刷新</Button></>}/><Notice a={a}/>{status.core_external&&!status.core_connection_available?<Box>此内核未提供逐连接 API。</Box>:<><div className="grid grid-cols-3 gap-2">{[["下载",status.download_rate_bps],["上传",status.upload_rate_bps],["活跃",status.active_conns]].map(([label,val])=><Box key={str(label)}><div className="text-xs text-muted-foreground">{str(label)}</div><div className="font-semibold text-lg">{fmt(val)}{label==="活跃"?"":" B/s"}</div></Box>)}</div><Box>{(group?[...new Set(rows.map(app))]:["全部"]).map(key=><div key={key} className="space-y-1">{group&&<Button variant="ghost" className="w-full justify-start" onClick={()=>setClosed(closed.includes(key)?closed.filter(x=>x!==key):[...closed,key])}>{closed.includes(key)?"▸":"▾"} {key} · {rows.filter(c=>app(c)===key).length}</Button>}{(!group||!closed.includes(key))&&rows.filter(c=>!group||app(c)===key).map(c=><div key={str(c.id)} onContextMenu={e=>{e.preventDefault();void open(c)}} className="flex flex-wrap items-center gap-2 rounded-md border p-2 hover:bg-muted/40"><div className="min-w-32 flex-1"><div className="text-sm font-medium break-all">{str(c.host||c.domain||c.destination_ip)}</div><div className="text-xs text-muted-foreground">{str(c.process_name)} · {str(c.network)} · {str(c.rule)}</div></div><Badge variant="outline">{str(c.outbound)}</Badge><span className="text-xs">↓{fmt(c.download_bytes)} ↑{fmt(c.upload_bytes)}</span><Button size="sm" variant="ghost" onClick={()=>void open(c)}>分流</Button><Button variant="outline" size="sm" disabled={a.busy} onClick={()=>void a.run(async()=>{await invoke("CloseConnection",c.id);setReadVersion(v=>v+1)},"已关闭连接")}>关闭</Button></div>)}</div>)}{!rows.length&&<p role={liveError?"alert":undefined} className={liveError?"text-sm text-destructive":"text-sm text-muted-foreground"}>{!snapshot.status_verified?"无法读取核心状态":!status.running?"核心未运行，尚无连接":liveError?"读取实时连接失败："+liveError:!canRead?"连接监控已暂停":live===null?"正在读取实时连接…":query?"没有匹配的连接":"当前没有活跃连接；请确认应用流量实际经过 Veyra。"}</p>}</Box></>}
 {menu&&<Box title="快捷分流" extra={<Button size="sm" variant="ghost" onClick={()=>setMenu(null)}>取消</Button>}><Field name="匹配方式"><Choice value={kind} options={choices} onChange={setKind}/></Field><Field name="目标"><Choice value={target} options={status.core_external?opts(asList(native.targets).map(str)):targets(s)} onChange={setTarget}/></Field>{!canAssign&&<div className="text-xs text-muted-foreground">当前运行模式不支持快捷分流</div>}<Button disabled={a.busy||!canAssign||!choices.some(c=>c.value===kind)||!target} onClick={assign}>保存分流</Button></Box>}</>
}
const routingFields=[
 {key:"domains",label:"完整域名",group:"域名",placeholder:"example.com"},
 {key:"domain_suffixes",label:"域名后缀",group:"域名",placeholder:"example.com"},
 {key:"domain_keywords",label:"域名关键词",group:"域名",placeholder:"example"},
 {key:"domain_regexes",label:"域名正则",group:"域名",placeholder:"正则表达式"},
 {key:"ip_cidrs",label:"IP 地址段（CIDR）",group:"地址",placeholder:"192.168.0.0/16"},
 {key:"rule_sets",label:"规则集",group:"地址",placeholder:"规则集标识"},
 {key:"ports",label:"目标端口",group:"应用与端口",placeholder:"443"},
 {key:"process_names",label:"应用进程名",group:"应用与端口",placeholder:"chrome.exe"},
 {key:"process_paths",label:"应用路径",group:"应用与端口",placeholder:"应用的完整路径"},
]
const targetName=(v:unknown)=>({proxy:"代理",direct:"直连",block:"拒绝"} as Record<string,string>)[str(v)]||str(v)
function routeSummary(v:unknown){
 try {const c=rec(parseEditorJSON(str(v)||"{}"));return routingFields.filter(f=>asList(c[f.key]).some(x=>x!==""&&x!==null)).map(f=>f.label+"："+asList(c[f.key]).filter(x=>x!==""&&x!==null).join("、")).join(" · ")||"无匹配条件"}catch{return "条件格式无法读取"}
}
function Routing({snapshot,refresh}:Props){
 const confirmAction=useConfirm()
 const s=rec(snapshot),a=useAction(refresh),[draft,setDraft]=useState<JSONRecord|null>(null),[conditions,setConditions]=useState<JSONRecord>({}),[selectedFields,setSelectedFields]=useState<string[]>([]),[nextField,setNextField]=useState("domains"),[test,setTest]=useState(""),[result,setResult]=useState<JSONValue>()
 const id=num(rec(s.settings).active_routing_id)
 const create=()=>{setDraft({id:0,routing_profile_id:id,name:"",enabled:true,invert:false,sort_order:list(s.routing_rules).length,action:"proxy"});setConditions({});setSelectedFields([]);setNextField("domains")}
 const available=routingFields.filter(f=>!selectedFields.includes(f.key))
 const submit=()=>draft&&void a.run(async()=>{
  const next={...conditions}
  for(const f of routingFields){if(!selectedFields.includes(f.key)){delete next[f.key];continue}const rows=asList(next[f.key]).map(v=>String(v).trim()).filter(Boolean);if(f.key==="ports"){if(rows.some(v=>!/^\d+$/.test(v)||Number(v)<1||Number(v)>65535))throw Error("端口必须是 1–65535 的整数");next[f.key]=rows.map(Number)}else{next[f.key]=rows}}
  await invoke("SaveRoutingRule",{...draft,conditions_json:JSON.stringify(next)});setDraft(null)
 },"规则已保存")
 return <>
 <Header title="路由规则" extra={<Button onClick={create} disabled={a.busy}><Plus/>新增规则</Button>}/><Notice a={a}/>
 <div className="flex items-center flex-wrap gap-2"><span className="text-sm text-muted-foreground">路由方案</span><div className="min-w-48"><Choice value={String(id)} options={list(s.routing_profiles).map(r=>({value:str(r.id),label:str(r.name)}))} onChange={v=>void a.run(async()=>{await invoke("SelectRouting",Number(v));setDraft(null)},"已切换")}/></div></div>
 <div className="surface overflow-hidden"><div className="grid grid-cols-[minmax(0,1fr)_4.5rem_4.5rem_5.5rem] gap-3 border-b px-4 py-2 text-xs text-muted-foreground"><span>规则与匹配条件</span><span>状态</span><span>目标</span><span className="text-right">操作</span></div>
 {list(s.routing_rules).map(r=><div key={str(r.id)} className="grid grid-cols-[minmax(0,1fr)_4.5rem_4.5rem_5.5rem] gap-3 items-center border-b px-4 py-3 last:border-0"><div className="min-w-0"><div className="font-medium truncate">{str(r.name)}</div><div className="text-xs text-muted-foreground truncate" title={routeSummary(r.conditions_json)}>{routeSummary(r.conditions_json)}</div></div><Badge variant="outline">{r.enabled?"启用":"关闭"}</Badge><Badge variant="secondary">{targetName(r.action)}</Badge><div className="flex justify-end gap-1"><Button variant="ghost" size="icon-sm" title="编辑规则" aria-label={"编辑 "+str(r.name)} onClick={()=>{try{const c=rec(parseEditorJSON(str(r.conditions_json)||"{}"));setConditions(c);setSelectedFields(routingFields.filter(f=>asList(c[f.key]).some(x=>x!==""&&x!==null)).map(f=>f.key));setDraft(clone(r))}catch(e){a.setError(errorText(e))}}}><Pencil/></Button><Button size="icon-sm" variant="ghost" title="删除规则" aria-label={"删除 "+str(r.name)} disabled={a.busy} onClick={async()=>{if(await confirmAction("删除该规则？"))void a.run(()=>invoke("DeleteRoutingRule",r.id),"已删除")}}><Trash2/></Button></div></div>)}
 {!list(s.routing_rules).length&&<div className="text-sm text-muted-foreground p-8 text-center">暂无路由规则</div>}</div>
 <Box title="规则测试"><div className="flex gap-2"><Input value={test} onChange={e=>setTest(e.target.value)} placeholder="域名或 IP"/><Button disabled={a.busy||!test.trim()} onClick={()=>void a.run(async()=>setResult(await invoke<JSONValue>("TestRule",{routing_profile_id:id,target:test})),"",false)}>测试</Button></div>{result!==undefined&&<pre className="whitespace-pre-wrap break-all text-xs">{JSON.stringify(result,null,2)}</pre>}</Box>
 <Dialog open={draft!==null} onOpenChange={v=>{if(!v&&!a.busy)setDraft(null)}}><DialogContent className="sm:max-w-2xl max-h-[88vh] overflow-auto"><DialogHeader><DialogTitle>{num(draft?.id)?"编辑规则":"新增规则"}</DialogTitle><DialogDescription>设置匹配条件及流量去向</DialogDescription></DialogHeader>
 {draft&&<div className="space-y-4"><div className="grid gap-3 sm:grid-cols-2"><TextField r={draft} onChange={setDraft} k="name" label="规则名称"/><PickField r={draft} onChange={setDraft} k="action" label="流量去向" options={targets(s).filter(t=>["proxy","direct","block"].includes(t.value)).map(t=>({...t,label:targetName(t.value)}))}/><TextField r={draft} onChange={setDraft} k="sort_order" label="优先级" type="number"/><div className="flex gap-2"><BoolField r={draft} onChange={setDraft} k="enabled" label="启用规则"/><BoolField r={draft} onChange={setDraft} k="invert" label="反向匹配"/></div></div>
 <div className="border-t pt-3 space-y-3"><h3 className="text-sm font-semibold">匹配条件</h3>
 {["域名","地址","应用与端口"].map(group=><div key={group} className="space-y-2">{routingFields.filter(f=>f.group===group&&selectedFields.includes(f.key)).map(f=><div key={f.key} className="rounded-md border p-2"><div className="flex items-center justify-between"><span className="text-sm font-medium">{f.label}</span><Button variant="ghost" size="icon-sm" aria-label={"移除 "+f.label} onClick={()=>setSelectedFields(prev=>prev.filter(k=>k!==f.key))}><Trash2/></Button></div><Textarea aria-label={f.label} rows={Math.min(4,Math.max(2,asList(conditions[f.key]).length))} value={asList(conditions[f.key]).join("\n")} onChange={e=>setConditions({...conditions,[f.key]:e.target.value.split("\n")})} placeholder={f.placeholder+"（每行一项）"}/></div>)}</div>)}
 {available.length>0&&<div className="flex gap-2"><select className="native-select flex-1" aria-label="新增条件类型" value={available.some(f=>f.key===nextField)?nextField:available[0].key} onChange={e=>setNextField(e.target.value)}>{available.map(f=><option key={f.key} value={f.key}>{f.group} · {f.label}</option>)}</select><Button variant="outline" onClick={()=>{const key=available.some(f=>f.key===nextField)?nextField:available[0].key;setSelectedFields(prev=>[...prev,key])}}><Plus/>添加条件</Button></div>}
 </div></div>}
 {a.error&&<div role="alert" className="text-sm text-destructive">{a.error}</div>}<DialogFooter><Button variant="outline" disabled={a.busy} onClick={()=>setDraft(null)}>取消</Button><Button disabled={a.busy||!str(draft?.name).trim()||!selectedFields.length} onClick={submit}>保存规则</Button></DialogFooter></DialogContent></Dialog>
 </>
}
function Logs({snapshot,refresh}:Props){const s=rec(snapshot),a=useAction(refresh),[q,setQ]=useState(""),[level,setLevel]=useState("");const logs=list(s.logs).filter(l=>(!level||l.level===level)&&[l.message,l.source].join(" ").toLowerCase().includes(q.toLowerCase()));return <><Header title="日志" extra={<Input value={q} onChange={e=>setQ(e.target.value)} placeholder="搜索日志"/>}/><div className="flex flex-wrap gap-2"><div className="w-32"><Choice value={level} options={[{value:"",label:"全部级别"},...opts(["debug","info","warn","error"])]} onChange={setLevel}/></div><Button variant="outline" disabled={a.busy} onClick={()=>void a.run(()=>invoke("RefreshRecentLogs"))}>刷新</Button><Button variant="outline" disabled={a.busy} onClick={()=>void a.run(()=>invoke("ClearLocalLogs"),"已清空本地显示")}>清空显示</Button><Button variant="outline" disabled={a.busy} onClick={()=>void a.run(async()=>{const r=await invoke<unknown>("ExportDiagnostics");a.setMessage(typeof r==="string"?r:"诊断文件："+str(rec(r).path))},"",false)}>导出诊断</Button></div><Notice a={a}/><Box><div className="max-h-[65vh] overflow-auto space-y-1 font-mono text-xs">{logs.map((l,i)=><div key={i} className="flex gap-2 border-b py-1"><span className="shrink-0 text-muted-foreground">{time(l.timestamp)}</span><Badge variant={l.level==="error"?"destructive":"outline"}>{str(l.level)}</Badge><span className="break-all">{str(l.source)} {str(l.message)}</span></div>)}{!logs.length&&"暂无日志"}</div></Box></>}
function FontPicker({settings,onChange}:{settings:JSONRecord;onChange:(v:JSONRecord)=>void}){
 const [families,setFamilies]=useState<string[]>([]),[query,setQuery]=useState(""),[loading,setLoading]=useState(false),[error,setError]=useState("")
 const load=()=>{setLoading(true);setError("");void invoke<string[]>("FontFamilies").then(values=>setFamilies([...new Set(values.filter(v=>typeof v==="string"&&v.trim()))].sort((a,b)=>a.localeCompare(b,"zh-CN")))).catch(e=>setError(errorText(e))).finally(()=>setLoading(false))}
 useEffect(()=>{load()},[])
 const current=settings.ui_font_mode==="custom"?str(settings.ui_font_family):""
 const visible=families.filter(f=>!query.trim()||f.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase()))
 const installed=families.includes(current)
 const options=[{value:"",label:"跟随系统默认"},...(current&&installed&&!visible.includes(current)?[{value:current,label:current}]:[]),...visible.slice(0,150).map(f=>({value:f,label:f}))]
 return <div className="space-y-2 md:col-span-2"><Field name="全局字体"><div className="flex flex-wrap gap-2"><div className="min-w-32 flex-1"><Input value={query} onChange={e=>setQuery(e.target.value)} placeholder="搜索本机已安装字体"/></div><Button variant="outline" size="sm" disabled={loading} onClick={load}>刷新字体</Button></div>
 <Choice disabled={loading} value={current} options={options} onChange={v=>{if(!v)onChange({...settings,ui_font_mode:"system",ui_font_family:""});else if(families.includes(v))onChange({...settings,ui_font_mode:"custom",ui_font_family:v})}}/>
 {loading&&<div className="text-xs text-muted-foreground">正在读取本机字体…</div>}{error&&<div role="alert" className="text-xs text-destructive">字体读取失败：{error}</div>}
 {!loading&&!error&&<div className="text-xs text-muted-foreground">本机 {families.length} 种字体 · 匹配 {visible.length}{visible.length>150?"，请继续搜索":""}</div>}
 {current&&!loading&&!installed&&<div className="text-xs text-destructive">已保存字体当前不可用，选择系统默认或其他已安装字体。</div>}
 </Field><div className="rounded-md border bg-muted/30 p-3" style={{fontFamily:current&&installed?JSON.stringify(current)+", system-ui, sans-serif":"system-ui, sans-serif",fontSize:(Math.max(100,Math.min(150,num(settings.text_scale_percent)||120))/100)+"rem"}}>实时预览 · 风机监测 Aa 123 · <span className="font-semibold">代理连接正常</span></div></div>
}
const accentChoices=[
 {id:"cyan",label:"青色",color:"#52c9db"},{id:"emerald",label:"翠绿",color:"#55ce9e"},{id:"violet",label:"紫色",color:"#b399f5"},{id:"amber",label:"琥珀",color:"#e8b35a"},{id:"rose",label:"玫红",color:"#ec8da6"},{id:"blue",label:"蓝色",color:"#83aaf7"}
]
function lanValidation(d:JSONRecord):string{
 const ip=str(d.lan_listen_addr).split(".")
 if(ip.length!==4||ip.some(x=>!(/^(0|[1-9][0-9]{0,2})$/).test(x)||Number(x)>255))return "请输入本机明确的 IPv4 私网地址。"
 const [a,b]=ip.map(Number)
 if(!(a===10||a===172&&b>=16&&b<=31||a===192&&b===168))return "仅允许 10/8、172.16/12、192.168/16 私网地址。"
 const port=num(d.lan_port)
 if(!Number.isInteger(port)||port<1024||port>65535||port===num(d.mixed_port))return "请输入 1024–65535 且不同于本地混合代理的端口。"
 if(!/^[A-Za-z0-9_-]{1,48}$/.test(str(d.lan_username)))return "用户名需为 1–48 位字母、数字、下划线或连字符。"
 if(!/^[A-Za-z0-9]{20,64}$/.test(str(d.lan_password)))return "密码需为 20–64 位字母或数字，可生成随机密码。"
 return ""
}
function randomLANPassword(){
 const alphabet="ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
 let chars=""
 while(chars.length<32){const bytes=crypto.getRandomValues(new Uint8Array(48));for(const b of bytes){if(b<248&&chars.length<32)chars+=alphabet[b%62]}}
 return chars
}
function Settings({snapshot,refresh}:Props){
 const s=rec(snapshot),status=rec(s.status),current=rec(s.settings),a=useAction(refresh),[draft,setDraft]=useState<JSONRecord|null>(null),d=draft||current
 const confirmAction=useConfirm(),base=useRef<JSONRecord|null>(null),[showLANPassword,setShowLANPassword]=useState(false)
 const set=(r:JSONRecord)=>{if(!base.current)base.current=clone(current);setDraft(r)}
 const text=(k:string,label:string,type?:string)=><TextField key={k} r={d} onChange={set} k={k} label={label} type={type}/>
 const bool=(k:string,label:string)=><BoolField key={k} r={d} onChange={set} k={k} label={label}/>
 const pick=(k:string,label:string,values:string[]) => <PickField r={d} onChange={set} k={k} label={label} options={opts(values)}/>
 const lanLocked=s.status_verified!==true||!!status.running||!!status.tun_enabled||!!status.system_proxy||!!status.tun_state&&status.tun_state!=="off"
 const lanError=lanValidation(d)
 const tray=rec(s.capabilities).tray===true
 const networkKeys=["mixed_listen_addr","mixed_port","allow_lan","lan_listen_addr","lan_port","lan_username","lan_password","tun_stack","ad_block_enabled","ad_block_domains"]
 async function save(){
   await a.run(async()=>{
      const next=clone(current)
      for(const k of Object.keys(d))if(JSON.stringify(d[k])!==JSON.stringify(base.current?.[k])){
       if(JSON.stringify(current[k])!==JSON.stringify(base.current?.[k]))throw Error("设置已在其他页面修改，请取消草稿后重新编辑："+k)
       if(lanLocked&&networkKeys.includes(k))throw Error("请先停止核心并恢复系统路由")
       next[k]=d[k]
      }
      if(next.allow_lan===true){const e=lanValidation(next);if(e)throw Error(e)}
      await invoke("UpdateSettings",next);setDraft(null);base.current=null
   },"设置已保存")
 }
 return <><Header title="设置" extra={<><Button variant="outline" disabled={!draft||a.busy} onClick={()=>{setDraft(null);base.current=null}}>取消草稿</Button><Button disabled={!draft||a.busy||(d.allow_lan===true&&!!lanError)} onClick={()=>void save()}>保存设置</Button></>}/><Notice a={a}/>
 <Tabs defaultValue="appearance"><TabsList className="w-full justify-start"><TabsTrigger value="appearance">外观</TabsTrigger><TabsTrigger value="network">网络</TabsTrigger><TabsTrigger value="general">常规</TabsTrigger><TabsTrigger value="test">订阅与测速</TabsTrigger></TabsList>
 <TabsContent value="appearance"><Box title="应用外观"><div className="grid gap-3 md:grid-cols-2"><PickField r={d} onChange={set} k="theme_mode" label="主题" options={[{value:"system",label:"跟随系统"},{value:"light",label:"浅色"},{value:"dark",label:"深色"}]}/><div className="md:col-span-2"><Field name="界面材质"><div className="material-picker">{[{value:"modern",label:"现代"},{value:"classic",label:"经典"},{value:"glass",label:"磨砂玻璃"},{value:"aurora",label:"极光玻璃"}].map(p=><button key={p.value} type="button" className="material-option" aria-pressed={d.visual_style===p.value} aria-label={p.label} onClick={()=>set({...d,visual_style:p.value})}><span className="material-sample" data-look={p.value} data-mode={d.theme_mode==="dark"||d.theme_mode==="system"&&window.matchMedia("(prefers-color-scheme: dark)").matches?"dark":"light"} aria-hidden="true"><i/><i/></span><span>{p.label}{d.visual_style===p.value&&<span aria-hidden="true">✓</span>}</span></button>)}</div></Field></div>
 <div className="md:col-span-2"><Field name="强调色"><div className="flex flex-wrap gap-2">{accentChoices.map(c=><Button key={c.id} aria-pressed={d.accent_color===c.id} variant={d.accent_color===c.id?"secondary":"outline"} size="sm" onClick={()=>set({...d,accent_color:c.id})}><span className="size-3 rounded-full border border-black/10" style={{backgroundColor:c.color}}/>{c.label}{d.accent_color===c.id?" ✓":""}</Button>)}</div></Field></div>
 <Field name="全局字号比例"><div className="flex items-center gap-2 h-9"><input aria-label="全局字号比例" className="min-w-24 flex-1 accent-primary" type="range" min={100} max={150} step={5} value={num(d.text_scale_percent)||120} onChange={e=>set({...d,text_scale_percent:Number(e.target.value)})}/><span className="w-12 text-sm tabular-nums">{num(d.text_scale_percent)||120}%</span></div></Field>{bool("reduce_motion","减少动画")}<FontPicker settings={d} onChange={set}/>{bool("colorful_logo","彩色图标")}</div></Box></TabsContent>
 <TabsContent value="network" className="space-y-3"><Box title="本地代理与 TUN"><fieldset disabled={lanLocked} className="grid gap-3 md:grid-cols-2">{text("mixed_listen_addr","本地监听地址")}{text("mixed_port","本地端口","number")}{pick("tun_stack","TUN 协议栈",["mixed","gvisor","system"])}</fieldset>{lanLocked&&<p className="text-xs text-muted-foreground">核心运行或路由尚未恢复，网络配置已锁定。</p>}{bool("auto_set_system_proxy","自动设置系统代理")}<Field name="系统代理绕过（每行一项）"><Textarea value={asList(d.system_proxy_bypass).join("\n")} onChange={e=>set({...d,system_proxy_bypass:e.target.value.split("\n")})}/></Field></Box>
 <Box title="局域网代理" extra={<Badge variant={status.allow_lan===true?"default":"outline"}>{status.allow_lan===true?"正在共享":current.allow_lan===true?"已配置 · 核心停止":"未开启"}</Badge>}>
 <div className="flex justify-between items-center gap-3"><div><div className="text-sm font-medium">允许其他局域网设备连接</div><div className="text-xs text-muted-foreground">仅限可信局域网，HTTP Basic/SOCKS5 认证不加密传输。</div></div><Toggle value={d.allow_lan===true} disabled={lanLocked||a.busy||(!d.allow_lan&&!!lanError)} onChange={async v=>{if(v){const err=lanValidation(d);if(err){a.setError(err);return}if(!await confirmAction("开启后，可信局域网内其他设备可使用你的代理。用户名和密码不会被传输层加密，确认启用并在保存后生效？"))return}set({...d,allow_lan:v})}}/></div>
 <fieldset disabled={lanLocked||a.busy} className="grid gap-3 md:grid-cols-2">{text("lan_listen_addr","本机 IPv4 私网地址（如 192.168.1.10）")}{text("lan_port","共享端口","number")}{text("lan_username","认证用户名")}<Field name="认证密码"><div className="flex gap-2"><Input type={showLANPassword?"text":"password"} autoComplete="new-password" value={str(d.lan_password)} onChange={e=>set({...d,lan_password:e.target.value})}/><Button variant="outline" type="button" size="sm" disabled={lanLocked||a.busy} onClick={()=>set({...d,lan_password:randomLANPassword()})}>生成随机密码</Button><Button variant="ghost" type="button" size="sm" onClick={()=>setShowLANPassword(!showLANPassword)}>{showLANPassword?"隐藏":"显示"}</Button></div></Field></fieldset>
 <Button size="sm" variant="outline" disabled={!d.lan_password||a.busy} onClick={()=>void a.run(()=>invoke("CopyText",str(d.lan_password)),"密码已复制到系统剪贴板",false)}>复制认证密码</Button>{lanLocked?<p className="text-xs text-muted-foreground">停止核心并恢复系统路由后可修改共享配置。</p>:lanError&&<p role={d.allow_lan?"alert":undefined} className={d.allow_lan?"text-xs text-destructive":"text-xs text-muted-foreground"}>{lanError}</p>}
 </Box>
 <Box title="自定义域名过滤"><fieldset disabled={lanLocked} className="space-y-2"><div className="flex justify-between items-center text-sm">启用域名拦截<Toggle disabled={lanLocked} value={d.ad_block_enabled===true} onChange={v=>set({...d,ad_block_enabled:v})}/></div><Field name="拦截域名（每行一项）"><Textarea disabled={lanLocked} value={asList(d.ad_block_domains).join("\n")} onChange={e=>set({...d,ad_block_domains:e.target.value.split("\n")})}/></Field></fieldset></Box>
 </TabsContent>
 <TabsContent value="general"><Box title="窗口与日志"><div className="grid gap-3 md:grid-cols-2">{pick("log_level","日志级别",["debug","info","warn","error"])}</div><div className="space-y-2">{[{key:"start_hidden",label:"启动时隐藏"},{key:"disable_tray",label:"禁用托盘"},{key:"minimize_to_tray_on_close",label:"关闭时最小化到托盘"}].map(x=><div className="flex justify-between items-center gap-2 text-sm" key={x.key}>{x.label}<Toggle disabled={!tray} value={tray&&d[x.key]===true} onChange={v=>set({...d,[x.key]:v})}/></div>)}{!tray&&<p className="text-xs text-muted-foreground">此客户端当前未接入系统托盘。</p>}</div></Box></TabsContent>
 <TabsContent value="test"><Box title="订阅与测速"><div className="grid gap-3 md:grid-cols-2">{text("subscription_user_agent","User-Agent")}{text("subscription_timeout_sec","订阅超时（s）","number")}<PickField r={d} onChange={set} k="test_mode" label="测试模式" options={[{value:"url",label:"HTTP URL 测试"},{value:"tcp",label:"TCP 连通性"}]}/>{text("test_url","测试地址")}{text("test_concurrency","测试并发","number")}{text("test_timeout_sec","测试超时（s）","number")}</div></Box></TabsContent>
 </Tabs></>
}
function Backups({snapshot,refresh}:Props){
 const s=rec(snapshot),a=useAction(refresh),[data,setData]=useState<JSONRecord>({}),[pass,setPass]=useState(""),[confirm,setConfirm]=useState(""),[selected,setSelected]=useState(""),[preview,setPreview]=useState<JSONRecord|null>(null),[ack,setAck]=useState(false)
 const load=()=>void a.run(async()=>setData(rec(await invoke("ListBackups"))),"",false)
 useEffect(()=>{load()},[])
 return <><Header title="本地加密备份" extra={<Button variant="outline" onClick={load}>刷新</Button>}/><Notice a={a}/><Box title="创建备份"><p className="text-xs text-muted-foreground">包含节点凭据和配置，使用至少 12 字符的独立密码。</p><div className="grid gap-2 md:grid-cols-2"><Input type="password" autoComplete="new-password" value={pass} onChange={e=>{setPass(e.target.value);setPreview(null)}} placeholder="备份密码"/><Input type="password" autoComplete="new-password" value={confirm} onChange={e=>setConfirm(e.target.value)} placeholder="确认密码"/></div><Button disabled={a.busy||pass.length<12||pass!==confirm} onClick={()=>void a.run(async()=>{await invoke("CreateBackup",pass);setPass("");setConfirm("");setData(rec(await invoke("ListBackups")))},"备份已创建",false)}>创建备份</Button></Box>
 <Box title="备份文件"><div className="text-xs break-all text-muted-foreground">{str(data.directory)}</div>{list(data.items).map(b=><div key={str(b.name)} className="flex items-center gap-2 border-b pb-2"><div className="flex-1 min-w-0 break-all text-sm">{str(b.name)}<div className="text-xs text-muted-foreground">{time(b.modified)} · {fmt(b.size)}B</div></div><Button variant="outline" size="sm" onClick={()=>{setSelected(str(b.name));setPreview(null);setPass("");setAck(false)}}>恢复</Button></div>)}</Box>
 {selected&&<Box title="预览与恢复" extra={<Button variant="ghost" onClick={()=>{setSelected("");setPass("");setPreview(null)}}>取消</Button>}><div className="text-sm break-all">{selected}</div><Input type="password" value={pass} autoComplete="off" placeholder="请输入备份密码" onChange={e=>{setPass(e.target.value);setPreview(null);setAck(false)}}/><Button disabled={a.busy||!pass} onClick={()=>void a.run(async()=>{setPreview(rec(await invoke("PreviewBackup",{name:selected,passphrase:pass})));setAck(false)},"",false)}>预览</Button>{preview&&<><div className="grid grid-cols-2 gap-2">{["current","backup"].map(k=><Box key={k} title={k==="current"?"当前":"备份"}><JsonForm readonly value={rec(preview[k])} onChange={()=>{}}/></Box>)}</div>{!preview.stopped?<Button variant="outline" disabled={a.busy} onClick={()=>void a.run(async()=>{await invoke("StopCore");setPreview(null)},"已请求停止，请重新预览并检查路由状态")}>停止核心</Button>:<div className="flex gap-2 items-center"><Toggle value={ack} onChange={setAck}/>确认替换本地数据（自动创建加密回滚备份）</div>}<Button disabled={a.busy||!ack||!preview.stopped||!!rec(s.status).running} onClick={()=>void a.run(async()=>{const r=rec(await invoke("RestoreBackup",{name:selected,passphrase:pass,backup_digest:preview.backup_digest,state_digest:preview.state_digest}));setSelected("");setPreview(null);setPass("");a.setMessage("已恢复，回滚文件："+str(r.rollback_name))})}>执行恢复</Button></>}</Box>}</>
}
function Cores({snapshot,refresh}:Props){
 const confirmAction=useConfirm()
 const a=useAction(refresh),status=rec(rec(snapshot).status),[kind,setKind]=useState("mihomo"),[catalog,setCatalog]=useState<JSONRecord>({}),[release,setRelease]=useState<JSONRecord>({}),[config,setConfig]=useState(""),[saved,setSaved]=useState(""),[revision,setRevision]=useState(""),[version,setVersion]=useState(""),[visual,setVisual]=useState<JSONValue>(),[script,setScript]=useState("function main(config) { return config; }"),[trusted,setTrusted]=useState(false),[output,setOutput]=useState(""),[showJS,setShowJS]=useState(false),[showGroups,setShowGroups]=useState(false)
 const load=(k:string)=>void a.run(async()=>{const c=rec(await invoke("ManagedCoreCatalog")),cfg=rec(await invoke("NativeCoreConfig",k));setCatalog(c);setConfig(str(cfg.config));setSaved(str(cfg.config));setRevision(str(cfg.revision));setVersion(str(list(c.versions).find(v=>v.kind===k)?.version));setVisual(undefined);setOutput("");setRelease({})},"",false)
 useEffect(()=>{load(kind)},[])
 const req=()=>({kind,version,config,expected_revision:revision})
 return <><Header title="内核管理" extra={<Button variant="outline" disabled={a.busy} onClick={async()=>{if(config===saved||await confirmAction("丢弃未保存草稿？"))load(kind)}}>重新读取</Button>}/><Notice a={a}/><Box title="内核"><div className="text-sm"><Badge variant="outline">内置 sing-box {str(catalog.embedded_version)}</Badge> <Badge>{status.running?str(status.core_type)+" 运行中":"已停止"}</Badge></div><Choice value={kind} options={opts(["mihomo","xray"])} onChange={async v=>{if(config===saved||await confirmAction("丢弃未保存草稿？")){setKind(v);load(v)}}} disabled={a.busy}/><div className="flex gap-2"><Choice value={version} options={list(catalog.versions).filter(v=>v.kind===kind).map(v=>({value:str(v.version),label:str(v.version)}))} onChange={setVersion}/><Button variant="outline" disabled={a.busy} onClick={()=>void a.run(async()=>setRelease(rec(await invoke("CheckCoreRelease",kind))),"",false)}>检查版本</Button></div>{!!release.version&&<div className="flex gap-2 items-center"><span className="text-sm flex-1">{str(release.version)} · {str(release.asset_name)}</span><Button disabled={a.busy} onClick={()=>void a.run(async()=>{const v=rec(await invoke("InstallCore",{kind,version:release.version}));setVersion(str(v.version));setCatalog(rec(await invoke("ManagedCoreCatalog")))},"内核已校验并安装",false)}>下载内核</Button></div>}</Box>
 <Box title="原生配置" extra={<><Button size="sm" variant="outline" disabled={a.busy||!config.trim()} onClick={()=>void a.run(async()=>{const raw=await invoke<string>("NativeJSON",kind,config);setVisual(parseEditorJSON(raw))},"",false)}>参数表单</Button><Button size="sm" variant="outline" onClick={()=>setShowJS(!showJS)}>JS 覆写</Button></>}>
 {visual===undefined?<Textarea rows={12} value={config} spellCheck={false} onChange={e=>{setConfig(e.target.value);setOutput("")}}/>:<><JsonForm value={visual} onChange={setVisual}/><div className="flex gap-2"><Button variant="outline" onClick={()=>{setConfig(JSON.stringify(visual,null,2));setOutput("");setVisual(undefined)}}>写回草稿</Button><Button variant="ghost" onClick={()=>setVisual(undefined)}>取消表单</Button></div></>}
 {kind==="mihomo"&&<><Button variant="outline" disabled={a.busy||visual!==undefined} onClick={()=>setShowGroups(!showGroups)}>代理组可视化</Button>{showGroups&&<MihomoGroups raw={config} onClose={()=>setShowGroups(false)} onApply={v=>{setConfig(v);setShowGroups(false);setOutput("")}}/>}</>}{showJS&&<div className="space-y-2 border p-2 rounded-md"><Textarea rows={5} value={script} onChange={e=>{setScript(e.target.value);setOutput("")}}/><div className="flex items-center gap-2 text-sm"><Toggle value={trusted} onChange={setTrusted}/>仅执行自己编写的可信脚本</div><Button variant="outline" disabled={!trusted||a.busy||visual!==undefined} onClick={()=>void a.run(async()=>setOutput(await invoke<string>("PreviewJS",kind,config,script,trusted)),"",false)}>执行预览</Button>{output&&<><Textarea readOnly value={output} rows={6}/><Button onClick={()=>{setConfig(output);setOutput("");setVisual(undefined)}}>写回待校验配置</Button></>}</div>}
 <div className="flex flex-wrap gap-2"><Button disabled={a.busy||!config.trim()||visual!==undefined||config===saved} onClick={()=>void a.run(async()=>{await invoke("SaveNativeCoreConfig",req());const c=rec(await invoke("NativeCoreConfig",kind));setSaved(str(c.config));setConfig(str(c.config));setRevision(str(c.revision))},"配置已保存")}>校验并保存</Button><Button variant="outline" disabled={a.busy||!version||!saved||config!==saved||visual!==undefined} onClick={()=>void a.run(()=>invoke("StartNativeCore",req()),"内核启动成功")}>启动此内核</Button><Button variant="outline" disabled={a.busy||!status.running} onClick={()=>void a.run(()=>invoke("StopCore"),"已停止")}>停止内核</Button></div></Box></>
}
function Updates({refresh}:Props){
 const a=useAction(refresh),[channel,setChannel]=useState("stable"),[status,setStatus]=useState<JSONRecord>({}),[download,setDownload]=useState<JSONRecord>({}),[progress,setProgress]=useState<JSONRecord>({})
 useEffect(()=>subscribe("veyra:update-progress",v=>setProgress(rec(v))),[])
 const latest=rec(status.latest)
 return <><Header title="应用更新"/><Notice a={a}/><Box title="版本检查"><div className="flex items-center gap-2"><Choice value={channel} options={opts(["stable","test"])} onChange={v=>{setChannel(v);setStatus({});setDownload({});setProgress({})}}/><Button disabled={a.busy} onClick={()=>void a.run(async()=>setStatus(rec(await invoke("CheckAppUpdate",channel))),"",false)}>检查更新</Button></div>{!!status.current_version&&<div className="flex flex-wrap gap-2 text-sm"><Badge variant="outline">{str(status.current_version)}</Badge><span>{str(status.reason)}</span><span>{str(latest.version)}</span></div>}{a.busy&&!!progress.phase&&<div className="text-xs"><progress max={100} value={num(progress.percent)} className="w-full"/>{str(progress.phase)} · {str(progress.percent)}%</div>}{!!status.update_available&&<Button disabled={a.busy} onClick={()=>void a.run(async()=>setDownload(rec(await invoke("DownloadAppUpdate",channel,latest.version))),"下载并校验完成，尚未安装",false)}>下载更新包</Button>}</Box>{!!download.path&&<Box title="已下载"><p className="break-all text-sm">{str(download.path)}</p><p className="text-sm">{str(download.install_instructions)}</p><Button variant="outline" disabled={a.busy} onClick={()=>void a.run(async()=>{const d=rec(await invoke("ResolveAppUpdate",rec(download.release).version));a.setMessage(str(d.path))},"",false)}>定位安装包</Button></Box>}</>
}
function Tools({snapshot,refresh}:Props){
 const s=rec(snapshot),a=useAction(refresh)
 return <><Header title="实用工具"/><Notice a={a}/>
 <Box title="服务可达性检测" extra={<Button size="sm" disabled={a.busy} onClick={()=>void a.run(()=>invoke("CheckServices"),"服务检测完成")}>开始检测</Button>}>
 {list(s.service_results).map(r=><div className="flex items-center gap-2 border-b py-2 last:border-0" key={str(r.name)}><div className="flex-1 min-w-0"><div className="text-sm font-medium">{str(r.name)}</div><div className="text-xs text-muted-foreground break-all">{str(r.detail)}</div></div><Badge variant={r.status==="ok"?"secondary":r.status==="blocked"?"destructive":"outline"}>{str(r.status)}</Badge><span className="text-xs">{num(r.latency_ms)>0?str(r.latency_ms)+" ms":"—"}</span></div>)}
 {!list(s.service_results).length&&<p className="text-sm text-muted-foreground">暂无检测结果</p>}</Box>
 <Box title="WARP 端点测试" extra={<Button size="sm" disabled={a.busy} onClick={()=>void a.run(()=>invoke("ScanWARP"),"端点检测完成")}>开始扫描</Button>}>
 {list(s.warp_results).map(r=><div className="flex gap-2 items-center border-b py-2 last:border-0" key={str(r.endpoint)}><div className="flex-1 text-sm break-all">{str(r.endpoint)}<div className="text-xs text-muted-foreground">{str(r.error)}</div></div><Badge variant={r.reachable?"secondary":"outline"}>{r.reachable?"可达":"不可达"}</Badge><span className="text-xs">{num(r.latency_ms)>0?str(r.latency_ms)+" ms":"—"}</span></div>)}
 {!list(s.warp_results).length&&<p className="text-sm text-muted-foreground">暂无检测结果</p>}</Box></>
}
export function ManagementPage(props:ManagementPageProps){const {page,...p}=props;let node:ReactNode;switch(page){case "subscriptions":node=<Subscriptions {...p}/>;break;case "groups":case "overrides":node=<PolicyPage {...p}/>;break;case "connections":node=<Connections {...p}/>;break;case "rules":node=<Routing {...p}/>;break;case "logs":node=<Logs {...p}/>;break;case "settings":node=<Settings {...p}/>;break;case "backups":node=<Backups {...p}/>;break;case "cores":node=<Cores {...p}/>;break;case "updates":node=<Updates {...p}/>;break;case "tools":node=<Tools {...p}/>;break;default:node=<Box>未识别页面：{page}</Box>;}return <div className="mx-auto min-w-0 max-w-screen-2xl space-y-3 p-1" key={page}><ConfirmProvider>{node}</ConfirmProvider></div>}

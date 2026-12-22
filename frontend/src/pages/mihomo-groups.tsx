import { useState } from "react"
import { useConfirm } from "./management-confirm"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { invoke } from "@/bridge"
import { Choice,Field,JsonForm,move,parseEditorJSON,type JSONValue } from "./management-form"

interface Group {name:string;original_name?:string;fields:Record<string,string>;field_order:string[]}
interface Props {raw:string;onApply:(raw:string)=>void;onClose:()=>void}
function ValueEditor({raw,onChange}:{raw:string;onChange:(raw:string)=>void}){
 let parsed:JSONValue
 try{parsed=parseEditorJSON(raw)}
 catch{return <Field name="精确 JSON（原文保留）"><Textarea value={raw} onChange={e=>onChange(e.target.value)} spellCheck={false}/></Field>}
 return <JsonForm value={parsed} onChange={v=>onChange(JSON.stringify(v))}/>
}
export function MihomoGroups({raw,onApply,onClose}:Props){
 const confirmAction=useConfirm()
 const [groups,setGroups]=useState<Group[]|null>(null),[source,setSource]=useState(raw),[active,setActive]=useState(0),[pending,setPending]=useState(false),[error,setError]=useState(""),[text,setText]=useState(""),[showIO,setShowIO]=useState(false),[field,setField]=useState("")
 const group=groups?.[active]
 const action=async(fn:()=>Promise<void>)=>{if(pending)return;setPending(true);setError("");try{await fn()}catch(e){setError(e instanceof Error?e.message:String(e))}finally{setPending(false)}}
 function change(g:Group){setGroups(groups?.map((x,i)=>i===active?g:x)??[])}
 const keys=group?[...new Set([...(group.field_order??[]),...Object.keys(group.fields)])].filter(k=>Object.hasOwn(group.fields,k)):[]
 return <section className="rounded-lg border p-3 space-y-3">
 <div className="flex items-center justify-between"><h3 className="font-medium">Mihomo 代理组</h3><Button size="sm" variant="ghost" onClick={onClose}>关闭</Button></div>
 {error&&<p role="alert" className="text-sm text-destructive break-all">{error}</p>}
 {groups===null?<Button disabled={pending} onClick={()=>void action(async()=>{setGroups(await invoke<Group[]>("ParseMihomoGroups",raw));setSource(raw)})}>读取原生代理组</Button>:<>
 {raw!==source&&<p className="text-sm text-destructive">原生草稿已修改，请关闭组编辑后重新打开。</p>}
 <div className="flex flex-wrap gap-2"><Button variant="outline" size="sm" onClick={()=>{setGroups([...groups,{name:"新建分组",fields:{type:'"select"',proxies:'["DIRECT"]'},field_order:["type","proxies"]}]);setActive(groups.length)}}>新增组</Button><Button variant="outline" size="sm" disabled={pending} onClick={()=>setShowIO(!showIO)}>JSON 导入 / 导出</Button><Button disabled={pending||raw!==source} size="sm" onClick={()=>void action(async()=>onApply(await invoke<string>("ReplaceMihomoGroups",source,groups)))}>写回配置草稿</Button></div>
 {showIO&&<div className="space-y-2"><Textarea value={text} onChange={e=>setText(e.target.value)} placeholder="粘贴原生 proxy-groups JSON" rows={4}/><div className="flex gap-2"><Button size="sm" disabled={pending} variant="outline" onClick={()=>void action(async()=>{setText(await invoke<string>("OpenJSONFile"))})}>打开文件</Button><Button size="sm" disabled={pending||!text.trim()} onClick={()=>void action(async()=>{const imported=await invoke<Group[]>("ImportMihomoGroupsJSON",text);if(await confirmAction("将导入的分组载入可视化草稿？")){setGroups(imported.map(g=>({...g,original_name:undefined})));setActive(0)}})}>导入预览</Button><Button size="sm" disabled={pending} variant="outline" onClick={()=>void action(async()=>{const json=await invoke<string>("ExportMihomoGroupsJSON",groups);setText(json);await invoke("SaveJSONFile","groups",json)})}>导出文件</Button></div></div>}
 <div className="grid gap-2 md:grid-cols-[180px_minmax(0,1fr)]"><div className="space-y-1">{groups.map((g,i)=><button key={i} className={"w-full text-left rounded-md p-2 text-sm "+(active===i?"bg-accent":"hover:bg-muted")} onClick={()=>setActive(i)}>{g.name}</button>)}</div>
 {group&&<div className="min-w-0 space-y-2"><div className="flex gap-1"><Input value={group.name} onChange={e=>change({...group,name:e.target.value})}/><Button variant="ghost" size="sm" disabled={active===0} onClick={()=>{setGroups(move(groups,active,-1));setActive(active-1)}}>↑</Button><Button variant="ghost" size="sm" disabled={active+1>=groups.length} onClick={()=>{setGroups(move(groups,active,1));setActive(active+1)}}>↓</Button><Button variant="ghost" size="sm" onClick={async()=>{if(await confirmAction("删除该代理组？")){setGroups(groups.filter((_,i)=>i!==active));setActive(Math.max(0,active-1))}}}>删除组</Button></div>
 {keys.map(k=><div key={k} className="border rounded-md p-2 space-y-2"><div className="flex gap-1 items-center"><span className="text-xs font-medium flex-1 break-all">{k}</span><Button variant="ghost" size="sm" onClick={async()=>{if(await confirmAction("删除参数 "+k+"？")){const f={...group.fields};delete f[k];change({...group,fields:f,field_order:keys.filter(x=>x!==k)})}}}>删除</Button></div>{k==="type"?<Choice value={(()=>{try{return String(JSON.parse(group.fields[k]))}catch{return group.fields[k]}})()} options={["select","url-test","fallback","load-balance","relay"].map(value=>({value,label:value}))} onChange={v=>change({...group,fields:{...group.fields,[k]:JSON.stringify(v)}})}/>:<ValueEditor raw={group.fields[k]} onChange={v=>change({...group,fields:{...group.fields,[k]:v}})}/>}</div>)}
 <div className="flex gap-2"><Input value={field} onChange={e=>setField(e.target.value)} placeholder="新增原生字段"/><Button variant="outline" disabled={!field.trim()||field==="name"||Object.hasOwn(group.fields,field)} onClick={()=>{change({...group,fields:{...group.fields,[field]:'""'},field_order:[...keys,field]});setField("")}}>添加</Button></div>
 </div>}</div></>}
 </section>
}

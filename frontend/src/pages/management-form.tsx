import { useState } from "react"
import { useConfirm } from "./management-confirm"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { Select, SelectTrigger, SelectValue, SelectContent, SelectItem } from "@/components/ui/select"

export type JSONValue = null | boolean | number | string | JSONValue[] | { [key:string]:JSONValue }
export type JSONRecord = { [key:string]:JSONValue }

export function asRecord(value: unknown): JSONRecord {
  return value != null && typeof value === "object" && !Array.isArray(value) ? value as JSONRecord : {}
}
export function asList(value: unknown): JSONValue[] { return Array.isArray(value) ? value : [] }
export function asString(value: unknown): string { return typeof value==="string" ? value : value == null ? "" : String(value) }
export function asNumber(value: unknown): number { return typeof value==="number" ? value : 0 }
// Validate duplicates and numeric precision before exposing native content to a
// JavaScript editor. Original data remains in the raw draft if rejected.
export function parseEditorJSON(raw:string): JSONValue {
  const parsed:JSONValue = JSON.parse(raw)
  let at=0
  const whitespace=()=>{while(at<raw.length&&/\s/.test(raw[at]))at++}
  const token=()=>{whitespace();const m=raw.slice(at).match(/^(?:"(?:[^"\\]|\\.)*"|[-]?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|true|false|null)/s);if(!m)throw Error("无效 JSON");at+=m[0].length;return m[0]}
  const canonical=(s:string)=>{
    const m=s.match(/^(-?)(\d+)(?:\.(\d+))?(?:[eE]([+-]?\d+))?$/)
    if(!m)throw Error("数值超出可视化编辑精度")
    let digits=(m[2]+(m[3]||"")).replace(/^0+/,"")
    if(!digits)return "0"
    let exponent=Number(m[4]||"0")-(m[3]||"").length
    while(digits.endsWith("0")){digits=digits.slice(0,-1);exponent++}
    return m[1]+digits+"e"+exponent
  }
  const check=(depth:number)=>{
    if(depth>80)throw Error("JSON 嵌套过深，请保留原始配置")
    whitespace();const c=raw[at]
    if(c==="{"||c==="["){
      at++;whitespace();const close=c==="{"?"}":"]";const seen=new Set<string>()
      if(raw[at]===close){at++;return}
      for(;;){
        if(c==="{"){const key=JSON.parse(token()) as string;if(seen.has(key))throw Error("重复字段："+key);seen.add(key);whitespace();at++}
        check(depth+1);whitespace()
        if(raw[at]===close){at++;break}at++
      }
    }else{
      const t=token()
      if(/^-?\d/.test(t)){const n=Number(t);if(!Number.isFinite(n)||Math.abs(n)>Number.MAX_SAFE_INTEGER||canonical(t)!==canonical(String(n)))throw Error("数值超出可视化编辑精度，请保留原始文件并使用原始配置编辑器。")}
    }
  }
  check(0);return parsed
}
export function Choice({value, onChange, options, disabled = false, label, id, size}: {
  label?: string
  id?: string
  size?: "sm" | "default"
  value: string
  onChange: (value: string) => void
  options: {value: string; label: string; disabled?: boolean}[]
  disabled?: boolean
}) {
  // Prefix actual keys so empty values work in Radix and filtered lists keep their identity.
  const current = options.some((item) => item.value === value)
  return (
    <Select value={"v:" + value} disabled={disabled} onValueChange={(key) => onChange(key.slice(2))}>
      <SelectTrigger id={id} size={size} aria-label={label} className="w-full min-w-0">
        <SelectValue placeholder={value || "请选择"} />
      </SelectTrigger>
      <SelectContent position="popper" align="start" collisionPadding={10} className="max-h-[min(18rem,var(--radix-select-content-available-height))]">
        {!current && <SelectItem disabled value={"v:" + value}>{value || "请选择"}</SelectItem>}
        {options.map((item) => (
          <SelectItem key={item.value} disabled={item.disabled} value={"v:" + item.value}>{item.label}</SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}
export function Toggle({value,onChange,disabled=false,label}:{label?:string,value:boolean,onChange:(v:boolean)=>void,disabled?:boolean}) {
 return <Switch aria-label={label} checked={value} disabled={disabled} onCheckedChange={onChange}/>
}
export function Field({name,children}:{name:string,children:React.ReactNode}) {return <div className="grid min-w-0 gap-1.5"><span className="text-xs font-medium text-muted-foreground">{name}</span>{children}</div>}
export function move<T>(items:T[],index:number,delta:number):T[]{ const other=index+delta; if(other<0||other>=items.length)return items;const next=[...items];[next[index],next[other]]=[next[other],next[index]];return next }
const defaultValue=(t:string):JSONValue=> t==="array"?[]:t==="object"?{}:t==="boolean"?false:t==="number"?0:t==="null"?null:""
const kind=(v:JSONValue)=>v===null?"null":Array.isArray(v)?"array":typeof v
const types=["string","number","boolean","array","object","null"].map(value=>({value,label:value}))
export function JsonForm({value,onChange,readonly=false,depth=0}:{value:JSONValue,onChange:(v:JSONValue)=>void,readonly?:boolean,depth?:number}){
 const confirmAction=useConfirm()
 const [expanded,setExpanded]=useState(depth<2)
 const [newKey,setNewKey]=useState("")
 const [newType,setNewType]=useState("string")
 const [page,setPage]=useState(0)
 if(value===null)return <span className="text-xs text-muted-foreground">null</span>
 if(typeof value==="boolean")return <Toggle value={value} onChange={onChange} disabled={readonly}/>
 if(typeof value==="string")return <Input value={value} readOnly={readonly} onChange={e=>onChange(e.target.value)} autoComplete="off" spellCheck={false}/>
 if(typeof value==="number") return <NumberField value={value} onChange={onChange} readonly={readonly}/>
 const arr=Array.isArray(value)
 const keys=Object.keys(value)
 const size=12
 const p=Math.min(page,Math.max(0,Math.ceil(keys.length/size)-1))
 const child=(k:string)=>arr?value[Number(k)]:value[k]
 const change=(k:string,v:JSONValue)=>{if(arr){const a=[...value];a[Number(k)]=v;onChange(a)}else onChange({...value,[k]:v})}
 const remove=(k:string)=>{if(arr)onChange(value.filter((_,i)=>i!==Number(k)));else{const a={...value};delete a[k];onChange(a)}}
 return <div className="min-w-0 rounded-md border p-2 space-y-2">
   <div className="flex flex-wrap items-center justify-between gap-2"><Button size="sm" variant="ghost" onClick={()=>setExpanded(!expanded)}>{expanded?"▾":"▸"} {arr?"数组":"对象"} · {keys.length}</Button>{expanded&&keys.length>size&&<div className="flex items-center gap-1"><Button size="sm" variant="outline" disabled={p===0} onClick={()=>setPage(p-1)}>上一页</Button><span className="text-xs">{p+1}/{Math.ceil(keys.length/size)}</span><Button size="sm" variant="outline" disabled={(p+1)*size>=keys.length} onClick={()=>setPage(p+1)}>下一页</Button></div>}</div>
   {expanded&&keys.slice(p*size,(p+1)*size).map(k=><div key={k} className="min-w-0 space-y-1.5 border-t pt-2">
     <div className="flex flex-wrap items-center gap-1"><span className="min-w-0 flex-1 break-all text-xs font-medium">{arr?Number(k)+1:k}</span>
      {!readonly&&<><div className="w-24"><Choice value={kind(child(k))} options={types} onChange={async v=>{if(await confirmAction("更换数据类型将清空当前值，继续？"))change(k,defaultValue(v))}}/></div>
      {arr&&<><Button size="sm" variant="ghost" disabled={k==="0"} onClick={()=>onChange(move(value,Number(k),-1))}>↑</Button><Button size="sm" variant="ghost" disabled={Number(k)===value.length-1} onClick={()=>onChange(move(value,Number(k),1))}>↓</Button></>}
      <Button size="sm" variant="ghost" onClick={async()=>{if(await confirmAction("删除该字段？"))remove(k)}}>删除</Button></>}
     </div>
     <JsonForm value={child(k)} onChange={v=>change(k,v)} readonly={readonly} depth={depth+1}/>
   </div>)}
   {expanded&&!readonly&&<div className="flex flex-wrap items-center gap-2">
      {!arr&&<div className="min-w-24 flex-1"><Input placeholder="参数名称" value={newKey} onChange={e=>setNewKey(e.target.value)}/></div>}
      <div className="w-28"><Choice value={newType} options={types} onChange={setNewType}/></div>
      <Button size="sm" variant="outline" disabled={!arr&&(!newKey.trim()||Object.prototype.hasOwnProperty.call(value,newKey))} onClick={()=>{onChange(arr?[...value,defaultValue(newType)]:{...value,[newKey]:defaultValue(newType)});setNewKey("");setPage(Math.floor(keys.length/size));}}>添加</Button>
   </div>}
 </div>
}
function NumberField({value,onChange,readonly}:{value:number,onChange:(v:number)=>void,readonly:boolean}){
 const [draft,setDraft]=useState(String(value))
 return <Input type="text" inputMode="decimal" readOnly={readonly} value={draft} onChange={e=>{setDraft(e.target.value);const n=Number(e.target.value);if(e.target.value.trim()&&Number.isFinite(n)&&Math.abs(n)<=Number.MAX_SAFE_INTEGER)onChange(n)}} onBlur={()=>setDraft(String(value))}/>
}

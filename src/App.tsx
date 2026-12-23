/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */
import React, { useEffect, useRef, useState } from 'react';
import { Activity, ArrowDown, ArrowUp, Check, ChevronDown, ChevronRight, CircleHelp, Code2, Copy, Globe, Layers, Moon, MoreHorizontal, Plus, Power, Search, Server, Settings, Shield, Split, Sun, Terminal, Trash2, Wrench, X, Zap } from 'lucide-react';

type Page = 'profiles' | 'connections' | 'routing' | 'overrides' | 'subscriptions' | 'logs' | 'tools' | 'settings';
type Mode = 'rule' | 'global' | 'direct';
type NodeItem = { id: number; name: string; protocol: string; address: string; group: string; latency: number };
type Rule = { host: string; group: string };
type Connection = { id: string; host: string; protocol: string; network: string; up: string; down: string; duration: string };
const MODES: { id: Mode; label: string }[] = [{id:'rule',label:'规则'},{id:'global',label:'全局'},{id:'direct',label:'直连'}];
const GROUPS = ['主力专线','流媒体','开发服务'];
const DESTINATIONS = [...GROUPS,'直连','拦截'];
const NODES: NodeItem[] = [
  {id:1,name:'香港 IEPL 专线 01',protocol:'VLESS',address:'hk-01.example.com:443',group:'主力专线',latency:38},
  {id:2,name:'日本东京 BGP 02',protocol:'HY2',address:'jp-02.example.com:8443',group:'主力专线',latency:62},
  {id:3,name:'新加坡优化 03',protocol:'TROJAN',address:'sg-03.example.com:443',group:'流媒体',latency:74},
  {id:4,name:'美国硅谷原生 04',protocol:'TUIC',address:'us-04.example.com:443',group:'开发服务',latency:148},
];
const CONNECTIONS: Connection[] = [
  {id:'c1',host:'api.github.com',protocol:'HTTPS',network:'TCP',up:'8.4 KB',down:'142 KB',duration:'00:25'},
  {id:'c2',host:'chatgpt.com',protocol:'HTTPS',network:'TCP',up:'12.1 KB',down:'264 KB',duration:'01:18'},
  {id:'c3',host:'www.youtube.com',protocol:'QUIC',network:'UDP',up:'24 KB',down:'2.8 MB',duration:'02:49'},
  {id:'c4',host:'192.0.2.15',protocol:'HTTPS',network:'TCP',up:'1.2 KB',down:'32 KB',duration:'00:08'},
];
const DEFAULT_RULES: Rule[] = [{host:'api.github.com',group:'开发服务'},{host:'www.youtube.com',group:'流媒体'}];
const DEFAULT_SELECTION: Record<string,number> = {'主力专线':1,'流媒体':3,'开发服务':4};
const ACCENTS = ['#8b5cf6','#0ea5a4','#3b82f6','#16a34a','#d97706','#e11d48'];
const NAV: {id:Page;label:string;icon:React.ElementType}[] = [
  {id:'profiles',label:'代理',icon:Server},{id:'connections',label:'连接',icon:Activity},{id:'routing',label:'规则',icon:Split},{id:'overrides',label:'覆写',icon:Code2},{id:'subscriptions',label:'订阅',icon:Layers},{id:'logs',label:'日志',icon:Terminal},{id:'tools',label:'工具',icon:Wrench},{id:'settings',label:'设置',icon:Settings},
];
const STORAGE_KEY = 'veyra-preview-v2';
type Saved = { mode:Mode; globalGroup:string; selections:Record<string,number>; rules:Rule[]; dark:boolean; accent:number };
const DEFAULTS:Saved = {mode:'rule',globalGroup:GROUPS[0],selections:DEFAULT_SELECTION,rules:DEFAULT_RULES,dark:false,accent:0};
function loadSaved():Saved {
  try {
    const raw = JSON.parse(localStorage.getItem(STORAGE_KEY) || 'null');
    if (!raw || !MODES.some(m=>m.id===raw.mode) || !GROUPS.includes(raw.globalGroup) || !Array.isArray(raw.rules)) return DEFAULTS;
    const rules = validateRules(raw.rules);
    const selections = Object.fromEntries(GROUPS.map(g=>[g,NODES.some(n=>n.id===raw.selections?.[g] && n.group===g)?raw.selections[g]:DEFAULT_SELECTION[g]]));
    return {mode:raw.mode,globalGroup:raw.globalGroup,rules,selections,dark:raw.dark===true,accent:Number.isInteger(raw.accent)&&ACCENTS[raw.accent]?raw.accent:0};
  } catch {return DEFAULTS;}
}
function normalizeHost(input:string):string { return input.trim().toLowerCase().replace(/\.$/,''); }
function validateRules(value:unknown):Rule[] {
  if(!Array.isArray(value)) throw Error('覆写必须是 JSON 数组');
  const seen=new Set<string>();
  return value.map((v,index)=>{
    if(!v || typeof v!=='object' || typeof v.host!=='string' || typeof v.group!=='string' || Object.keys(v).some(k=>!['host','group'].includes(k))) throw Error(`第 ${index+1} 条需要 host 和 group`);
    const host=normalizeHost(v.host);
    if(!host || !/^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/.test(host)) throw Error(`第 ${index+1} 条主机格式无效（仅精确域名或 IPv4）`);
    if(/^\d+(?:\.\d+){3}$/.test(host) && host.split('.').some(n=>Number(n)>255)) throw Error(`第 ${index+1} 条 IP 无效`);
    if(!DESTINATIONS.includes(v.group)) throw Error(`第 ${index+1} 条目标分组不存在`);
    if(seen.has(host)) throw Error(`重复目标：${host}`);
    seen.add(host);
    return {host,group:v.group};
  });
}
function effectiveRoute(host:string, state:Saved) {
  if(state.mode==='direct')return '直连';
  if(state.mode==='global')return state.globalGroup;
  return state.rules.find(r=>r.host===normalizeHost(host))?.group ?? state.globalGroup;
}
function chipClass(group:string) {return group==='直连'?'neutral':group==='拦截'?'red':'accent';}
function Button({children,onClick,kind='secondary',title,disabled=false}:{children:React.ReactNode;onClick?:()=>void;kind?:'secondary'|'primary'|'ghost'|'danger';title?:string;disabled?:boolean}) {
  return <button className={`btn ${kind}`} onClick={onClick} title={title} disabled={disabled}>{children}</button>;
}
function Toggle({label,on,change}:{label:string;on:boolean;change:()=>void}) {
  return <button className={`toggle ${on?'on':''}`} aria-pressed={on} onClick={change}><span>{label}</span><i><b/></i></button>;
}

export default function App(){
  const [saved,setSaved]=useState<Saved>(loadSaved);
  const [page,setPage]=useState<Page>('profiles');
  const [connected,setConnected]=useState(true);
  const [sysProxy,setSysProxy]=useState(true);
  const [tun,setTun]=useState(false);
  const [lan,setLan]=useState(false);
  const [group,setGroup]=useState('全部');
  const [query,setQuery]=useState('');
  const [connectionRows,setConnectionRows]=useState(CONNECTIONS);
  const [menu,setMenu]=useState<{row:Connection;x:number;y:number}|null>(null);
  const [assign,setAssign]=useState<{row:Connection;group:string}|null>(null);
  const [toast,setToast]=useState('');
  const [events,setEvents]=useState<string[]>([]);
  const [draft,setDraft]=useState(()=>JSON.stringify(saved.rules,null,2));
  const [valid,setValid]=useState('');
  const [error,setError]=useState('');
  const [testHost,setTestHost]=useState('api.github.com');
  const [tested,setTested]=useState<string|null>(null);
  const [command,setCommand]=useState(false);
  const [commandQuery,setCommandQuery]=useState('');
  const menuRef=useRef<HTMLDivElement>(null);
  const overrideDirty=draft!==JSON.stringify(saved.rules,null,2);
  const previewRoute=effectiveRoute(tested??testHost,saved);
  const currentNode = NODES.find(n=>n.id===saved.selections[saved.globalGroup]) ?? NODES[0];
  useEffect(()=>{try {localStorage.setItem(STORAGE_KEY,JSON.stringify(saved));}catch{}},[saved]);
  useEffect(()=>{if(!toast)return;const t=setTimeout(()=>setToast(''),2600);return()=>clearTimeout(t);},[toast]);
  useEffect(()=>{
    const onKey=(e:KeyboardEvent)=>{
      if((e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==='k'){e.preventDefault();setCommand(v=>!v);setCommandQuery('');}
      if(e.key==='Escape'){setMenu(null);setAssign(null);setCommand(false);}
    };
    window.addEventListener('keydown',onKey);
    return()=>window.removeEventListener('keydown',onKey);
  },[]);
  useEffect(()=>{
    if(!menu)return;
    const close=(e:MouseEvent)=>{if(!menuRef.current?.contains(e.target as Node))setMenu(null);};
    window.addEventListener('mousedown',close);
    return()=>window.removeEventListener('mousedown',close);
  },[menu]);
  const notify=(s:string)=>{setToast(s);setEvents(e=>[`${new Date().toLocaleTimeString('zh-CN')}  ${s}`,...e].slice(0,60));};
  const navigate=(p:Page)=>{setPage(p);setQuery('');setMenu(null);setCommand(false);};
  const setMode=(mode:Mode)=>{setSaved(s=>({...s,mode})); notify(`已切换为${MODES.find(m=>m.id===mode)?.label}模式（预览）`);};
  const chooseNode=(node:NodeItem)=>{setSaved(s=>({...s,selections:{...s.selections,[node.group]:node.id}}));notify(`${node.group} · ${node.name}`);};
  const applyRules=(rules:Rule[])=>{
    setSaved(s=>({...s,rules}));setDraft(JSON.stringify(rules,null,2));setError('');setValid('');setTested(null);
  };
  const validateDraft=()=>{try{const rules=validateRules(JSON.parse(draft));setError('');setValid(`校验通过 · ${rules.length} 条`);return rules;}catch(e){setValid('');setError(e instanceof Error?e.message:'配置无效');return null;}};
  const saveDraft=()=>{const rules=validateDraft();if(!rules)return;applyRules(rules);notify(`覆写已保存 · ${rules.length} 条（预览）`);};
  const startAssign=(row:Connection)=>{setMenu(null);setAssign({row,group:saved.rules.find(r=>r.host===row.host)?.group??saved.globalGroup});};
  const confirmAssign=()=>{
    if(!assign)return;
    if(overrideDirty){setToast('请先保存或撤销未保存的覆写');return;}
    const host=normalizeHost(assign.row.host);const current=saved.rules.findIndex(r=>r.host===host);
    const rule={host,group:assign.group};
    const rules=current<0?[rule,...saved.rules]:saved.rules.map((r,i)=>i===current?rule:r);
    try{applyRules(validateRules(rules));setAssign(null);notify(`${host} → ${rule.group}（规则模式生效）`);}catch(e){setToast((e as Error).message);}
  };
  const openMenu=(row:Connection,x:number,y:number)=>setMenu({row,x:Math.max(8,Math.min(x,window.innerWidth-244)),y:Math.max(8,Math.min(y,window.innerHeight-205))});
  const disconnect=(row:Connection)=>{setMenu(null);setConnectionRows(prev=>prev.filter(c=>c.id!==row.id));notify(`已移除预览连接 ${row.host}`);};
  const copyHost=async(row:Connection)=>{setMenu(null);try{await navigator.clipboard.writeText(row.host);notify('已复制目标地址');}catch{notify(row.host);}};
  const nodes=NODES.filter(n=>(group==='全部'||n.group===group)&&(!query||`${n.name} ${n.address} ${n.protocol}`.toLowerCase().includes(query.toLowerCase())));
  const rows=(connected?connectionRows:[]).filter(c=>`${c.host} ${effectiveRoute(c.host,saved)}`.toLowerCase().includes(query.toLowerCase()));
  const modeLabel=MODES.find(m=>m.id===saved.mode)?.label;
  const search=<div className="search-input"><Search size={15}/><input aria-label="搜索" placeholder={page==='connections'?'搜索域名 / 出站':'搜索节点 / 地址'} value={query} onChange={e=>setQuery(e.target.value)}/>{query&&<button aria-label="清空搜索" className="icon" onClick={()=>setQuery('')}><X size={13}/></button>}</div>;
  return <div className={`veyra-shell ${saved.dark?'dark-ui':''}`} style={{'--accent':ACCENTS[saved.accent]} as React.CSSProperties}>
    <header className="windowbar">
      <div className="brand"><div className="brandmark">V</div><strong>Velora</strong><span className="version">交互预览</span></div>
      <div className="window-tools"><button className="command-trigger" onClick={()=>{setCommand(true);setCommandQuery('');}}><Search size={15}/> 快捷指令 <kbd>Ctrl K</kbd></button><button className="icon" title="切换主题" aria-label="切换主题" onClick={()=>setSaved(s=>({...s,dark:!s.dark}))}>{saved.dark?<Sun size={16}/>:<Moon size={16}/>}</button></div>
    </header>
    <div className="workbench">
      <aside className="sidebar">
        <div className="side-section">
          <div className="side-label">工作台</div>
          {NAV.map(({id,label,icon:Icon},i)=><button key={id} className={`nav-item ${page===id?'selected':''} ${i===4?'nav-divider':''}`} onClick={()=>navigate(id)}><Icon size={18}/><span>{label}</span>{id==='connections'&&connected&&<small>{connectionRows.length}</small>}{id==='overrides'&&overrideDirty&&<i className="dirty-dot"/>}</button>)}
        </div>
        <div className="side-footer"><div className="footer-state"><i className={`dot ${connected?'green':''}`}/>{connected?'核心运行中':'核心已停止'}</div><div className="footer-flow"><span><ArrowDown size={13}/> {connected?'14.2 MB/s':'0 B/s'}</span><span><ArrowUp size={13}/> {connected?'1.8 MB/s':'0 B/s'}</span></div><span className="muted">127.0.0.1:2080</span></div>
      </aside>
      <div className="content-area">
        <section className="global-bar" aria-label="全局代理控制">
          <div className="core-control"><button aria-label={connected?'停止代理':'启动代理'} title={connected?'停止代理':'启动代理'} className={`power ${connected?'running':''}`} onClick={()=>{setConnected(v=>!v);notify(connected?'预览核心已停止':'预览核心已启动');}}><Power size={21}/></button><div><strong>{connected?'已连接':'未连接'}</strong><small>{connected?(saved.mode==='direct'?'直连':currentNode.name):'点击启动'}</small></div></div>
          <div className="bar-separator"/>
          <div className="mode-control"><span className="control-label">代理模式</span><div className="segmented" role="group" aria-label="代理模式">{MODES.map(m=><button key={m.id} aria-pressed={saved.mode===m.id} className={saved.mode===m.id?'active':''} onClick={()=>setMode(m.id)}>{m.label}</button>)}</div></div>
          <div className="top-switches"><Toggle label="系统代理" on={sysProxy} change={()=>setSysProxy(v=>!v)}/><Toggle label="TUN" on={tun} change={()=>setTun(v=>!v)}/></div>
          <button className="btn ghost toolbar-more" onClick={()=>navigate('settings')} title="更多设置"><MoreHorizontal size={20}/></button>
        </section>
        <main className="page-content">
          {page==='profiles'&&<>
            <div className="page-head"><div className="heading"><h1>代理</h1><span className="subtle-count">{NODES.length} 个节点 · {GROUPS.length} 个分组</span></div><Button onClick={()=>navigate('subscriptions')}><Plus size={15}/> 管理订阅</Button></div>
            <section className="group-grid">
              {GROUPS.map(g=>{const n=NODES.find(n=>n.id===saved.selections[g]);return <button key={g} className={`group-card ${group===g?'focused':''}`} onClick={()=>setGroup(g)}><div className="group-card-top"><Layers size={17}/><strong>{g}</strong>{saved.globalGroup===g&&<span className="chip accent">默认出口</span>}<ChevronRight size={16} className="group-arrow"/></div><div className="group-node"><span className="dot green"/><b>{n?.name??'未选择'}</b></div><div className="group-foot"><span>{NODES.filter(n=>n.group===g).length} 个节点</span><span>{n?.latency??'—'} ms</span></div></button>})}
            </section>
            <div className="split-content">
              <section className="panel table-panel">
                <div className="panel-toolbar"><div className="tabs">{['全部',...GROUPS].map(g=><button key={g} className={g===group?'active':''} onClick={()=>setGroup(g)}>{g}</button>)}</div>{search}</div>
                <div className="table-scroll"><table><thead><tr><th>节点</th><th>协议</th><th>延迟</th><th>操作</th></tr></thead><tbody>{nodes.map(n=>{const active=saved.selections[n.group]===n.id;return <tr key={n.id} className={active?'row-active':''} onDoubleClick={()=>chooseNode(n)}><td><div className="node-name"><i className={`dot ${active?'green':''}`}/><div><b>{n.name}</b><small>{n.address}</small></div></div></td><td><span className="chip neutral">{n.protocol}</span></td><td><span className={n.latency<100?'good':'warn'}>{n.latency} ms</span></td><td><Button kind={active?'ghost':'secondary'} onClick={()=>chooseNode(n)}>{active?<><Check size={14}/> 当前</>:'选择'}</Button></td></tr>})}{!nodes.length&&<tr><td colSpan={4} className="empty">没有匹配的节点</td></tr>}</tbody></table></div>
              </section>
              <aside className="panel inspector"><div className="panel-title"><Globe size={17}/><strong>当前出口</strong><span className="chip accent">{modeLabel}</span></div><div className="inspector-body"><label>默认代理分组</label><select value={saved.globalGroup} onChange={e=>{const g=e.target.value;setSaved(s=>({...s,globalGroup:g}));notify(`默认出口：${g}`);}}>{GROUPS.map(g=><option key={g}>{g}</option>)}</select><div className="selected-node"><span className="dot green"/><div><b>{currentNode.name}</b><small>{currentNode.protocol} · {currentNode.latency} ms</small></div></div><hr/><div className="quick-link"><span><Code2 size={16}/> 自定义覆写</span><Button kind="ghost" onClick={()=>navigate('overrides')}>{saved.rules.length} 条 <ChevronRight size={15}/></Button></div><div className="quick-link"><span><Activity size={16}/> 活跃连接</span><Button kind="ghost" onClick={()=>navigate('connections')}>{connected?connectionRows.length:0} <ChevronRight size={15}/></Button></div></div></aside>
            </div>
          </>}
          {page==='connections'&&<>
            <div className="page-head"><div className="heading"><h1>连接</h1><span className="subtle-count">{rows.length} 条活跃连接</span></div>{search}</div>
            <div className="metrics"><div><ArrowDown size={17}/><small>下载</small><strong>{connected?'14.2 MB/s':'0 B/s'}</strong></div><div><ArrowUp size={17}/><small>上传</small><strong>{connected?'1.8 MB/s':'0 B/s'}</strong></div><div><Activity size={17}/><small>活跃</small><strong>{connected?connectionRows.length:0}</strong></div></div>
            <section className="panel table-panel"><div className="panel-toolbar"><strong>连接列表</strong><span className="muted">右键可快捷分流</span></div><div className="table-scroll"><table><thead><tr><th>目标</th><th>协议</th><th>匹配分组（预览）</th><th>下载 / 上传</th><th>时长</th><th>操作</th></tr></thead><tbody>{rows.map(c=><tr key={c.id} onContextMenu={e=>{e.preventDefault();openMenu(c,e.clientX,e.clientY);}}><td><b>{c.host}</b><small>{c.network}</small></td><td><span className="chip neutral">{c.protocol}</span></td><td><span className={`chip ${chipClass(effectiveRoute(c.host,saved))}`}>{effectiveRoute(c.host,saved)}</span></td><td>{c.down} / {c.up}</td><td>{c.duration}</td><td><button className="icon" aria-label={`${c.host} 的更多操作`} onClick={e=>{const rect=e.currentTarget.getBoundingClientRect();openMenu(c,rect.right-220,rect.bottom+4);}}><MoreHorizontal size={19}/></button></td></tr>)}{!rows.length&&<tr><td colSpan={6} className="empty">暂无活跃连接</td></tr>}</tbody></table></div></section>
          </>}
          {page==='routing'&&<>
            <div className="page-head"><div className="heading"><h1>规则</h1><span className="subtle-count">{saved.rules.length} 条覆写</span></div><Button kind="primary" onClick={()=>navigate('overrides')}><Code2 size={15}/> 编辑覆写</Button></div>
            {saved.mode!=='rule'&&<div className="notice"><CircleHelp size={16}/> 当前为{modeLabel}模式，自定义规则仅在规则模式下参与匹配。<Button kind="ghost" onClick={()=>setMode('rule')}>切换规则模式</Button></div>}
            <section className="panel"><div className="panel-toolbar"><strong>精确目标</strong><span className="muted">从上到下匹配</span></div><div className="table-scroll"><table><thead><tr><th>顺序</th><th>域名 / IP</th><th>出站</th><th>操作</th></tr></thead><tbody>{saved.rules.map((r,i)=><tr key={r.host}><td className="muted">{String(i+1).padStart(2,'0')}</td><td><b>{r.host}</b></td><td><span className={`chip ${chipClass(r.group)}`}>{r.group}</span></td><td><Button kind="ghost" onClick={()=>{if(overrideDirty){notify('请先保存或撤销覆写');return;}applyRules(saved.rules.filter(x=>x.host!==r.host));notify('规则已删除（预览）');}}><Trash2 size={15}/> 删除</Button></td></tr>)}{!saved.rules.length&&<tr><td colSpan={4} className="empty">暂无自定义规则</td></tr>}</tbody></table></div><div className="rule-final"><span>默认出站</span><strong>{saved.globalGroup}</strong></div></section>
            <section className="panel tester"><div className="panel-title"><Zap size={17}/><strong>匹配测试</strong></div><div className="test-row"><input value={testHost} onChange={e=>{setTestHost(e.target.value);setTested(null);}} placeholder="输入目标域名 / IP"/><Button kind="primary" onClick={()=>{if(testHost.trim())setTested(normalizeHost(testHost));}}>测试</Button></div>{tested&&<div className="rule-final"><span>{tested} · {modeLabel}</span><span className={`chip ${chipClass(previewRoute)}`}>{previewRoute}</span></div>}</section>
          </>}
          {page==='overrides'&&<>
            <div className="page-head"><div className="heading"><h1>自定义覆写</h1><span className={`chip ${overrideDirty?'amber':'neutral'}`}>{overrideDirty?'未保存':'已保存'}</span></div><div className="button-row"><Button onClick={()=>{setDraft(JSON.stringify(saved.rules,null,2));setError('');setValid('');}}>撤销修改</Button><Button onClick={validateDraft}><Shield size={15}/> 校验</Button><Button kind="primary" onClick={saveDraft} disabled={!overrideDirty}><Check size={15}/> 保存覆写</Button></div></div>
            <div className="editor-grid"><section className="panel editor"><div className="panel-toolbar"><strong><Code2 size={16}/> override.json</strong><span className="muted">JSON · 精确域名 / IPv4</span></div><div className="code-wrap"><div className="line-count" aria-hidden="true">{draft.split('\n').map((_,i)=><div key={i}>{i+1}</div>)}</div><textarea aria-label="覆写 JSON" spellCheck={false} value={draft} onChange={e=>{setDraft(e.target.value);setValid('');setError('');}} onScroll={e=>{const count=e.currentTarget.previousElementSibling as HTMLElement|null;if(count)count.scrollTop=e.currentTarget.scrollTop;}} /></div><div role="status" className={`editor-status ${error?'invalid':''}`}>{error||valid||'保存后更新预览规则；不会修改本机 sing-box 配置'}</div></section><aside className="panel inspector"><div className="panel-title"><Layers size={17}/><strong>可用出站</strong></div><div className="inspector-body">{DESTINATIONS.map(g=><button key={g} className="copy-row" onClick={()=>{navigator.clipboard?.writeText(g).then(()=>notify('已复制 '+g)).catch(()=>notify(g));}}><span className={`dot ${GROUPS.includes(g)?'green':''}`}/>{g}<Copy size={13}/></button>)}<hr/><div className="hint-title">应用范围</div><span className="muted">规则模式 · 新连接按保存的规则匹配。</span><Button onClick={()=>navigate('routing')}>查看规则 <ChevronRight size={15}/></Button></div></aside></div>
          </>}
          {page==='subscriptions'&&<><div className="page-head"><div className="heading"><h1>订阅</h1><span className="subtle-count">{GROUPS.length} 个分组</span></div></div><section className="panel"><table><thead><tr><th>分组</th><th>节点</th><th>当前节点</th><th>操作</th></tr></thead><tbody>{GROUPS.map(g=><tr key={g}><td><b>{g}</b></td><td>{NODES.filter(n=>n.group===g).length}</td><td>{NODES.find(n=>n.id===saved.selections[g])?.name}</td><td><Button onClick={()=>{setGroup(g);navigate('profiles');}}>查看节点</Button></td></tr>)}</tbody></table><div className="rule-final muted">真实订阅拉取与导入由原生客户端处理。</div></section></>}
          {page==='logs'&&<><div className="page-head"><h1>日志</h1><Button onClick={()=>setEvents([])}>清空预览日志</Button></div><section className="panel log-panel">{events.length?events.map((e,i)=><div key={i}>{e}</div>):<div className="empty">暂无操作记录</div>}</section></>}
          {page==='tools'&&<><div className="page-head"><h1>工具</h1></div><section className="panel inspector"><div className="panel-title"><Zap size={17}/><strong>规则匹配测试</strong></div><div className="inspector-body"><Button kind="primary" onClick={()=>navigate('routing')}>打开测试器 <ChevronRight size={15}/></Button><span className="muted">网络诊断请使用原生客户端。</span></div></section></>}
          {page==='settings'&&<><div className="page-head"><h1>设置</h1></div><section className="panel settings-panel"><div className="panel-title"><Settings size={17}/><strong>连接设置</strong></div><div className="settings-row"><span>系统代理</span><Toggle label="系统代理" on={sysProxy} change={()=>setSysProxy(v=>!v)}/></div><div className="settings-row"><span>TUN</span><Toggle label="TUN" on={tun} change={()=>setTun(v=>!v)}/></div><div className="settings-row"><span>局域网共享</span><Toggle label="局域网共享" on={lan} change={()=>setLan(v=>!v)}/></div><div className="settings-row"><span>外观</span><Button onClick={()=>setSaved(s=>({...s,dark:!s.dark}))}>{saved.dark?'深色':'浅色'}</Button></div><div className="settings-row"><span>强调色</span><div className="swatches">{ACCENTS.map((a,i)=><button key={a} title={a} aria-label={`主题色 ${i+1}`} aria-pressed={saved.accent===i} style={{background:a}} onClick={()=>setSaved(s=>({...s,accent:i}))}>{saved.accent===i&&<Check size={15}/>}</button>)}</div></div></section></>}
        </main>
        <footer className="statusbar"><span><i className={`dot ${connected?'green':''}`}/> {connected?'预览核心在线':'预览核心离线'}</span><span>{modeLabel}模式 · {saved.mode==='direct'?'直连':saved.globalGroup}</span><span className="status-right">示例数据 · 不影响系统网络</span></footer>
      </div>
    </div>
    {menu&&<div ref={menuRef} className="context-menu" role="menu" style={{left:menu.x,top:menu.y}}><div className="menu-label">{menu.row.host}</div><button role="menuitem" onClick={()=>startAssign(menu.row)}><Split size={16}/> 添加 / 修改分流规则 <ChevronRight size={14}/></button><button role="menuitem" onClick={()=>copyHost(menu.row)}><Copy size={16}/> 复制目标</button><button role="menuitem" className="danger-text" onClick={()=>disconnect(menu.row)}><X size={16}/> 断开预览连接</button></div>}
    {assign&&<div className="overlay" onClick={()=>setAssign(null)}><section className="dialog panel" role="dialog" aria-modal="true" aria-label="分配代理分组" onClick={e=>e.stopPropagation()}><div className="dialog-head"><h2>添加分流规则</h2><button className="icon" aria-label="关闭" onClick={()=>setAssign(null)}><X size={19}/></button></div><div className="dialog-body"><label>精确匹配目标</label><div className="target-box">{assign.row.host}</div><label>选择出站</label><div className="destinations">{DESTINATIONS.map(g=><button key={g} className={assign.group===g?'current':''} onClick={()=>setAssign(a=>a?{...a,group:g}:null)}><span>{g}</span>{assign.group===g&&<Check size={16}/>}</button>)}</div>{saved.mode!=='rule'&&<div className="notice">当前为{modeLabel}模式，规则模式下才会生效。</div>}{overrideDirty&&<div className="notice">覆写编辑器有未保存内容，请先处理。</div>}</div><div className="dialog-footer"><Button onClick={()=>setAssign(null)}>取消</Button><Button kind="primary" onClick={confirmAssign} disabled={overrideDirty}>保存规则</Button></div></section></div>}
    {command&&<div className="overlay" onClick={()=>setCommand(false)}><section className="dialog panel command-dialog" role="dialog" aria-modal="true" aria-label="快捷指令" onClick={e=>e.stopPropagation()}><div className="search-input"><Search size={17}/><input autoFocus placeholder="搜索页面或模式" value={commandQuery} onChange={e=>setCommandQuery(e.target.value)}/><button className="icon" aria-label="关闭" onClick={()=>setCommand(false)}><X size={18}/></button></div>{NAV.filter(n=>n.label.includes(commandQuery)).map(({id,label,icon:Icon})=><button key={id} className="command-option" onClick={()=>navigate(id)}><Icon size={17}/> {label}<ChevronRight size={15}/></button>)}{MODES.filter(m=>m.label.includes(commandQuery)).map(m=><button key={m.id} className="command-option" onClick={()=>{setMode(m.id);setCommand(false);}}><Split size={17}/> 切换{m.label}模式<ChevronRight size={15}/></button>)}</section></div>}
    {toast&&<div role="status" className="toast"><Check size={16}/>{toast}<button className="icon" aria-label="关闭提示" onClick={()=>setToast('')}><X size={14}/></button></div>}
  </div>;
}

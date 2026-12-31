import {expect,test,type Page,type Locator} from "@playwright/test"
import type {Snapshot} from "../src/bridge"

// ONLY Playwright injects this fixture. The production bundle must use the
// Wails host bridge and never contain demo state or fallback mock traffic.
function fixture(theme="dark",style="modern",scale=100,running=true):Snapshot {
 return {
  app_version:"test-visual-fixture",status_verified:true,status_error:"",capabilities:{tray:true,auto_start:false,default_tun_name:"velora-tun"},
  status:{running,active_profile_id:1,active_name:running?"香港 · 测试节点":"",active_protocol:running?"vless":"",active_address:"192.0.2.10:443",active_latency_ms:38,
   active_routing_id:1,routing_name:"规则模式",system_proxy:false,tun_enabled:false,tun_state:"off",kill_switch:false,allow_lan:false,mixed_port:2080,core_type:"sing-box",core_version:"v1.14.11",core_external:false,
   core_mode:"rule",core_modes_available:true,core_stats_available:true,core_connection_available:true,started_at:running?Math.floor(Date.now()/1000)-1750:0,upload_bytes:234567,download_bytes:34567890,upload_rate_bps:16530,download_rate_bps:920431,active_conns:4},
  settings:{mixed_listen_addr:"127.0.0.1",mixed_port:2080,allow_lan:false,lan_listen_addr:"",lan_port:2081,lan_username:"velora",lan_password:"",
   theme_mode:theme,visual_style:style,reduce_motion:false,accent_color:"cyan",text_scale_percent:scale,ui_font_mode:"system",ui_font_family:"",colorful_logo:true,expert_mode:false,
   subscription_user_agent:"Velora/CI",subscription_timeout_sec:12,test_mode:"url",test_url:"https://example.invalid/generate_204",test_concurrency:8,test_timeout_sec:7,
   log_level:"info",active_group_id:1,active_profile_id:1,active_routing_id:1,system_proxy_bypass:[],auto_set_system_proxy:false,start_hidden:false,disable_tray:false,skip_delete_confirm:false,minimize_to_tray_on_close:true,tun_stack:"mixed",tun_interface_name:"velora-tun",dns_leak_protect:false,strict_route:false,ad_block_enabled:false,ad_block_domains:[],tls_fragment_enabled:false,tls_fragment_range:""},
  policy:{revision:1,groups:[],rules:[]},
  groups:[{id:1,name:"默认分组",type:"basic",sort_order:0,sub_url:"",sub_auto_update_min:0,sub_use_proxy:false,sub_userinfo_raw:"",sub_last_updated_at:0,created_at:0,updated_at:0}],
  profiles:[
    {id:1,group_id:1,name:"香港 · 测试节点",protocol:"vless",core_type:"sing-box",address:"192.0.2.10",port:443,config_json:"{}",latency_ms:38,speed_dl_bps:0,speed_ul_bps:0,country_code:"HK",sort_order:0,created_at:0,updated_at:0},
    {id:2,group_id:1,name:"东京 · 测试节点",protocol:"hy2",core_type:"sing-box",address:"192.0.2.11",port:443,config_json:"{}",latency_ms:72,speed_dl_bps:0,speed_ul_bps:0,country_code:"JP",sort_order:1,created_at:0,updated_at:0}
  ],
  routing_profiles:[
    {id:1,name:"绕过中国大陆",is_preset:true,preset_source_url:"",final_outbound:"proxy",dns_config_json:"{}",created_at:0,updated_at:0},
    {id:2,name:"全局代理",is_preset:true,preset_source_url:"",final_outbound:"proxy",dns_config_json:"{}",created_at:0,updated_at:0},
    {id:3,name:"直连模式",is_preset:true,preset_source_url:"",final_outbound:"direct",dns_config_json:"{}",created_at:0,updated_at:0}
  ],
  routing_rules:[],connections:[],warp_results:[],service_results:[],logs:[],visible:true,last_error:""
 }
}
async function setup(page:Page,state:Snapshot){
 await page.addInitScript((initial)=>{
  const qa={snapshot:initial,calls:[] as Array<{method:string;args:unknown[]}>,rejectTUN:false,maximized:false,rejectConnections:false}
  const listeners=new Map<string,Set<(...args:unknown[])=>void>>()
  const emit=()=>{for(const f of listeners.get("veyra:state")??[])f(qa.snapshot)}
  const clone=()=>JSON.parse(JSON.stringify(qa.snapshot))
  let resumeProxy=false
  const record=(method:string,args:unknown[])=>qa.calls.push({method,args})
  const bridge:Record<string,(...args:any[])=>Promise<any>>={
   SetFavorite:async(id:number,on:boolean)=>{record("SetFavorite",[id,on]);const ids=new Set(qa.snapshot.settings.favorite_ids);if(on)ids.add(id);else ids.delete(id);qa.snapshot.settings.favorite_ids=[...ids];emit()},
   SetAutoStart:async(on:boolean)=>{record("SetAutoStart",[on]);qa.snapshot.capabilities.auto_start=on;emit()},
   RestartForTUN:async(action:string,id:number)=>{record("RestartForTUN",[action,id]);if(qa.rejectTUN)throw Error("已取消管理员授权，当前连接未更改")},
   Snapshot:async()=>clone(),RefreshAll:async()=>clone(),
   PingOne:async(id:number)=>{record("PingOne",[id]);await new Promise(r=>setTimeout(r,id===1?100:400));return id===1?{profile_id:id,latency_ms:42}:{profile_id:id,latency_ms:0,error:"TLS 握手或证书校验失败"}},SetVisible:async()=>undefined,CloseWindow:async()=>{record("CloseWindow",[])},
   ListLiveConnections:async()=>{record("ListLiveConnections",[]);if(qa.rejectConnections)throw Error("测试：连接接口失效");return JSON.parse(JSON.stringify(qa.snapshot.connections))},
   FontFamilies:async()=>{record("FontFamilies",[]);return ["Arial","Segoe UI","思源黑体 SC"]},
   SetProxyMode:async(req:{system_proxy?:boolean;tun_enabled?:boolean;tun_on_connect?:boolean})=>{
    record("SetProxyMode",[req]);
    if(req.tun_enabled && qa.rejectTUN)throw Error("测试：TUN 权限不足");
    if(req.system_proxy!==undefined){qa.snapshot.status.system_proxy=req.system_proxy;resumeProxy=false}
    if(req.tun_on_connect!==undefined)qa.snapshot.status.tun_on_connect=req.tun_on_connect
    if(req.tun_enabled!==undefined){
     if(qa.snapshot.status.windows_tun_access){
      if(req.tun_enabled){resumeProxy=qa.snapshot.status.system_proxy;qa.snapshot.status.system_proxy=false}
      else if(resumeProxy){qa.snapshot.status.system_proxy=true;resumeProxy=false}
     }
     if(qa.snapshot.status.tun_state!=="restore_failed")qa.snapshot.status.tun_on_connect=req.tun_enabled
     qa.snapshot.status.tun_enabled=req.tun_enabled
     qa.snapshot.status.tun_state=req.tun_enabled?"active":"off"
    }
    emit();return qa.snapshot.status
   },
   SelectRouting:async(id:number)=>{record("SelectRouting",[id]);const p=qa.snapshot.routing_profiles.find(v=>v.id===id);if(p){qa.snapshot.settings.active_routing_id=id;qa.snapshot.status.active_routing_id=id;qa.snapshot.status.routing_name=p.name;qa.snapshot.status.core_mode=id===3?"direct":id===2?"global":"rule"}emit();return qa.snapshot.status},
   ToggleConnection:async()=>{record("ToggleConnection",[]);qa.snapshot.status.running=!qa.snapshot.status.running;emit();return {running:qa.snapshot.status.running}},
   StartProfile:async(id:number)=>{
    record("StartProfile",[id])
    const s=qa.snapshot.status
    if(!s.running && s.tun_on_connect){
     if(qa.rejectTUN)throw Error("测试：TUN 连接失败")
     s.tun_enabled=true
     s.tun_state="active"
    }
    if(!s.running){
     resumeProxy=!!s.windows_tun_access&&s.tun_enabled&&qa.snapshot.settings.auto_set_system_proxy
     s.system_proxy=qa.snapshot.settings.auto_set_system_proxy&&!resumeProxy
    }
    s.running=true
    s.active_profile_id=id
    const p=qa.snapshot.profiles.find(p=>p.id===id)
    s.active_name=p?.name||""
    s.active_protocol=p?.protocol||""
    emit();return s
   },
   CheckConnection:async()=>{record("CheckConnection",[]);qa.snapshot.status.connectivity_state="verified";qa.snapshot.status.connectivity_latency_ms=42;emit();return qa.snapshot.status},
   StopCore:async()=>{record("StopCore",[]);qa.snapshot.status.running=false;qa.snapshot.status.tun_enabled=false;qa.snapshot.status.tun_state="off";qa.snapshot.status.system_proxy=false;emit()},
   UpdateSettings:async(next:any)=>{record("UpdateSettings",[next]);qa.snapshot.settings=next;emit()},
   SavePolicy:async(p:any)=>{record("SavePolicy",[p]);qa.snapshot.policy={...p,revision:p.revision+1};emit();return qa.snapshot.policy},
   AssignConnectionRule:async(req:any)=>{record("AssignConnectionRule",[req]);emit()},
   NativeRuleTargets:async()=>({revision:"r1",targets:["DIRECT","Movies","Office"],groups:["Movies","Office"]}),
   AssignNativeRule:async(req:any)=>{record("AssignNativeRule",[req]);emit()},
   ManagedCoreCatalog:async()=>({embedded_version:"test",versions:[]}),
   NativeCoreConfig:async()=>({config:'{"proxies":[{"name":"fixture","type":"direct"}]}',revision:"v1"}),
   BuiltinMihomoScript:async()=>"function main(config){config.rules=['MATCH,DIRECT'];return config}",
   PreviewJS:async(...args:unknown[])=>{record("PreviewJS",args);return '{"rules":["MATCH,DIRECT"]}'},
   DismissError:async()=>{},
  }
  Object.assign(window,{go:{reactshell:{Bridge:bridge}},runtime:{WindowMinimise:()=>record("WindowMinimise",[]),WindowToggleMaximise:()=>{qa.maximized=!qa.maximized;record("WindowToggleMaximise",[])},WindowIsMaximised:async()=>qa.maximized,EventsOn:(name:string,fn:(...args:unknown[])=>void)=>{if(!listeners.has(name))listeners.set(name,new Set());listeners.get(name)!.add(fn);return()=>listeners.get(name)?.delete(fn)},EventsOff:(name:string)=>listeners.delete(name)},__veyraQA:qa})
 },state)
 await page.goto("/")
}
async function inViewport(locator:Locator,page:Page){
 await expect(locator).toBeVisible()
 const b=await locator.boundingBox()
 expect(b,"control is laid out").not.toBeNull()
 const size=page.viewportSize()!
 expect(b!.x).toBeGreaterThanOrEqual(0)
 expect(b!.y).toBeGreaterThanOrEqual(0)
 expect(b!.x+b!.width).toBeLessThanOrEqual(size.width+1)
 expect(b!.y+b!.height).toBeLessThanOrEqual(size.height+1)
}
test("workbench mode controls visible at normal size and minimum max-font size",async({page},info)=>{
 await page.setViewportSize({width:960,height:640})
 await setup(page,fixture("dark","modern",150,false))
 for(const name of ["规则","全局","直连"])await inViewport(page.getByRole("button",{name,exact:true}).first(),page)
 const tun=page.getByRole("switch",{name:"TUN 模式"}).first()
 const sys=page.getByRole("switch",{name:"系统代理"}).first()
 await inViewport(tun,page);await inViewport(sys,page)
 await expect(tun).toBeEnabled()
 await expect(tun).not.toBeChecked()
 await expect(sys).toBeDisabled()
 await inViewport(page.getByRole("article").filter({hasText:"香港 · 测试节点"}).getByRole("button",{name:"立即连接",exact:true}),page)
 await page.screenshot({path:info.outputPath("minimum-window-150pct.png"),animations:"disabled",fullPage:false})
})
test("current node stays separate from a selection and can be located without reconnecting",async({page},info)=>{
 const state=fixture("dark","aurora")
 state.status.tun_enabled=true
 state.status.tun_state="active"
 state.settings.tun_fake_ip=true
 state.status.connectivity_state="verified"
 state.status.connectivity_latency_ms=42
 await setup(page,state)
 const header=page.getByLabel("网络控制台")
 await expect(header).toContainText("TUN 已接管")
 await expect(header).toContainText("Fake-IP")
 await expect(header).toContainText("检测目标可达 · 42 ms")
 await expect(page.locator(".traffic-strip, .spark")).toHaveCount(0)
 await expect(page.getByText(/下行速率|上行速率|实时吞吐|[KMG]?B\/s/)).toHaveCount(0)
 await page.screenshot({path:info.outputPath("workbench-connected.png"),animations:"disabled"})
 await page.getByRole("button",{name:"选择 东京 · 测试节点"}).click()
 await expect(header.locator("strong")).toHaveText("香港 · 测试节点")
 await expect(header.getByRole("button",{name:"切换到 东京 · 测试节点"})).toBeVisible()
 await page.getByRole("textbox",{name:"搜索节点"}).fill("东京")
 await expect(page.locator(".active-node")).toHaveCount(0)
 await page.getByRole("button",{name:"定位当前节点"}).click()
 await expect(page.locator(".active-node .row-radio")).toBeFocused()
 await expect(page.locator(".active-node .row-radio")).toHaveAttribute("aria-pressed","true")
 await expect(page.getByRole("textbox",{name:"搜索节点"})).toHaveValue("")
 expect(await page.evaluate(()=>(window as any).__veyraQA.calls)).toEqual([])
 await page.getByRole("button",{name:"选择 东京 · 测试节点"}).click()
 await header.getByRole("button",{name:"切换到 东京 · 测试节点"}).click()
 await expect(header.locator("strong")).toHaveText("东京 · 测试节点")
 expect(await page.evaluate(()=>(window as any).__veyraQA.calls)).toEqual([{method:"StartProfile",args:[2]}])
})

test("TUN preselection waits for connect and is remembered across disconnects",async({page},info)=>{
 const state=fixture("light","modern",100,false)
 state.status.windows_tun_access="admin"
 state.settings.auto_set_system_proxy=true
 await setup(page,state)
 const tun=page.getByRole("switch",{name:"TUN 模式"})
 const proxy=page.getByRole("switch",{name:"系统代理"})
 const connect=page.locator(".connect-button")
 const calls=()=>page.evaluate(()=>(window as any).__veyraQA.calls)
 await tun.click()
 await page.getByRole("button",{name:"取消",exact:true}).click()
 await expect(tun).not.toBeChecked()
 expect(await calls()).toEqual([])
 await tun.click()
 await page.getByRole("button",{name:"确认预选"}).click()
 await expect(tun).toBeChecked()
 await expect(tun).toHaveAccessibleDescription("已预选 · 连接时启用")
 await expect(page.getByText("未连接",{exact:true})).toBeVisible()
 await expect(proxy).not.toBeChecked()
 expect(await calls()).toEqual([{method:"SetProxyMode",args:[{tun_on_connect:true}]}])
 await page.screenshot({path:info.outputPath("tun-preselected.png")})
 await connect.click()
 await expect(tun).toHaveAccessibleDescription(/已接管/)
 await expect(proxy).not.toBeChecked()
 await connect.click()
 await expect(tun).toHaveAccessibleDescription(/已预选/)
 await expect(proxy).not.toBeChecked()
 await page.getByRole("button",{name:"选择 东京 · 测试节点"}).dblclick()
 await expect(tun).toHaveAccessibleDescription(/已接管/)
 expect((await calls()).map((c:any)=>[c.method,...c.args])).toEqual([
   ["SetProxyMode",{tun_on_connect:true}],["StartProfile",1],["StopCore"],["StartProfile",2]
 ])
 await tun.click()
 await expect(tun).not.toBeChecked()
 await expect(proxy).toBeChecked()
 await connect.click()
 await expect(connect).toHaveAccessibleName("连接")
 await expect(tun).not.toBeChecked()
 await connect.click()
 await expect(proxy).toBeChecked()
 await expect(tun).not.toBeChecked()
})
test("Windows TUN pauses the local proxy and asks before allowing both",async({page})=>{
 const state=fixture()
 state.status.windows_tun_access="admin"
 state.status.system_proxy=true
 await setup(page,state)
 const tun=page.getByRole("switch",{name:"TUN 模式"})
 const proxy=page.getByRole("switch",{name:"系统代理"})
 await tun.click()
 await page.getByRole("button",{name:"确认启用"}).click()
 await expect(tun).toBeChecked()
 await expect(proxy).not.toBeChecked()
 await proxy.click()
 await expect(page.getByRole("dialog")).toContainText("微软商店")
 await page.getByRole("button",{name:"取消",exact:true}).click()
 await expect(proxy).not.toBeChecked()
 await tun.click()
 await expect(proxy).toBeChecked()
 await tun.click()
 await page.getByRole("button",{name:"确认启用"}).click()
 await proxy.click()
 await page.getByRole("button",{name:"仍然开启"}).click()
 await expect(proxy).toBeChecked()
 await proxy.click()
 await tun.click()
 await expect(proxy).not.toBeChecked()
})
test("Windows loopback changes require explicit per-app confirmation",async({page})=>{
 const state=fixture()
 state.status.windows_tun_access="admin"
 await setup(page,state)
 await page.evaluate(()=>{
  const host=(window as any).go.reactshell.Bridge
  const status={admin:true,apps:[{name:"微软商店",family:"store-fixture",allowed:false}]}
  host.WindowsLoopbackStatus=async()=>structuredClone(status)
  host.SetWindowsLoopback=async(family:string,allow:boolean)=>{
   ;(window as any).__veyraQA.calls.push({method:"SetWindowsLoopback",args:[family,allow]})
   status.apps[0].allowed=allow
   return structuredClone(status)
  }
 })
 await page.getByRole("button",{name:"系统设置",exact:true}).click()
 await page.getByRole("tab",{name:"网络与代理"}).click()
 await page.getByRole("button",{name:"查看应用",exact:true}).click()
 const app=page.getByRole("switch",{name:"允许微软商店访问本机服务"})
 await app.click()
 await page.getByRole("button",{name:"取消",exact:true}).click()
 await expect(app).not.toBeChecked()
 for(const enabled of [true,false]){
  await app.click()
  await page.getByRole("button",{name:"确认",exact:true}).click()
  await expect(app).toBeChecked({checked:enabled})
 }
 expect(await page.evaluate(()=>(window as any).__veyraQA.calls.filter((c:any)=>c.method==="SetWindowsLoopback").map((c:any)=>c.args)))
  .toEqual([["store-fixture",true],["store-fixture",false]])
})
test("saved TUN preference can be cleared after a failed start without touching routes",async({page})=>{
 const state=fixture("dark","modern",100,false)
 state.status.tun_on_connect=true
 await setup(page,state)
 const tun=page.getByRole("switch",{name:"TUN 模式"})
 await expect(tun).toBeChecked()
 await page.evaluate(()=>{(window as any).__veyraQA.rejectTUN=true})
 await page.locator(".connect-button").click()
 await expect(page.getByRole("alert")).toContainText("TUN 连接失败")
 await expect(tun).toHaveAccessibleDescription(/已预选/)
 await expect(page.getByText("未连接",{exact:true})).toBeVisible()
 await tun.click()
 await expect(tun).not.toBeChecked()
 await page.locator(".connect-button").click()
 await expect(page.getByText(/仅本地端口/)).toBeVisible()
 expect(await page.evaluate(()=>(window as any).__veyraQA.calls.filter((c:any)=>c.method==="SetProxyMode")))
   .toEqual([{method:"SetProxyMode",args:[{tun_on_connect:false}]}])
})
test("preselection never replaces recovery or an unverified runtime",async({page})=>{
 const state=fixture("dark","modern",100,false)
 state.status.tun_on_connect=true
 state.status.tun_state="restore_failed"
 await setup(page,state)
 await expect(page.getByRole("switch",{name:"TUN 模式"})).toHaveCount(0)
 await page.getByRole("button",{name:"恢复",exact:true}).click()
 const tun=page.getByRole("switch",{name:"TUN 模式"})
 await expect(tun).toHaveAccessibleDescription(/已预选/)
 await page.evaluate(async()=>{
   const w=window as any
   w.__veyraQA.snapshot.status_verified=false
   await w.go.reactshell.Bridge.StopCore()
 })
 await expect(tun).toBeDisabled()
 await expect(tun).not.toBeChecked()
 await expect(tun).toHaveAccessibleDescription("状态待核实")
})
test("real named bridge actions and failed TUN never fake state",async({page})=>{
 await page.setViewportSize({width:1220,height:780})
 await setup(page,fixture())
 const sys=page.getByRole("switch",{name:"系统代理"}).first()
 await sys.click()
 await expect(sys).toHaveAttribute("aria-checked","true")
 expect(await page.evaluate(()=> (window as any).__veyraQA.calls.some((c:any)=>c.method==="SetProxyMode"&&c.args[0].system_proxy===true))).toBeTruthy()
 await page.getByRole("button",{name:"全局",exact:true}).first().click()
 await expect.poll(()=>page.evaluate(()=> (window as any).__veyraQA.calls.some((c:any)=>c.method==="SelectRouting"))).toBeTruthy()
 await page.evaluate(()=>{(window as any).__veyraQA.rejectTUN=true})
 const tun=page.getByRole("switch",{name:"TUN 模式"}).first()
 await expect(tun).toHaveAttribute("aria-checked","false")
 await tun.click()
 const confirm=page.getByRole("button",{name:/确认启用|确认开启|继续启用/}).first()
 await expect(confirm).toBeVisible();await confirm.click()
 await expect.poll(()=>page.evaluate(()=> (window as any).__veyraQA.calls.some((c:any)=>c.method==="SetProxyMode"&&c.args[0].tun_enabled===true))).toBeTruthy()
 await expect(tun).toHaveAttribute("aria-checked","false")
 await expect(page.getByText("测试：TUN 权限不足",{exact:false}).first()).toBeVisible()
})
for(const [theme,style] of [["dark","modern"],["light","modern"],["dark","glass"],["light","glass"],["dark","aurora"],["light","aurora"]]){
 test(`visual reference ${theme} ${style}`,async({page},info)=>{
  await page.setViewportSize({width:1220,height:780})
  await setup(page,fixture(theme,style))
  await inViewport(page.getByRole("switch",{name:"TUN 模式"}).first(),page)
  await expect(page.getByText("香港 · 测试节点",{exact:true}).first()).toBeVisible()
  if(style==="glass"||style==="aurora"){
   await expect.poll(async()=>{const a=await page.locator(".sidebar").boundingBox();const b=await page.locator(".network-header").boundingBox();return a&&b?Math.abs(a.y-b.y):100}).toBeLessThanOrEqual(1)
   await expect.poll(()=>page.locator(".sidebar").evaluate(el=>getComputedStyle(el).backdropFilter)).not.toBe("none")
  }
  await page.screenshot({path:info.outputPath(`workbench-${theme}-${style}.png`),animations:"disabled",fullPage:false})
 })
}

test("management toast stays at the bottom, leaves the dialog open, and does not move the form",async({page},info)=>{
 const state=fixture("light","aurora",110,false)
 state.settings.accent_color="violet"
 await page.setViewportSize({width:1170,height:755})
 await setup(page,state)
 await page.getByRole("button",{name:"订阅管理",exact:true}).click()
 await page.locator(".page-heading").getByRole("button",{name:"新增订阅",exact:true}).click()
 const dlg=page.getByRole("dialog")
 const proxy=dlg.getByRole("switch",{name:"通过当前代理更新"})
 await expect(proxy).toBeVisible()
 const size=await proxy.evaluate((el)=>{
  const parent=el.closest('[role="dialog"]')!
  const label=Array.from(parent.querySelectorAll("span")).find(e=>e.textContent==="通过当前代理更新")!
  const other=Array.from(parent.querySelectorAll("span")).find(e=>e.textContent?.startsWith("自动更新间隔"))!
  const input=parent.querySelector('input[type="number"]')!
  return {label:getComputedStyle(label).fontSize,other:getComputedStyle(other).fontSize,field:el.parentElement!.getBoundingClientRect().height,input:input.getBoundingClientRect().height}
 })
 expect(size.label).toBe(size.other)
 expect(size.field).toBe(size.input)
 await page.screenshot({path:info.outputPath("subscription-form.png"),animations:"disabled"})
 await proxy.click()
 await expect(proxy).toBeChecked()
 await dlg.getByPlaceholder("例如：主力机场").fill("示例订阅")
 await dlg.getByPlaceholder("https://example.com/api/").fill("https://example.invalid/sample")
 await page.evaluate(()=>{(window as any).go.reactshell.Bridge.SaveGroup=async()=>{throw Error("订阅地址不可用，请检查地址后重试。")}})
 const rect=await dlg.boundingBox()
 await dlg.getByRole("button",{name:"添加并同步"}).click()
 const toast=dlg.getByRole("alert")
 await expect(toast).toContainText("订阅地址不可用")
 await expect(page.locator(".alert-banner,.pending-bar,.notice")).toHaveCount(0)
 await page.screenshot({path:info.outputPath("toast.png"),animations:"disabled"})
 expect((await toast.boundingBox())!.y).toBeGreaterThan(600)
 expect(await dlg.boundingBox()).toEqual(rect)
 await toast.getByRole("button",{name:"关闭提示"}).click()
 await expect(toast).toHaveCount(0)
 await expect(dlg).toBeVisible()
})

test("navigation waits for a delayed page module without empty frames or scrollbar shifts",async({page})=>{
 await page.setViewportSize({width:1100,height:680})
 await page.route(/\/assets\/settings-[^/]+\.js/,async(route)=>{
  await new Promise((done)=>setTimeout(done,330))
  await route.continue()
 })
 await setup(page,fixture("light","aurora",105,false))
 await page.getByRole("button",{name:"订阅管理",exact:true}).click()
 await expect(page.locator(".page-title")).toBeVisible()
 await page.evaluate(()=>{
  const w=window as any
  w.framesQA=[]
  const sample=()=>{
    const heading=document.querySelector(".page-title")
    const workspace=document.querySelector(".workspace-scroll")!
    w.framesQA.push([heading?.textContent,workspace.clientWidth,workspace.scrollTop])
    if(!w.stopQA) requestAnimationFrame(sample)
  }
  requestAnimationFrame(sample)
 })
 await page.getByRole("button",{name:"系统设置",exact:true}).click()
 await expect(page.getByRole("tab",{name:"界面外观"})).toBeVisible()
 await page.evaluate(()=>{(window as any).stopQA=true})
 const frames=await page.evaluate(()=>(window as any).framesQA as [string, number, number][])
 expect(frames.length).toBeGreaterThan(2)
 expect(frames.every(([title])=>!!title)).toBe(true)
 expect(new Set(frames.map(([,width])=>width)).size).toBe(1)
 await page.locator(".workspace-scroll").evaluate(el=>{el.scrollTop=200})
 await page.getByRole("button",{name:"路由策略",exact:true}).click()
 await expect(page.getByRole("heading",{name:"代理组与覆写",exact:true})).toBeVisible()
 await expect.poll(()=>page.locator(".workspace-scroll").evaluate(el=>el.scrollTop)).toBe(0)
})

test("local lists show all categories, support paging, and use the themed condition picker",async({page},info)=>{
 const state=fixture("light","aurora",105,false)
 state.settings.accent_color="violet"
 const samples=[
  ["reject","广告与追踪",218685],["icloud","iCloud",53],["apple","Apple 服务",165],["google","Google 服务",112],
  ["proxy","境外代理域名",26944],["applications","直连应用",98],
  ["private","私有网络域名",132],["direct","国内直连域名",108094],["lancidr","局域网地址",28],["cncidr","中国大陆 IP",5404],["telegramcidr","Telegram IP",12],
 ] as const
 state.status.rule_sets={directory:"Velora / rulesets / loyalsoldier",updated:Math.floor(Date.now()/1000),updating:false,applied:false,bundled:true,
  lists:samples.map(([tag,label,count])=>({tag,label,count,group:"",action:tag==="reject"?"block":["proxy","google","telegramcidr"].includes(tag)?"proxy":"direct"}))}
 await page.setViewportSize({width:1220,height:820})
 await setup(page,state)
 await page.evaluate(()=>{
  const host=(window as any).go.reactshell.Bridge
  host.SearchRuleSet=async(tag:string,q:string,offset:number)=>q?{total:1,entries:["+."+q]}:{total:108094,entries:["entry-"+offset]}
  host.UpdateRuleSets=async()=>{ (window as any).__veyraQA.snapshot.status.rule_sets.updating=true }
 })
 await page.getByRole("button",{name:"路由策略",exact:true}).click()
 await page.getByRole("button",{name:"路由规则",exact:true}).click()
 await expect(page.getByText(/11 \/ 11.*359,727/)).toBeVisible()
 await expect(page.getByText(/内置离线版/)).toBeVisible()
 await page.screenshot({path:info.outputPath("rule-library.png"),animations:"disabled"})
 await page.getByRole("button",{name:/国内直连域名/}).click()
 const dlg=page.getByRole("dialog")
 await expect(dlg.getByText("entry-0")).toBeVisible()
 await dlg.getByRole("button",{name:"下一页"}).click()
 await expect(dlg.getByText("entry-50")).toBeVisible()
 await dlg.getByLabel("搜索规则集内容").fill("taobao.com")
 await expect(dlg.getByText("+.taobao.com")).toBeVisible()
 await page.keyboard.press("Escape")
 await page.getByRole("button",{name:"新增规则"}).click()
 const field=dlg.getByRole("combobox",{name:"新增条件类型"})
 await field.click()
 await expect(page.getByRole("option",{name:"域名 · 域名后缀"})).toBeVisible()
 await page.screenshot({path:info.outputPath("rule-dropdown.png"),animations:"disabled"})
 await page.getByRole("option",{name:"地址 · 规则集"}).click()
 await dlg.getByRole("button",{name:"添加条件"}).click()
 const tag=dlg.getByRole("button",{name:/国内直连域名/})
 await tag.click()
 await expect(tag).toHaveAttribute("aria-pressed","true")
 await dlg.getByRole("button",{name:"取消",exact:true}).click()
 await page.getByRole("button",{name:"立即更新",exact:true}).click()
 await expect(page.getByRole("button",{name:"正在更新",exact:true})).toBeDisabled()
})

test("installed font selection uses host list and persists full-app scaling",async({page})=>{
 await page.setViewportSize({width:1220,height:780})
 await setup(page,fixture("light","modern",120,false))
 await page.getByRole("button",{name:"系统设置",exact:true}).click()
 await expect(page.getByText(/本机 3 种字体/)).toBeVisible()
 await page.getByPlaceholder("搜索本机已安装字体").fill("Segoe")
 const scope=page.getByText("全局字体",{exact:true}).locator("..")
 await scope.getByRole("combobox").click()
 await page.getByRole("option",{name:"Segoe UI",exact:true}).click()
 const slider=page.getByRole("slider").first()
 await slider.focus()
 await slider.press("End")
 await page.getByRole("button",{name:"极光玻璃",exact:true}).click()
 await page.getByRole("button",{name:"保存设置",exact:true}).click()
 await expect.poll(()=>page.evaluate(()=>document.documentElement.dataset.style)).toBe("aurora")
 await expect.poll(()=>page.evaluate(()=>{const c=(window as any).__veyraQA.calls.filter((x:any)=>x.method==="UpdateSettings").at(-1);return c?.args[0]?.ui_font_family})).toBe("Segoe UI")
 await expect.poll(()=>page.evaluate(()=>document.documentElement.style.getPropertyValue("--interface-font"))).toContain("Segoe UI")
 await expect.poll(()=>page.evaluate(()=>parseFloat(getComputedStyle(document.documentElement).fontSize))).toBe(21)
})

test("custom title bar binds window actions and routes related pages",async({page})=>{
 await page.setViewportSize({width:960,height:640})
 await setup(page,fixture("dark","glass",150))
 const chrome=page.locator(".window-chrome")
 await inViewport(chrome.getByRole("button",{name:"最小化",exact:true}),page)
 await inViewport(chrome.getByRole("button",{name:"最大化",exact:true}),page)
 await inViewport(chrome.getByRole("button",{name:"关闭窗口",exact:true}),page)
 expect(await page.getByTestId("window-drag").evaluate(el=>getComputedStyle(el).getPropertyValue("--wails-draggable").trim())).toBe("drag")
 await chrome.getByRole("button",{name:"最小化",exact:true}).click()
 await chrome.getByRole("button",{name:"最大化",exact:true}).click()
 await expect(chrome.getByRole("button",{name:"还原窗口",exact:true})).toBeVisible()
 await chrome.getByRole("button",{name:"还原窗口",exact:true}).click()
 await expect(chrome.getByRole("button",{name:"最大化",exact:true})).toBeVisible()
 await chrome.getByRole("button",{name:"关闭窗口",exact:true}).click()
 expect(await page.evaluate(()=> (window as any).__veyraQA.calls.filter((c:any)=>["WindowMinimise","WindowToggleMaximise","CloseWindow"].includes(c.method)).map((c:any)=>c.method))).toEqual(["WindowMinimise","WindowToggleMaximise","WindowToggleMaximise","CloseWindow"])
 await page.getByRole("button",{name:"系统设置",exact:true}).click()
 const sub=page.getByRole("navigation",{name:"当前工作区"})
 await expect(sub.getByRole("button",{name:"内核管理",exact:true})).toBeVisible()
 await expect(sub.getByRole("button",{name:"客户端更新",exact:true})).toBeVisible()
 await expect(sub.getByRole("button",{name:"本地备份",exact:true})).toBeVisible()
 await page.getByRole("button",{name:"路由策略",exact:true}).click()
 await expect(sub.getByRole("button",{name:"代理组与覆写",exact:true})).toBeVisible()
 await expect(sub.getByRole("button",{name:"路由规则",exact:true})).toBeVisible()
})

test("connection monitor polls active backend data, clears closed sessions and surfaces errors",async({page})=>{
 await page.setViewportSize({width:1220,height:780})
 await setup(page,fixture())
 await page.getByRole("button",{name:"连接监控",exact:true}).click()
 await expect(page.getByText(/当前没有活跃连接/)).toBeVisible()
 await page.evaluate(()=>{(window as any).__veyraQA.snapshot.connections=[{id:"live-1",host:"qa.example.invalid:443",domain:"qa.example.invalid",process_name:"browser.exe",network:"tcp",inbound:"mixed-in",outbound:"proxy",rule:"final",upload_bytes:128,download_bytes:256,started_at:1}]})
 await expect(page.getByText("qa.example.invalid:443",{exact:true})).toBeVisible()
 await expect(page.getByText(/实时下行|实时上行|[KMG]?B\/s/)).toHaveCount(0)
 await expect(page.getByText(/活跃会话/).last()).toContainText("1")
 await expect(page.getByText("累计 384 B")).toBeVisible()
 await page.evaluate(()=>{(window as any).__veyraQA.snapshot.connections=[]})
 await expect(page.getByText("qa.example.invalid:443",{exact:true})).toHaveCount(0)
 await expect(page.getByText(/当前没有活跃连接/)).toBeVisible()
 await page.evaluate(()=>{(window as any).__veyraQA.rejectConnections=true})
 await expect(page.getByText(/读取实时连接失败：测试：连接接口失效/)).toBeVisible()
 await page.getByRole("button",{name:"系统设置",exact:true}).click()
 const count=await page.evaluate(()=> (window as any).__veyraQA.calls.filter((x:any)=>x.method==="ListLiveConnections").length)
 await page.waitForTimeout(1300)
 expect(await page.evaluate(()=> (window as any).__veyraQA.calls.filter((x:any)=>x.method==="ListLiveConnections").length)).toBe(count)
})

test("running core is not presented as verified connection before an explicit check",async({page})=>{
 await page.setViewportSize({width:1220,height:780})
 await setup(page,fixture("dark","modern",100,true))
 await expect(page.getByText("远端连通性未检测",{exact:true})).toBeVisible()
 await page.getByRole("button",{name:"检测连接",exact:true}).click()
 await expect(page.getByText("检测目标可达 · 42 ms",{exact:true})).toBeVisible()
})

test("test progress counts settled nodes and survives navigation",async({page},info)=>{
 await page.setViewportSize({width:1220,height:780})
 const state=fixture("light","modern",120)
 state.status.transport_core="xray"
 await setup(page,state)
 const nav=page.getByRole("navigation",{name:"应用导航"})
 const footer=page.locator(".sidebar-footer")
 await expect(footer).toContainText("sing-box + Xray")
 await expect(footer).toContainText("运行中")
 await expect(page.getByRole("button",{name:"退出 Velora"})).toHaveCount(0)
 await expect(page.getByRole("switch",{name:"TUN 模式"})).toBeDisabled()
 await page.evaluate(()=>{
  const qa=(window as any).__veyraQA
  qa.finish={}
  ;(window as any).go.reactshell.Bridge.PingOne=(id:number)=>new Promise(resolve=>{
   qa.finish[id]=()=>resolve(id===1?{profile_id:id,latency_ms:42}:{profile_id:id,latency_ms:0,error:"连接中断"})
  })
 })
 await page.getByRole("button",{name:"一键测速",exact:true}).click()
 const bar=page.getByRole("progressbar",{name:"节点测速进度"})
 await expect(bar).toHaveAttribute("aria-valuenow","0")
 await page.evaluate(()=>(window as any).__veyraQA.finish[1]())
 await expect(bar).toHaveAttribute("aria-valuenow","50")
 await expect(page.locator(".test-progress")).toContainText("1/2")
 await expect(page.locator(".test-progress")).toContainText("50%")
 await page.screenshot({path:info.outputPath("latency-progress.png"), animations:"disabled"})
 for(const label of ["订阅管理","路由策略","连接监控","系统设置"]){
  await nav.getByRole("button",{name:label,exact:true}).click()
  await expect(page.locator(".network-header")).toHaveCount(0)
  await expect(footer).toContainText("运行中")
 }
 await page.screenshot({path:info.outputPath("settings-no-console.png"),animations:"disabled"})
 await nav.getByRole("button",{name:"首页仪表盘",exact:true}).click()
 await expect(page.locator(".network-header")).toBeVisible()
 await expect(bar).toHaveAttribute("aria-valuenow","50")
 await page.evaluate(()=>(window as any).__veyraQA.finish[2]())
 await expect(bar).toHaveAttribute("aria-valuenow","100")
 await expect(page.locator(".test-progress")).toContainText("1 通过")
 await expect(page.locator(".test-progress")).toContainText("1 失败")
})

test("core status distinguishes idle and unknown state, including collapsed sidebar",async({page})=>{
 const state=fixture("dark","glass",100,false)
 await setup(page,state)
 const footer=page.locator(".sidebar-footer")
 await expect(footer).toContainText("未运行")
 await page.getByRole("button",{name:"收起侧栏"}).click()
 await expect(footer.locator(".core-icon")).toBeVisible()
 await expect(footer).toHaveAttribute("title",/未运行/)
 await page.evaluate(()=>{(window as any).__veyraQA.snapshot.status_verified=false})
 await expect(footer).toHaveAttribute("title",/状态待核实/,{timeout:8000})
 await page.getByRole("button",{name:"展开侧栏"}).click()
 await expect(footer).toContainText("状态待核实")
})

test("per-node URL result shows actual failure rather than timeout",async({page})=>{
 await page.setViewportSize({width:1220,height:780})
 await setup(page,fixture("light","modern",100,false))
 await page.getByRole("button",{name:"一键测速",exact:true}).click()
 await expect(page.getByText("42 ms",{exact:true})).toBeVisible()
 await expect(page.getByText("TLS 握手或证书校验失败",{exact:true})).toBeVisible()
 await expect(page.getByText("2/2",{exact:false})).toBeVisible()
 await expect(page.getByText("超时",{exact:true})).toHaveCount(0)
})
test("subscription cards reveal returned quota and open selected node group",async({page},info)=>{
 const state=fixture("light","aurora",100,false)
 state.groups.push({...state.groups[0],id:2,name:"测试订阅",type:"subscription",sub_url:"https://example.invalid/sub",sub_userinfo_raw:"upload=1073741824; download=1073741824; total=10737418240; expire=1800000000",sub_last_updated_at:1760000000})
 state.profiles[1].group_id=2
 await page.setViewportSize({width:1220,height:780});await setup(page,state)
 await page.getByRole("navigation",{name:"应用导航"}).getByRole("button",{name:"订阅管理",exact:true}).click()
 await expect(page.getByText("2 GB / 10 GB",{exact:true})).toBeVisible()
 await expect(page.getByRole("progressbar",{name:"已用流量"})).toBeVisible()
 await page.screenshot({path:info.outputPath("subscription-card.png"),animations:"disabled"})
 await page.getByRole("button",{name:"新增订阅",exact:true}).click()
 await expect(page.getByRole("dialog")).toBeVisible()
 await page.getByRole("button",{name:"取消",exact:true}).click()
 await page.getByRole("button",{name:"查看节点",exact:true}).click()
 await expect(page.getByText("东京 · 测试节点",{exact:true})).toBeVisible()
 await expect(page.getByRole("table").getByText("香港 · 测试节点",{exact:true})).toHaveCount(0)
})
test("routing editor only displays configured conditions with Chinese labels",async({page},info)=>{
 const state=fixture("light","aurora",100,false)
 state.routing_rules=[{id:1,routing_profile_id:1,name:"局域网直连",enabled:true,invert:false,sort_order:0,conditions_json:JSON.stringify({ip_cidrs:["192.168.0.0/16"],domains:[]}),action:"direct"}]
 await page.setViewportSize({width:1220,height:780});await setup(page,state)
 await page.getByRole("button",{name:"路由策略",exact:true}).click()
 await page.getByRole("button",{name:"路由规则",exact:true}).click()
 await page.getByRole("button",{name:"编辑 局域网直连",exact:true}).click()
 const dlg=page.getByRole("dialog")
 await expect(dlg.getByRole("textbox",{name:"IP 地址段（CIDR）"})).toHaveValue("192.168.0.0/16")
 await expect(dlg.getByRole("textbox",{name:"完整域名"})).toHaveCount(0)
 await dlg.getByRole("combobox",{name:"新增条件类型"}).click()
 await page.getByRole("option",{name:"域名 · 完整域名"}).click()
 await dlg.getByRole("button",{name:"添加条件"}).click()
 await expect(dlg.getByRole("textbox",{name:"完整域名"})).toBeVisible()
 await page.screenshot({path:info.outputPath("routing-editor.png"),animations:"disabled"})
})
test("sidebar collapses without grid transition and technical labels are absent",async({page})=>{
 await page.setViewportSize({width:1280,height:800});await setup(page,fixture("light","aurora",100,false))
 await expect(page.locator(".window-chrome")).not.toContainText("本地 IPC")
 await expect(page.locator(".sidebar")).not.toContainText("PROXY WORKSPACE")
 const shell=page.locator(".app-shell")
 const expanded=await shell.evaluate(e=>getComputedStyle(e).gridTemplateColumns)
 await page.getByRole("button",{name:"收起侧栏"}).click()
 await expect.poll(()=>shell.evaluate(e=>getComputedStyle(e).gridTemplateColumns)).not.toBe(expanded)
 expect(await shell.evaluate(e=>getComputedStyle(e).transitionDuration)).toBe("0s")
 await page.getByRole("button",{name:"展开侧栏"}).click()
 await expect.poll(()=>shell.evaluate(e=>getComputedStyle(e).gridTemplateColumns)).toBe(expanded)
})

test("Velora lets the user save, review and reset a custom TUN adapter", async ({page},info) => {
 await page.setViewportSize({width:1250,height:820})
 await setup(page,fixture("light","modern",100,false))
 await expect(page).toHaveTitle("Velora")
 await expect(page.locator(".chrome-product")).toHaveText("Velora")
 const network = async () => {
  await page.getByRole("button",{name:"系统设置",exact:true}).click()
  await page.getByRole("tab",{name:"网络与代理"}).click()
 }
 await network()
 const name=page.getByRole("textbox",{name:"TUN 网卡名称"})
 const save=page.getByRole("button",{name:"保存设置",exact:true})
 await expect(name).toHaveValue("velora-tun")
 for (const invalid of ["","7test","a b","vpn-123456789012"]) {
  await name.fill(invalid)
  await expect(name).toHaveAttribute("aria-invalid","true")
  await expect(save).toBeDisabled()
 }
 await name.fill("Office_2-VPN")
 await name.blur()
 await expect(name).toHaveAttribute("aria-invalid","false")
 await page.screenshot({path:info.outputPath("velora-tun.png")})
 await save.click()
 await expect.poll(()=>page.evaluate(()=>(window as any).__veyraQA.snapshot.settings.tun_interface_name)).toBe("Office_2-VPN")
 await page.getByRole("navigation",{name:"应用导航"}).getByRole("button",{name:"首页仪表盘",exact:true}).click()
 await network()
 await expect(name).toHaveValue("Office_2-VPN")
 await page.getByRole("button",{name:"恢复默认",exact:true}).click()
 await expect(name).toHaveValue("velora-tun")
 await save.click()
 await expect.poll(()=>page.evaluate(()=>(window as any).__veyraQA.snapshot.settings.tun_interface_name)).toBe("velora-tun")
})

test("Fake-IP is opt-in, saves local DNS exclusions and locks only while TUN owns routes",async({page},info)=>{
 const state=fixture()
 state.settings.auto_set_system_proxy=true
 state.status.system_proxy=true
 await setup(page,state)
 const openNetwork=async()=>{
   await page.getByRole("button",{name:"系统设置",exact:true}).click()
   await page.getByRole("tab",{name:"网络与代理"}).click()
 }
 await openNetwork()
 const toggle=page.getByRole("switch",{name:"启用 Fake-IP"})
 const excluded=page.getByRole("textbox",{name:"补充内网域名（可选）"})
 const save=page.getByRole("button",{name:"保存设置",exact:true})
 await expect(toggle).not.toBeChecked()
 await expect(page.getByText("真实 IP",{exact:true})).toBeVisible()
 await toggle.click()
 await excluded.fill("staff.example.org\nlab.example.org")
 await page.screenshot({path:info.outputPath("tunnel-dns.png")})
 await save.click()
 const saved=()=>page.evaluate(()=>(window as any).__veyraQA.snapshot.settings)
 await expect.poll(saved).toMatchObject({tun_fake_ip:true,tun_fake_ip_exclude:["staff.example.org","lab.example.org"]})
 await page.getByRole("navigation",{name:"应用导航"}).getByRole("button",{name:"首页仪表盘",exact:true}).click()
 await page.evaluate(async()=>{await (window as any).go.reactshell.Bridge.SetProxyMode({tun_enabled:true})})
 await expect(page.getByText(/Fake-IP · 已接管/)).toBeVisible()
 await openNetwork()
 await expect(toggle).toBeChecked()
 await expect(toggle).toBeDisabled()
 await expect(excluded).toBeDisabled()
 await page.evaluate(async()=>{await (window as any).go.reactshell.Bridge.SetProxyMode({tun_enabled:false})})
 await expect(toggle).toBeEnabled()
 await toggle.click()
 await save.click()
 await expect.poll(saved).toMatchObject({tun_fake_ip:false,tun_fake_ip_exclude:["staff.example.org","lab.example.org"]})
 await expect(excluded).toHaveCount(0)
 await expect.poll(()=>page.evaluate(()=>(window as any).__veyraQA.snapshot.status)).toMatchObject({system_proxy:true,running:true})
})

test("TUN tuning is opt-in and cannot change the active network",async({page},info)=>{
 await setup(page,fixture())
 await page.getByRole("button",{name:"系统设置",exact:true}).click()
 await page.getByRole("tab",{name:"网络与代理"}).click()
 const switches=["国内 DNS 分流","DNS 并发择优","自动调整 MTU"].map(name=>page.getByRole("switch",{name,exact:true}))
 for(const item of switches){
   await expect(item).not.toBeChecked()
   await item.click()
 }
 await page.getByRole("button",{name:"保存设置",exact:true}).click()
 await expect.poll(()=>page.evaluate(()=>(window as any).__veyraQA.snapshot.settings)).toMatchObject({tun_split_dns:true,tun_parallel_dns:true,tun_auto_mtu:true})
 await page.screenshot({path:info.outputPath("network-performance.png")})
 await page.evaluate(async()=>{await (window as any).go.reactshell.Bridge.SetProxyMode({tun_enabled:true})})
 for (const item of switches) await expect(item).toBeDisabled()
})

test("TUN adapter stays locked while running or where assigned by the OS", async ({page}) => {
 const state=fixture()
 state.settings.tun_interface_name="Office_VPN"
 await setup(page,state)
 await page.getByRole("button",{name:"系统设置",exact:true}).click()
 await page.getByRole("tab",{name:"网络与代理"}).click()
 const name=page.getByRole("textbox",{name:"TUN 网卡名称"})
 await expect(name).toHaveValue("Office_VPN")
 await expect(name).toBeDisabled()
 await page.evaluate(async()=>{
  const qa=(window as any).__veyraQA
  qa.snapshot.capabilities.default_tun_name=""
  await (window as any).go.reactshell.Bridge.StopCore()
 })
 await expect(name).toHaveValue("由操作系统分配")
 await expect(name).toBeDisabled()
})

test("Windows connection error opens an editable network setup without automatic bypass",async({page},info)=>{
 const s=fixture("light","modern",100,false)
 s.status.windows_tun_access="standard"
 s.settings.xray_interface=""
 await page.setViewportSize({width:1260,height:850})
 await setup(page,s)
 await page.evaluate(()=>{
   const host=(window as any).go.reactshell.Bridge
   host.StartProfile=async()=>{throw Error("ipc POST /v1/core/start (409): 本地端口 2080 已被占用或无法监听。请在「网络与代理」选择空闲端口，或退出占用程序")}
   host.LocalNetworkOptions=async()=>({interfaces:["以太网","WLAN"],suggested_port:2082})
 })
 await page.locator(".connect-button").click()
 await expect(page.getByRole("alert")).toContainText("本地端口 2080")
 await expect(page.getByRole("alert")).not.toContainText("ipc POST")
 await page.getByRole("button",{name:"调整网络"}).click()
 const nic=page.getByRole("combobox",{name:"节点出口网卡"})
 await expect(nic).toHaveText("跟随系统")
 const suggest=page.getByRole("button",{name:"使用空闲端口 2082"})
 await expect(suggest).toBeVisible()
 await page.screenshot({path:info.outputPath("windows-network.png")})
 await suggest.click()
 await nic.click()
 await page.getByRole("option",{name:"以太网",exact:true}).click()
 const settings=()=>page.evaluate(()=>(window as any).__veyraQA.snapshot.settings)
 expect((await settings()).xray_interface).toBe("")
 expect((await settings()).mixed_port).toBe(2080)
 await page.getByRole("button",{name:"保存设置",exact:true}).click()
 await expect.poll(async()=>(await settings()).xray_interface).toBe("以太网")
 expect((await settings()).mixed_port).toBe(2082)
})

test("Windows TUN asks before restarting and preserves the live connection on UAC cancellation",async({page},info)=>{
 const s=fixture()
 s.status.windows_tun_access="standard"
 s.status.transport_core="xray"
 s.settings.xray_interface="Ethernet"
 s.status.system_proxy=true
 await setup(page,s)
 const tun=page.getByRole("switch",{name:"TUN 模式"})
 const dialog=page.getByRole("dialog")
 await tun.click()
 await expect(dialog).toContainText("以管理员身份重启 Velora")
 await expect(dialog).toContainText("重连「香港 · 测试节点」")
 await expect(page.getByRole("button",{name:"确认启用"})).toHaveCount(0)
 await page.screenshot({path:info.outputPath("tun-admin.png"),animations:"disabled"})
 await dialog.getByRole("button",{name:"取消",exact:true}).click()
 expect(await page.evaluate(()=>(window as any).__veyraQA.calls)).toEqual([])
 await page.evaluate(()=>{(window as any).__veyraQA.rejectTUN=true})
 await tun.click()
 await dialog.getByRole("button",{name:"以管理员身份重启"}).click()
 await expect(page.getByText(/已取消管理员授权/).first()).toBeVisible()
 expect(await page.evaluate(()=>(window as any).__veyraQA.calls)).toEqual([{method:"RestartForTUN",args:["enable",1]}])
 await expect(tun).not.toBeChecked()
 await expect(page.getByRole("switch",{name:"系统代理"})).toBeChecked()
 await expect(page.locator(".connect-button")).toHaveAccessibleName("断开")
})

test("Windows TUN can save just the preference and prompt for the correct profile when connecting",async({page})=>{
 const s=fixture("light","modern",100,false)
 s.status.windows_tun_access="standard"
 await setup(page,s)
 const tun=page.getByRole("switch",{name:"TUN 模式"})
 const dialog=page.getByRole("dialog")
 const calls=()=>page.evaluate(()=>(window as any).__veyraQA.calls)
 await tun.click()
 await dialog.getByRole("button",{name:"仅预选"}).click()
 await expect(tun).toBeChecked()
 await page.locator(".connect-button").click()
 await expect(dialog).toContainText("香港 · 测试节点")
 await dialog.getByRole("button",{name:"取消",exact:true}).click()
 await page.getByRole("button",{name:"选择 东京 · 测试节点"}).dblclick()
 await expect(dialog).toContainText("东京 · 测试节点")
 await dialog.getByRole("button",{name:"以管理员身份重启"}).click()
 await expect.poll(calls).toEqual([
  {method:"SetProxyMode",args:[{tun_on_connect:true}]},{method:"RestartForTUN",args:["connect",2]}
 ])
})

test("Windows TUN restart before connecting carries no node and a changed session blocks confirmation",async({page})=>{
 const s=fixture("light","modern",100,false)
 s.status.windows_tun_access="standard"
 await setup(page,s)
 const tun=page.getByRole("switch",{name:"TUN 模式"})
 const confirm=page.getByRole("button",{name:"以管理员身份重启"})
 await tun.click()
 await confirm.click()
 await expect.poll(()=>page.evaluate(()=>(window as any).__veyraQA.calls)).toEqual([{method:"RestartForTUN",args:["preselect",0]}])
 await expect(tun).not.toBeChecked()
 await tun.click()
 await page.evaluate(async()=>{
   const qa=(window as any).__veyraQA
   qa.snapshot.status.running=true
   await (window as any).go.reactshell.Bridge.CheckConnection()
 })
 await expect(confirm).toBeDisabled()
})

test("Windows TUN shows the selected profile and prevents duplicate starts during reconnection",async({page})=>{
 const s=fixture("light","modern",100,false)
 s.status.windows_tun_access="admin"
 s.capabilities.resuming_tun_profile=2
 await setup(page,s)
 const header=page.getByLabel("网络控制台")
 await expect(header).toContainText("正在启用 TUN")
 await expect(header.locator("strong")).toHaveText("东京 · 测试节点")
 await expect(page.locator(".connect-button")).toBeDisabled()
 await expect(page.getByRole("switch",{name:"TUN 模式"})).toBeDisabled()
 expect(await page.evaluate(()=>(window as any).__veyraQA.calls)).toEqual([])
})

test("Windows bound Xray only confirms TUN when the daemon permits it",async({page})=>{
 const s=fixture()
 s.status.windows_tun_access="admin"
 s.status.transport_core="xray"
 s.settings.xray_interface="Ethernet"
 s.status.xray_tun_block="Xray 开启 TUN 需要使用固定 IP 的节点"
 await setup(page,s)
 const tun=page.getByRole("switch",{name:"TUN 模式"})
 await expect(tun).toBeDisabled()
 await page.evaluate(async()=>{
   const qa=(window as any).__veyraQA
   qa.snapshot.status.xray_tun_block=""
   await (window as any).go.reactshell.Bridge.CheckConnection()
 })
 await tun.click()
 await expect(page.getByRole("dialog")).toContainText("已内置 Wintun")
 await page.getByRole("button",{name:"确认启用"}).click()
 await expect(tun).toBeChecked()
 await tun.click()
 await expect(tun).not.toBeChecked()
})

function routingFixture(){
 const s=fixture("light")
 s.connections=[{id:"live-1",host:"qa.example.invalid:443",domain:"qa.example.invalid",process_name:"browser.exe",network:"tcp",inbound:"mixed-in",outbound:"proxy",rule:"final",upload_bytes:128,download_bytes:256,started_at:1}]
 return s
}

test("hidden window pauses UI polling and restores the live page without changing the proxy", async ({ page }) => {
 const s = routingFixture()
 s.status.tun_enabled = true
 s.status.system_proxy = true
 await page.clock.install()
 await setup(page, s)
 await page.getByRole("button", { name:"连接监控", exact:true }).click()
 await expect(page.getByText("qa.example.invalid:443", {exact:true})).toBeVisible()
 await page.evaluate(() => {
   const w = window as any
   const bridge = w.go.reactshell.Bridge
   const wrap = (o:any, key:string) => {
     const original = o[key]
     o[key] = (...args:any[]) => {
       w.__veyraQA.calls.push({method:key, args})
       return original(...args)
     }
   }
   wrap(bridge, "Snapshot")
   wrap(w.runtime, "WindowIsMaximised")
   w.__veyraQA.calls.length = 0
   Object.defineProperty(document,"hidden",{configurable:true,value:true})
   document.dispatchEvent(new Event("visibilitychange"))
 })
 await page.clock.runFor(8000)
 const calls = () => page.evaluate(() => (window as any).__veyraQA.calls.map((c:any) => c.method))
 expect(await calls()).toEqual([])
 await page.evaluate(() => {
   Reflect.deleteProperty(document,"hidden")
   document.dispatchEvent(new Event("visibilitychange"))
 })
 await expect.poll(calls).toEqual(expect.arrayContaining(["Snapshot", "WindowIsMaximised", "ListLiveConnections"]))
 await expect(page.getByText("qa.example.invalid:443", {exact:true})).toBeVisible()
 expect((await calls()).filter((name:string) => !["Snapshot","WindowIsMaximised","ListLiveConnections"].includes(name))).toEqual([])
})

test("Steam groups have independent exits, inspectable domains and a shared policy draft",async({page},info)=>{
 const s=routingFixture()
 s.steam_groups=[
  {id:"steam-session",name:"Steam 客户端连接",default_outbound:"direct",domain_suffixes:["steamserver.net","cm.steampowered.com"]},
  {id:"steam-download",name:"Steam 游戏下载",default_outbound:"direct",domain_suffixes:["steamcontent.com"],domains:["xz.pphimalayanrt.com"]},
  {id:"steam-store",name:"Steam 商店与社区",default_outbound:"proxy",domain_suffixes:["steampowered.com","steamcommunity.com"]},
 ]
 s.policy.rules=[{kind:"domain",value:"custom.example",target:"direct"}]
 await page.setViewportSize({width:1220,height:820})
 await setup(page,s)
 await page.getByRole("button",{name:"路由策略",exact:true}).click()
 const choice=(group:string,exit:string)=>page.getByRole("group",{name:group,exact:true}).getByRole("button",{name:exit,exact:true})
 const session="Steam 客户端连接",download="Steam 游戏下载",store="Steam 商店与社区"
 const save=page.getByRole("button",{name:"保存覆写",exact:true})
 await expect(choice(session,"直连")).toHaveAttribute("aria-pressed","true")
 await expect(choice(download,"直连")).toHaveAttribute("aria-pressed","true")
 await expect(choice(store,"代理")).toHaveAttribute("aria-pressed","true")
 await expect(save).toBeDisabled()
 await page.screenshot({path:info.outputPath("steam-groups.png"),animations:"disabled"})
 await page.getByRole("button",{name:"查看Steam 游戏下载域名"}).click()
 const dialog=page.getByRole("dialog")
 await expect(dialog.getByText("xz.pphimalayanrt.com")).toBeVisible()
 await expect(dialog.getByText("完整域名",{exact:true})).toBeVisible()
 await page.keyboard.press("Escape")
 await choice(download,"代理").click()
 await expect(choice(session,"直连")).toHaveAttribute("aria-pressed","true")
 await expect(choice(store,"代理")).toHaveAttribute("aria-pressed","true")
 await page.getByRole("button",{name:"放弃更改"}).click()
 await expect(choice(download,"直连")).toHaveAttribute("aria-pressed","true")
 await choice(session,"代理").click()
 await choice(store,"直连").click()
 await save.click()
 const policy=()=>page.evaluate(()=>(window as any).__veyraQA.snapshot.policy)
 await expect.poll(async()=>(await policy()).revision).toBe(2)
 expect((await policy()).steam).toEqual({"steam-session":"proxy","steam-store":"direct"})
 expect((await policy()).rules).toEqual(s.policy.rules)
 await page.getByRole("button",{name:"路由规则",exact:true}).click()
 await page.getByRole("button",{name:"代理组与覆写",exact:true}).click()
 await expect(choice(session,"代理")).toHaveAttribute("aria-pressed","true")
 await expect(choice(store,"直连")).toHaveAttribute("aria-pressed","true")
 await expect(choice(download,"直连")).toHaveAttribute("aria-pressed","true")
 await page.getByRole("button",{name:"载入内置分流"}).click()
 await save.click()
 await expect.poll(async()=>(await policy()).revision).toBe(3)
 expect((await policy()).steam).toEqual({"steam-session":"proxy","steam-store":"direct"})
})

test("embedded preset keeps manual rules and offers groups on right click",async({page},info)=>{
 const s=routingFixture()
 s.policy.rules=[{kind:"domain_suffix",value:"gstatic.com",target:"direct"}]
 await page.setViewportSize({width:1220,height:820})
 await setup(page,s)
 await page.getByRole("button",{name:"路由策略",exact:true}).click()
 await page.getByRole("button",{name:"载入内置分流"}).click()
 await expect(page.getByText(/已合并到草稿/)).toBeVisible()
 await page.getByRole("button",{name:"保存覆写",exact:true}).click()
 await expect.poll(()=>page.evaluate(()=>(window as any).__veyraQA.snapshot.policy.groups.length)).toBe(9)
 const saved=await page.evaluate(()=>(window as any).__veyraQA.snapshot.policy)
 expect(saved.rules.length).toBe(5)
 expect(saved.rules[0]).toEqual(s.policy.rules[0])
 await page.getByRole("button",{name:"连接监控",exact:true}).click()
 await page.getByText("qa.example.invalid:443",{exact:true}).click({button:"right"})
 const dialog=page.getByRole("dialog")
 await expect(dialog).toContainText("已有连接可能断开")
 const save=dialog.getByRole("button",{name:"保存分流"})
 await expect(save).toBeDisabled()
 await dialog.getByRole("button",{name:"谷歌服务",exact:true}).click()
 await page.screenshot({path:info.outputPath("velora-groups.png")})
 await save.click()
 await expect(page.getByText(/已保存分流规则/)).toBeVisible()
 const req=await page.evaluate(()=>(window as any).__veyraQA.calls.find((v:any)=>v.method==="AssignConnectionRule")?.args[0])
 expect(req).toEqual({connection_id:"live-1",kind:"domain",target:"group:velora-google",revision:"2"})
})

test("stale and non-rule connections cannot be assigned",async({page})=>{
 const s=routingFixture()
 s.status.routing_name="全局代理"
 await setup(page,s)
 await page.getByRole("button",{name:"连接监控",exact:true}).click()
 await page.getByRole("button",{name:"分流",exact:true}).click()
 const dialog=page.getByRole("dialog")
 await expect(dialog).toContainText("切换到规则模式")
 await expect(dialog.getByRole("button",{name:"保存分流"})).toBeDisabled()
 await dialog.getByRole("button",{name:"取消"}).click()
 await page.evaluate(async()=>await (window as any).go.reactshell.Bridge.SelectRouting(1))
 await page.getByText("qa.example.invalid:443",{exact:true}).click({button:"right"})
 await page.evaluate(()=>{(window as any).__veyraQA.snapshot.connections=[]})
 await expect(dialog).toContainText("连接已结束或无法核实")
 await expect(dialog.getByRole("button",{name:"保存分流"})).toBeDisabled()
})

test("Mihomo shows live native groups and requires trust before a script preview",async({page})=>{
 const s=routingFixture()
 s.status.core_external=true
 s.status.core_type="mihomo"
 s.status.core_mode="rule"
 await setup(page,s)
 await page.getByRole("button",{name:"连接监控",exact:true}).click()
 await page.getByText("qa.example.invalid:443",{exact:true}).click({button:"right"})
 const dialog=page.getByRole("dialog")
 await dialog.getByRole("button",{name:"Office",exact:true}).click()
 await dialog.getByRole("button",{name:"保存分流"}).click()
 await expect.poll(()=>page.evaluate(()=>(window as any).__veyraQA.calls.find((v:any)=>v.method==="AssignNativeRule")?.args[0]?.target)).toBe("Office")
 await page.getByRole("button",{name:"系统设置",exact:true}).click()
 await page.getByRole("button",{name:"内核管理",exact:true}).click()
 await page.getByRole("button",{name:"内置覆写",exact:true}).click()
 const preview=page.getByRole("button",{name:"执行预览"})
 await expect(preview).toBeDisabled()
 const trust=page.getByText("确认仅执行自己编写或审计过的可信覆写脚本").locator("..").getByRole("switch")
 await trust.click()
 await preview.click()
 await expect(page.getByRole("button",{name:"写回待校验配置"})).toBeVisible()
 await page.getByLabel("覆写脚本内容").fill("function main(config){return config}")
 await expect(preview).toBeDisabled()
 await expect(page.getByRole("button",{name:"写回待校验配置"})).toHaveCount(0)
})

test("石墨灰图标与内核版本分开显示，启动只引用已保存配置",async({page})=>{
 const state=fixture("light","classic",120,false)
 state.settings.accent_color="graphite"
 await setup(page,state)
 await page.evaluate(()=>{
  const host=(window as any).go.reactshell.Bridge
  host.ManagedCoreCatalog=async()=>({embedded_version:"v1.14.11",versions:[{kind:"sing-box",version:"v1.14.10",path:"C:/example/cores/sing-box/v1.14.10/sing-box.exe"}]})
  host.NativeCoreConfig=async()=>({config:'{"outbounds":[{"type":"direct","tag":"direct"}]}',revision:"checked"})
  host.StartNativeCore=async(...args:unknown[])=>{(window as any).__veyraQA.calls.push({method:"StartNativeCore",args})}
 })
 await expect(page.locator("html")).toHaveAttribute("data-accent","graphite")
 const logo=page.locator(".brand-mark svg")
 await expect(logo).toBeVisible()
 const art=await logo.evaluate(el=>{
  const rect=el.querySelector("rect")
  const b=el.getBoundingClientRect()
  return {
   viewBox:el.getAttribute("viewBox"),
   fill:rect?.getAttribute("fill")||"",
   colorful:el.getAttribute("data-colorful"),
   width:Math.round(b.width),
   height:Math.round(b.height),
   gradients:el.querySelectorAll("linearGradient").length,
  }
 })
 expect(art.viewBox).toBe("0 0 128 128")
 expect(art.fill.startsWith("url(#")).toBe(true)
 expect(art.gradients).toBe(1)
 expect(art.colorful).toBe("true")
 expect(art.width).toBe(32)
 expect(art.height).toBe(32)
 const button=(name:string)=>page.getByRole("button",{name,exact:true})
 await button("系统设置").click()
 await button("内核管理").click()
 await page.getByRole("combobox",{name:"内核类型"}).click()
 await page.getByRole("option",{name:"sing-box（独立版）"}).click()
 await expect(page.getByText("内置 sing-box",{exact:true})).toBeVisible()
 await expect(page.getByText("v1.14.11",{exact:true})).toBeVisible()
 await expect(page.getByRole("combobox",{name:"已安装版本"})).toContainText("v1.14.10")
 await expect(page.getByText("C:/example/cores/sing-box/v1.14.10/sing-box.exe",{exact:true})).toBeVisible()
 await button("启动此独立内核").click()
 await expect.poll(()=>page.evaluate(()=>(window as any).__veyraQA.calls.find((c:any)=>c.method==="StartNativeCore")?.args))
  .toEqual([{kind:"sing-box",version:"v1.14.10",expected_revision:"checked"}])
})

test("HY2 import errors appear inside dialog and HY2 editor hides uTLS and TLS fragment fields",async({page})=>{
 await page.setViewportSize({width:1220,height:800})
 await setup(page,fixture("light","modern",100,false))
 await page.evaluate(()=>{
  const host=(window as any).go.reactshell.Bridge
  host.ImportContent=async()=>{throw Error("ipc POST /v1/profiles/import (422): 导入失败：没有可用节点；第 1 行：HY2 包含当前版本未支持的参数")}
 })
 await page.getByRole("button",{name:"添加节点"}).click()
 await page.getByRole("menuitem",{name:/导入链接/}).click()
 const dlg=page.getByRole("dialog")
 await dlg.getByLabel("节点链接或配置").fill("hy2://demo@example.invalid:443?bad=1")
 await dlg.getByRole("button",{name:"导入节点",exact:true}).click()
 await expect(dlg.getByRole("alert")).toContainText("HY2 包含当前版本未支持的参数")
 await expect(dlg.getByRole("alert")).not.toContainText("ipc POST")
 await dlg.getByLabel("节点链接或配置").fill("hy2://demo@example.invalid:443")
 await expect(dlg.getByRole("alert")).toHaveCount(0)
 await dlg.getByRole("button",{name:"取消",exact:true}).click()

 // Open HY2 node editor and verify uTLS / TLS record fragment are hidden
 await page.getByRole("button",{name:"节点管理器",exact:true}).click()
 const hy2Row=page.getByRole("row").filter({hasText:"东京 · 测试节点"})
 await hy2Row.getByRole("button",{name:"更多操作"}).or(hy2Row.locator('button[title="更多操作"]')).click()
 await page.getByRole("menuitem",{name:/编辑参数/}).click()
 const editDlg=page.getByRole("dialog")
 await expect(editDlg.getByText("端口跳跃（逗号分隔）")).toBeVisible()
 await expect(editDlg.getByText("uTLS 指纹")).toHaveCount(0)
 await expect(editDlg.getByText("TLS 记录分片")).toHaveCount(0)
})

test("comparison only uses explicit distinct local ports and shows measured results",async({page},info)=>{
 const state=fixture()
 state.settings.accent_color="graphite"
 await setup(page,state)
 await page.evaluate(()=>{
   const w=window as any
   w.go.reactshell.Bridge.CompareClients=async(...args:any[])=>{
     w.__veyraQA.calls.push({method:"CompareClients",args})
     return ["Velora","Throne","Clash Verge Rev"].map((name,i)=>({name,success:i===2?0:5,first_ms:13+i,p95_ms:19+i,mbps:70+i}))
   }
 })
 await page.getByRole("button",{name:"连接监控",exact:true}).click()
 await page.getByRole("button",{name:"诊断工具",exact:true}).click()
 const run=page.getByRole("button",{name:"开始对比",exact:true})
 await expect(run).toBeDisabled()
 const throne=page.getByLabel("Throne 端口")
 const verge=page.getByLabel("Clash Verge Rev 端口")
 await throne.fill("2080")
 await expect(run).toBeDisabled()
 await throne.fill("2081")
 await verge.fill("2081")
 await expect(run).toBeDisabled()
 await verge.fill("7897")
 await run.click()
 await expect.poll(()=>page.evaluate(()=>(window as any).__veyraQA.calls.filter((c:any)=>c.method==="CompareClients"))).toEqual([{method:"CompareClients",args:[2081,7897]}])
 await expect(page.getByText("13 ms",{exact:true})).toBeVisible()
 await expect(page.getByText(/下载中位数|Mbps|下载速度/)).toHaveCount(0)
 await expect(page.getByText("0/5",{exact:true})).toBeVisible()
 await page.screenshot({path:info.outputPath("comparison-fixture.png")})
 await page.evaluate(async()=>{await (window as any).go.reactshell.Bridge.SetProxyMode({tun_enabled:true})})
 await expect(run).toBeDisabled()
 await expect(page.getByText("13 ms",{exact:true})).toHaveCount(0)
})

test("Tools page shows core-stopped hint, localizes errors, and supports WARP copy and one-click check",async({page})=>{
 await page.setViewportSize({width:1280,height:820})
 const state=fixture("light","modern",100,false)
 await setup(page,state)
 await page.evaluate(()=>{
  const qa=(window as any).__veyraQA
  const host=(window as any).go.reactshell.Bridge
  host.ScanWARP=async()=>{
   qa.calls.push({method:"ScanWARP",args:[]})
   qa.snapshot.warp_results=[{endpoint:"162.159.192.1:2408",latency_ms:45,reachable:true},{endpoint:"1.1.1.1:443",latency_ms:0,reachable:false,error:"timeout"}]
   return qa.snapshot.warp_results
  }
  host.CheckServices=async()=>{
   qa.calls.push({method:"CheckServices",args:[]})
   qa.snapshot.service_results=[
    {name:"GitHub",url:"https://github.com",category:"开发网络",status:"ok",latency_ms:80,detail:"HTTP 200 可达"},
    {name:"ChatGPT",url:"https://chatgpt.com",category:"AI 服务",status:"error",latency_ms:0,detail:"连接失败或超时"}
   ]
   return qa.snapshot.service_results
  }
  host.CopyText=async(t:string)=>{qa.calls.push({method:"CopyText",args:[t]})}
 })
 await page.getByRole("button",{name:"连接监控",exact:true}).click()
 await page.getByRole("button",{name:"诊断工具",exact:true}).click()
 await expect(page.getByText(/代理核心未运行/)).toBeVisible()
 await expect(page.getByRole("button",{name:"开始检测",exact:true})).toBeDisabled()
 await expect(page.getByText(/TCP 端口连通延迟/)).toBeVisible()
 await page.getByRole("button",{name:"一键综合体检",exact:true}).click()
 await expect(page.getByText(/最快端点.*162\.159\.192\.1:2408/)).toBeVisible()
 await expect(page.getByRole("button",{name:"复制端点 162.159.192.1:2408"})).toBeVisible()
 await page.getByRole("button",{name:"复制端点 162.159.192.1:2408"}).click()
 await expect.poll(()=>page.evaluate(()=>(window as any).__veyraQA.calls.some((c:any)=>c.method==="CopyText"&&c.args[0]==="162.159.192.1:2408"))).toBeTruthy()
 // Turn core running and verify service check renders Chinese error status, never raw "error"
 await expect(page.getByRole("button",{name:"导出诊断报告",exact:true})).toBeVisible()
 await page.evaluate(async()=>{await (window as any).go.reactshell.Bridge.StartProfile(1)})
 await expect(page.getByRole("button",{name:"开始检测",exact:true})).toBeEnabled()
 await page.getByRole("button",{name:"开始检测",exact:true}).click()
 await expect(page.getByText("开发网络",{exact:true})).toBeVisible()
 await expect(page.getByText("连接失败",{exact:true})).toBeVisible()
 await expect(page.getByText("error",{exact:true})).toHaveCount(0)
})

test("Connections pause stops polling, Logs defaults newest-first, and Backups keeps separate passwords",async({page})=>{
 await page.setViewportSize({width:1280,height:820})
 const state=routingFixture()
 state.logs=[
  {timestamp:1700000001,level:"info",source:"daemon",message:"older-log-entry"},
  {timestamp:1700000010,level:"error",source:"import",message:"newest-log-entry"}
 ]
 await setup(page,state)
 await page.evaluate(()=>{
  const host=(window as any).go.reactshell.Bridge
  host.ListBackups=async()=>({directory:"/tmp/backups",items:[{name:"b1.bak",modified:1700000000,size:1024}]})
 })
 await page.getByRole("button",{name:"连接监控",exact:true}).click()
 await expect(page.getByText("qa.example.invalid:443",{exact:true})).toBeVisible()
 await page.getByRole("button",{name:"暂停刷新",exact:true}).click()
 const pausedCount=await page.evaluate(()=>(window as any).__veyraQA.calls.filter((x:any)=>x.method==="ListLiveConnections").length)
 await page.waitForTimeout(1300)
 expect(await page.evaluate(()=>(window as any).__veyraQA.calls.filter((x:any)=>x.method==="ListLiveConnections").length)).toBe(pausedCount)
 await expect(page.getByText("已暂停",{exact:true})).toBeVisible()

 await page.getByRole("button",{name:"运行日志",exact:true}).click()
 const firstMsg=await page.locator(".font-mono").locator("div").first().textContent()
 expect(firstMsg).toContain("newest-log-entry")
 await page.getByRole("button",{name:"最新在前",exact:true}).click()
 const orderedFirst=await page.locator(".font-mono").locator("div").first().textContent()
 expect(orderedFirst).toContain("older-log-entry")

 await page.getByRole("button",{name:"系统设置",exact:true}).click()
 await page.getByRole("button",{name:"本地备份",exact:true}).click()
 const createInput=page.getByPlaceholder("输入备份加密密码（至少 12 位）")
 await createInput.fill("short")
 await expect(page.getByText("密码至少需要 12 个字符")).toBeVisible()
 await page.getByRole("button",{name:"预览与恢复",exact:true}).click()
 const restoreInput=page.getByPlaceholder("输入该备份的解密密码")
 await restoreInput.fill("restore-only-password")
 await expect(createInput).toHaveValue("short")
})

test("NodesPage supports protocol filter, batch duplicate/failed delete protecting active node, and expandable import warnings",async({page})=>{
 await page.setViewportSize({width:1280,height:820})
 const state=fixture("light","modern",100,true)
 state.profiles=[
  {id:1,group_id:1,name:"香港 · 主节点",protocol:"vless",core_type:"sing-box",address:"192.0.2.10",port:443,config_json:"{}",latency_ms:38,speed_dl_bps:0,speed_ul_bps:0,country_code:"HK",sort_order:0,created_at:0,updated_at:0},
  {id:2,group_id:1,name:"东京 · HY2 正常",protocol:"hy2",core_type:"sing-box",address:"192.0.2.11",port:443,config_json:"{}",latency_ms:72,speed_dl_bps:0,speed_ul_bps:0,country_code:"JP",sort_order:1,created_at:0,updated_at:0},
  {id:3,group_id:1,name:"香港 · 重复节点",protocol:"vless",core_type:"sing-box",address:"192.0.2.10",port:443,config_json:"{}",latency_ms:90,speed_dl_bps:0,speed_ul_bps:0,country_code:"HK",sort_order:2,created_at:0,updated_at:0},
  {id:4,group_id:1,name:"新加坡 · 失败节点",protocol:"hy2",core_type:"sing-box",address:"192.0.2.12",port:443,config_json:"{}",latency_ms:0,speed_dl_bps:0,speed_ul_bps:0,country_code:"SG",sort_order:3,created_at:0,updated_at:0}
 ]
 await setup(page,state)
 await page.evaluate(()=>{
  const qa=(window as any).__veyraQA
  const host=(window as any).go.reactshell.Bridge
  host.DeleteProfile=async(id:number)=>{
   qa.calls.push({method:"DeleteProfile",args:[id]})
   qa.snapshot.profiles=qa.snapshot.profiles.filter((p:any)=>p.id!==id)
  }
  host.ImportContent=async()=>({
   imported:[{id:99,group_id:1,name:"新节点",protocol:"vless",core_type:"sing-box",address:"192.0.2.99",port:443,config_json:"{}",latency_ms:-1,speed_dl_bps:0,speed_ul_bps:0,country_code:"",sort_order:9,created_at:0,updated_at:0}],
   errors:["第 2 行：HY2 缺少认证信息","第 3 行：未知协议"]
  })
 })

 await page.getByRole("button",{name:"节点管理器",exact:true}).click()
 // Protocol filter
 const protoSelect=page.getByLabel("按协议筛选")
 await protoSelect.click()
 await page.getByRole("option",{name:"HY2",exact:true}).click()
 await expect(page.getByRole("row").filter({hasText:"香港 · 主节点"})).toHaveCount(0)
 await expect(page.getByRole("row").filter({hasText:"东京 · HY2 正常"})).toBeVisible()
 await protoSelect.click()
 await page.getByRole("option",{name:"全部协议",exact:true}).click()
 await expect(page.getByRole("row").filter({hasText:"香港 · 主节点"})).toBeVisible()

 // Batch duplicate detection & active node protection
 await page.getByRole("button",{name:"批量管理",exact:true}).click()
 await page.getByRole("button",{name:"选中重复 (1)",exact:true}).click()
 await expect(page.getByRole("checkbox",{name:"勾选 香港 · 重复节点"})).toBeChecked()
 await expect(page.getByRole("checkbox",{name:"勾选 香港 · 主节点"})).not.toBeChecked()
 await page.getByRole("button",{name:"批量删除",exact:true}).click()
 await page.getByRole("button",{name:"确认批量删除",exact:true}).click()
 await expect.poll(()=>page.evaluate(()=>(window as any).__veyraQA.calls.filter((c:any)=>c.method==="DeleteProfile").map((c:any)=>c.args[0]))).toEqual([3])
 await expect(page.getByRole("row").filter({hasText:"香港 · 重复节点"})).toHaveCount(0)
 await expect(page.getByRole("row").filter({hasText:"香港 · 主节点"})).toBeVisible()

 // Batch failed node deletion
 await page.getByRole("button",{name:"选中失败 (1)",exact:true}).click()
 await expect(page.getByRole("checkbox",{name:"勾选 新加坡 · 失败节点"})).toBeChecked()
 await page.getByRole("button",{name:"批量删除",exact:true}).click()
 await page.getByRole("button",{name:"确认批量删除",exact:true}).click()
 await expect(page.getByRole("row").filter({hasText:"新加坡 · 失败节点"})).toHaveCount(0)

 // Exit batch mode restores radio selector
 await page.getByRole("button",{name:"完成",exact:true}).click()
 await expect(page.getByRole("button",{name:"选择 香港 · 主节点"})).toBeVisible()

 // Expandable partial-import failure list
 await page.getByRole("button",{name:"添加节点"}).click()
 await page.getByRole("menuitem",{name:/导入链接/}).click()
 const dlg=page.getByRole("dialog")
 await dlg.getByLabel("节点链接或配置").fill("vless://demo@192.0.2.99:443")
 await dlg.getByRole("button",{name:"导入节点",exact:true}).click()
 await expect(page.getByRole("button",{name:"查看全部 2 条失败详情",exact:true})).toBeVisible()
 await page.getByRole("button",{name:"查看全部 2 条失败详情",exact:true}).click()
 await expect(page.getByText("第 2 行：HY2 缺少认证信息",{exact:true})).toBeVisible()
 await expect(page.getByText("第 3 行：未知协议",{exact:true})).toBeVisible()
 await page.getByRole("button",{name:"关闭提示",exact:true}).click()
 await expect(page.getByText("第 2 行：HY2 缺少认证信息",{exact:true})).toHaveCount(0)
})

for(const theme of ["light","dark"]){
 test("dashboard cards "+theme+" and persistent favorites",async({page},info)=>{
  const state=fixture(theme,"aurora",110,false)
  state.settings.accent_color="violet"
  state.settings.favorite_ids=[1]
  const rows=[
    ["US","CN2GIA-XHTTP-Reality-8443","vless",605],["US","CN2GIA-Reality-443","vless",630],["US","CN2GIA-Qualcomm-39427","vless",638],
    ["HK","CN2GIA-HK-IPLC-01","hy2",32],["HK","CN2GIA-HK-Direct-02","vless",38],["JP","CN2GIA-JP-Tokyo-01","trojan",65],
    ["SG","CN2GIA-SG-Singapore-01","vless",72],["US","CN2GIA-US-West-BGP","shadowsocks",148],["US","CN2GIA-US-East-01","vless",195]
  ] as const
  state.groups=["默认分组","香港专线","日本专线"].map((name,i)=>({...state.groups[0],id:i+1,name}))
  state.profiles=rows.map(([country_code,name,protocol,latency_ms],i)=>({...state.profiles[0],id:i+1,name,protocol,country_code,latency_ms,
    address:"192.0.2."+(10+i),port:[8443,443,39427,10443,443,443,443,2000,443][i],group_id:country_code==="HK"?2:country_code==="JP"?3:1,
    config_json:JSON.stringify(i===0?{network:"xhttp"}:{})}))
  await page.setViewportSize({width:1220,height:840})
  await setup(page,state)
  const cards=page.getByRole("article")
  await expect(cards).toHaveCount(9)
  await expect(cards.first()).toContainText("VLESS · XHTTP")
  await expect(page.getByRole("switch",{name:"开机自启"})).not.toBeChecked()
  await page.screenshot({path:info.outputPath("dashboard-"+theme+".png"),animations:"disabled"})
  await cards.nth(1).getByRole("button",{name:/^收藏 /}).click()
  await page.getByRole("button",{name:"已收藏 (2)"}).click()
  await expect(cards).toHaveCount(2)
  await page.getByRole("switch",{name:"开机自启"}).click()
  await expect(page.getByRole("switch",{name:"开机自启"})).toBeChecked()
  await page.getByRole("button",{name:"节点管理器",exact:true}).click()
  await expect(page.getByRole("table")).toBeVisible()
  await page.getByRole("button",{name:"首页仪表盘",exact:true}).click()
  await expect(page.getByRole("button",{name:"已收藏 (2)"})).toBeVisible()
 })
}

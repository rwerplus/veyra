import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react"
import {
  Activity, ArrowRightLeft, ChevronRight, CircleAlert,
  Cpu, GitBranch, Layers3, LoaderCircle, Monitor, PanelLeft, Power, RefreshCw, Server,
  Settings2, Shield, Minus, Square, Copy, X,
} from "lucide-react"
import { Button } from "@/components/ui/button"
import { Switch } from "@/components/ui/switch"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { invoke, normalizeSnapshot, subscribe, type Snapshot } from "@/bridge"
import { NodesPage, useNodeTests, type RunAction } from "@/pages/nodes"
import { ManagementPage } from "@/pages/management"
import { cn } from "@/lib/utils"
import fastSVG from "../../internal/brand/assets/app-fast.svg?raw"
import normalSVG from "../../internal/brand/assets/app-normal.svg?raw"
import slowSVG from "../../internal/brand/assets/app-slow.svg?raw"
import idleSVG from "../../internal/brand/assets/app-disconnected.svg?raw"
import connectingSVG from "../../internal/brand/assets/app-connecting.svg?raw"
import { applyAccent } from "@/lib/accent"
import { smoothLogo } from "@/lib/smooth-logo"

const nav = [
  { label: "连接工作台", id: "nodes", icon: Server, items: [{ id: "nodes", label: "代理节点" }] },
  { label: "订阅管理", id: "subscriptions", icon: Layers3, items: [{ id: "subscriptions", label: "订阅管理" }] },
  { label: "路由策略", id: "groups", icon: GitBranch, items: [{ id: "groups", label: "代理组与覆写" }, { id: "rules", label: "路由规则" }] },
  { label: "连接监控", id: "connections", icon: Activity, items: [{ id: "connections", label: "实时连接" }, { id: "logs", label: "运行日志" }, { id: "tools", label: "诊断工具" }] },
  { label: "系统设置", id: "settings", icon: Settings2, items: [{ id: "settings", label: "常规与外观" }, { id: "cores", label: "内核管理" }, { id: "updates", label: "客户端更新" }, { id: "backups", label: "本地备份" }] },
]

const errorText = (error: unknown) =>
  (typeof error === "string" ? error : error instanceof Error ? error.message : "本地操作未完成")
    .replace(/^ipc (?:POST|GET) \/v1\/[\w/-]+ \(\d{3}\):\s*/i, "")

function useAppearance(s: Snapshot | null) {
  const [systemDark, setDark] = useState(() => window.matchMedia("(prefers-color-scheme: dark)").matches)
  useEffect(() => {
    const q = window.matchMedia("(prefers-color-scheme: dark)")
    const fn = () => setDark(q.matches)
    q.addEventListener("change", fn)
    return () => q.removeEventListener("change", fn)
  }, [])
  useEffect(() => {
    const settings = s?.settings
    const dark = settings?.theme_mode === "dark" || ((!settings || settings.theme_mode === "system") && systemDark)
    const el = document.documentElement
    el.classList.toggle("dark", dark)
    el.dataset.style = ["classic", "glass", "modern", "aurora"].includes(settings?.visual_style ?? "")
      ? settings!.visual_style
      : "modern"
    el.dataset.motion = settings?.reduce_motion ? "reduced" : "normal"
    el.style.fontSize = `${14 * Math.max(1, Math.min(1.5, (settings?.text_scale_percent || 100) / 100))}px`
    applyAccent(el, settings?.accent_color, dark)
    // User-selected family is a local installed-font name, never an imported
    // stylesheet or URL. Quote it as one CSS string; system fallback is fixed.
    const family = settings?.ui_font_family?.trim()
    if (
      settings?.ui_font_mode === "custom" &&
      family &&
      family.length <= 160 &&
      !/[\u0000-\u001f\u007f]/.test(family)
    ) {
      const quoted = '"' + family.replaceAll("\\", "\\\\").replaceAll('"', '\\"') + '"'
      el.style.setProperty("--interface-font", quoted + ", system-ui, sans-serif")
    } else {
      el.style.removeProperty("--interface-font")
    }
  }, [
    s?.settings.theme_mode,
    s?.settings.visual_style,
    s?.settings.reduce_motion,
    s?.settings.text_scale_percent,
    s?.settings.accent_color,
    s?.settings.ui_font_family,
    s?.settings.ui_font_mode,
    systemDark,
  ])
}

function coreName(kind: string) {
  return kind === "xray" ? "Xray" : kind === "mihomo" ? "Mihomo" : kind
}

function coreLabel(status: Snapshot["status"]) {
  const primary = coreName(status.core_type) || "代理内核"
  return status.transport_core ? `${primary} + ${coreName(status.transport_core)}` : primary
}

function CoreStatus({ snapshot }: { snapshot: Snapshot | null }) {
  const status = snapshot?.status_verified ? snapshot.status : null
  const state = !status ? "unknown" : status.running ? "running" : "stopped"
  const label = !status ? "状态待核实" : status.running ? "运行中" : "未运行"
  const name = status?.running ? coreLabel(status) : "代理内核"
  const version = status?.running && status.core_version && status.core_version !== "unknown"
    ? ` ${status.core_version}` : ""
  const detail = status?.running ? `${coreName(status.core_type)}${version} · 本地端口 ${status.mixed_port}` : ""
  return (
    <div className="sidebar-footer" role="status" data-state={state}
      title={[`${name} · ${label}`, detail].filter(Boolean).join("\n")}
      aria-label={`内核状态，${name}，${label}`}>
      <span className="core-icon" aria-hidden><Cpu /></span>
      <div className="core-copy">
        <strong>{name}</strong>
        <span>{label}{status?.running && status.mixed_port > 0 && ` · :${status.mixed_port}`}</span>
      </div>
    </div>
  )
}

function NetworkBar({
  snapshot,
  pending,
  run,
  selectedId,
}: {
  snapshot: Snapshot
  pending: string
  run: RunAction
  selectedId: number
}) {
  const s = snapshot.status
  const verified = snapshot.status_verified === true
  const [tunConfirm, setTunConfirm] = useState(false)
  const [modePending, setModePending] = useState("")
  const hasNodes = snapshot.profiles.length > 0
  const canConnect = verified && (s.running || s.core_external || hasNodes)
  const selected =
    snapshot.profiles.find((p) => p.id === selectedId) ||
    snapshot.profiles.find((p) => p.id === snapshot.settings.active_profile_id) ||
    snapshot.profiles[0]
  const canSwitchSelected =
    verified && s.running && !s.core_external && !!selected && selected.id !== s.active_profile_id

  const route = s.running ? s.active_routing_id : snapshot.settings.active_routing_id
  const modes = [
    { label: "规则", key: "rule", name: "绕过中国大陆" },
    { label: "全局", key: "global", name: "全局代理" },
    { label: "直连", key: "direct", name: "直连模式" },
  ]
  const currentMode = s.core_external
    ? s.core_mode
    : modes.find(
        (m) =>
          snapshot.routing_profiles.find(
            (p) => p.name === m.name || (m.key === "rule" && p.name === "规则模式")
          )?.id === route
      )?.key

  const systemReason = !verified ? "状态待核实" : !s.running && !s.system_proxy ? "连接节点后可开启" : null
  const needsAdmin = s.windows_tun_access === "standard"
  const tunReason = (() => {
    if (!verified) return "状态待核实"
    if (s.tun_state === "restore_failed") return "路由恢复未确认"
    if (s.tun_enabled) return null
    if (s.core_external) return "请改用节点连接"
    if (!s.running) return "连接节点后可开启"
    if (snapshot.settings.allow_lan) return "需先关闭局域网共享"
    if (s.transport_core === "xray") {
      if (!s.windows_tun_access) return "此版本暂不支持 Xray 节点开启 TUN"
      if (!snapshot.settings.xray_interface) return "请先选择节点出口网卡"
      if (s.xray_tun_block) return s.xray_tun_block
    }
    return null
  })()

  const setMode = async (m: (typeof modes)[number]) => {
    setModePending(m.key)
    try {
      if (s.core_external) {
        await run("切换代理模式", () => invoke("SetNativeCoreMode", m.key))
      } else {
        const p = snapshot.routing_profiles.find(
          (p) => p.name === m.name || (m.key === "rule" && p.name === "规则模式")
        )
        if (p) await run("切换代理模式", () => invoke("SelectRouting", p.id))
      }
    } finally {
      setModePending("")
    }
  }

  const connect = () =>
    void run(s.running || s.core_external ? "断开连接" : "连接节点", () =>
      s.running || s.core_external ? invoke("StopCore") : invoke("StartProfile", selected?.id || 0)
    )

  const switchNode = () => {
    if (!selected) return
    void run("切换节点", () => invoke("StartProfile", selected.id))
  }

  const changeTun = (next: boolean) => {
    if (next) setTunConfirm(true)
    else void run("恢复 TUN", () => invoke("SetProxyMode", { tun_enabled: false }))
  }

  const tunName = snapshot.capabilities.default_tun_name ? snapshot.settings.tun_interface_name : ""
  const takeoverActive = verified && s.running && (s.system_proxy || s.tun_enabled)

  return (
    <header className="network-header" aria-label="网络控制台">
      <div className="connection-line">
        <div className="connection-signal" data-running={verified && s.running}>
          <span className="signal-ring">
            <Power />
          </span>
        </div>
        <div className="connection-copy">
          <div className="flex items-center gap-2 flex-wrap">
            <strong>{!verified ? "状态待核实" : s.running ? "代理核心运行中" : "代理未连接"}</strong>
            <span className={cn("connection-badge", verified && s.running ? "online" : "")}>
              {!verified ? "未知" : s.running ? "运行中" : "待机"}
            </span>
            {verified && s.running && !takeoverActive && (
              <span className="connection-badge warn" title="当前仅监听本地混合端口，开启系统代理或 TUN 后浏览器与系统流量才会自动经过代理">
                仅本地端口 :{s.mixed_port || snapshot.settings.mixed_port}
              </span>
            )}
          </div>
          <div className="connection-detail-row">
            <span className="connection-detail">
              {s.running
                ? `${s.active_name || s.core_type}${canSwitchSelected ? ` · 已选「${selected.name}」可一键切换` : ""}`
                : selected
                  ? `就绪节点：${selected.name}`
                  : "请先导入分享链接或添加订阅"}
            </span>
            {verified && s.running && (
              <>
                <span aria-hidden="true" className="text-muted-foreground/50 text-xs">·</span>
                <span className="connection-detail" title={s.connectivity_detail}>
                  {s.connectivity_state === "verified"
                    ? `检测目标可达 · ${s.connectivity_latency_ms || 0} ms`
                    : s.connectivity_state === "failed"
                      ? "检测失败 · 本地核心仍在运行"
                      : "远端连通性未检测"}
                </span>
              </>
            )}
          </div>
        </div>
        <div className="connection-actions">
          {verified && s.running && (
            <Button
              size="sm"
              variant="outline"
              disabled={!!pending}
              onClick={() => void run("检测连接", () => invoke("CheckConnection"))}
            >
              检测连接
            </Button>
          )}
          {s.running && (
            <span className="core-label">
              {coreLabel(s)} :{s.mixed_port}
            </span>
          )}
          {canSwitchSelected && (
            <Button size="default" disabled={!!pending} onClick={switchNode} title={`切换到 ${selected.name}`}>
              <ArrowRightLeft />
              切换节点
            </Button>
          )}
          <Button
            className="connect-button"
            variant={s.running && verified ? "outline" : "default"}
            disabled={!!pending || !canConnect}
            onClick={connect}
          >
            <Power />
            {s.running || s.core_external ? "断开" : "连接"}
          </Button>
        </div>
      </div>

      <div className="network-controls">
        <div className="mode-control">
          <span className="control-caption">代理模式</span>
          <div className="mode-segment" role="group" aria-label="代理模式">
            {modes.map((m) => {
              const available =
                verified &&
                (s.core_external
                  ? s.core_modes_available
                  : snapshot.routing_profiles.some(
                      (p) => p.name === m.name || (m.key === "rule" && p.name === "规则模式")
                    ))
              return (
                <button
                  key={m.key}
                  type="button"
                  aria-pressed={verified && currentMode === m.key}
                  aria-label={m.label}
                  disabled={!!pending || !available}
                  className={cn(
                    currentMode === m.key && verified && "selected",
                    modePending === m.key && "pending"
                  )}
                  onClick={() => void setMode(m)}
                >
                  {m.label}
                </button>
              )
            })}
          </div>
          {!currentMode && verified && <span className="control-note">自定义 / 未提供模式</span>}
        </div>

        <div className="access-control" data-active={verified && s.system_proxy} title={systemReason || "系统代理"}>
          <div className="access-icon">
            <Monitor />
          </div>
          <div className="access-text">
            <label htmlFor="system-proxy">系统代理</label>
            <small>{systemReason || (s.system_proxy ? `已接管 · 端口 ${s.mixed_port}` : "未接管系统浏览器流量")}</small>
          </div>
          <Switch
            id="system-proxy"
            aria-label="系统代理"
            checked={s.system_proxy}
            disabled={!!pending || !!systemReason}
            onCheckedChange={(next) =>
              void run("切换系统代理", () => invoke("SetProxyMode", { system_proxy: next }))
            }
          />
        </div>

        <div className="access-control" data-active={verified && s.tun_enabled} title={tunReason || "TUN 模式"}>
          <div className="access-icon">
            <Shield />
          </div>
          <div className="access-text">
            <label htmlFor="tun-mode">TUN 模式</label>
            <small className={cn(s.tun_state === "restore_failed" && "text-destructive")}>
              {tunReason || (s.tun_enabled ? `已接管 ${tunName || "虚拟网卡"} · ${snapshot.settings.tun_stack}` : needsAdmin ? "需要管理员权限 · 查看说明" : "未启用虚拟网卡接管")}
            </small>
          </div>
          {s.tun_state === "restore_failed" && verified ? (
            <Button size="sm" variant="outline" disabled={!!pending} onClick={() => changeTun(false)}>
              恢复
            </Button>
          ) : (
            <Switch
              id="tun-mode"
              aria-label="TUN 模式"
              checked={s.tun_enabled}
              disabled={!!pending || !!tunReason}
              onCheckedChange={changeTun}
            />
          )}
        </div>
      </div>

      <Dialog open={tunConfirm} onOpenChange={setTunConfirm}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{needsAdmin ? "开启 TUN 需要管理员权限" : "启用 TUN 模式"}</DialogTitle>
            <DialogDescription>
              {s.windows_tun_access && "Velora 已内置 Wintun，无需另装后台服务。请先关闭其他软件的 TUN。"}
              {needsAdmin
                ? "请从托盘完全退出 Velora，右键 velora.exe，选择「以管理员身份运行」，连接节点后再开启 TUN。只用系统代理时不需要管理员权限。"
                : <>开启后将创建虚拟网卡{tunName && `「${tunName}」`}，接管系统路由与 DNS。请确认已授予系统网络权限。</>}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setTunConfirm(false)}>
              {needsAdmin ? "知道了" : "取消"}
            </Button>
            {!needsAdmin && <Button
              disabled={!!pending || !!tunReason || s.tun_enabled}
              onClick={() => {
                setTunConfirm(false)
                void run("启用 TUN", () => invoke("SetProxyMode", { tun_enabled: true }))
              }}
            >
              确认启用
            </Button>}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </header>
  )
}

function UnavailableNetworkBar() {
  return (
    <header className="network-header" aria-label="网络控制台">
      <div className="connection-line">
        <div className="connection-signal">
          <span className="signal-ring">
            <Power />
          </span>
        </div>
        <div className="connection-copy">
          <div className="flex items-center gap-2">
            <strong>状态待核实</strong>
            <span className="connection-badge">未知</span>
          </div>
          <span className="connection-detail">正在连接本地守护进程…</span>
        </div>
        <Button className="connect-button" disabled>
          <Power />
          连接
        </Button>
      </div>
      <div className="network-controls">
        <div className="mode-control">
          <span className="control-caption">代理模式</span>
          <div className="mode-segment" role="group" aria-label="代理模式">
            {["规则", "全局", "直连"].map((label) => (
              <button key={label} aria-label={label} type="button" disabled>
                {label}
              </button>
            ))}
          </div>
        </div>
        <div className="access-control">
          <div className="access-icon">
            <Monitor />
          </div>
          <div className="access-text">
            <label htmlFor="system-proxy">系统代理</label>
            <small>状态待核实</small>
          </div>
          <Switch id="system-proxy" aria-label="系统代理" disabled />
        </div>
        <div className="access-control">
          <div className="access-icon">
            <Shield />
          </div>
          <div className="access-text">
            <label htmlFor="tun-mode">TUN 模式</label>
            <small>状态待核实</small>
          </div>
          <Switch id="tun-mode" aria-label="TUN 模式" disabled />
        </div>
      </div>
    </header>
  )
}

// Use the owner's original artwork including its padding, expressions and
// square viewBox. Only the two paint values change for the monochrome theme.
function monochromeLogo(svg: string) {
  const themed = svg.replaceAll("url(#gradient)", "#181818").replaceAll("#1E293B", "#181818")
  return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(themed)
}

const [brandFast, brandNormal, brandSlow, brandIdle, brandConnecting] =
  [fastSVG, normalSVG, slowSVG, idleSVG, connectingSVG].map(monochromeLogo)

function BrandImage({ snapshot, pending }: { snapshot: Snapshot | null; pending: string }) {
  const s = snapshot?.status
  const verified = snapshot?.status_verified === true
  const active = verified && s?.running
  const latency = s?.active_latency_ms || 0
  const asset =
    pending === "连接节点" || pending === "切换节点"
      ? brandConnecting
      : !active
        ? brandIdle
        : latency > 0 && latency < 120
          ? brandFast
          : latency >= 260
            ? brandSlow
            : brandNormal
  const logo = useRef<HTMLImageElement>(null)
  useLayoutEffect(() => {
    if (logo.current) return smoothLogo(logo.current, asset)
  }, [asset])
  return <img ref={logo} className="brand-image" src={asset} alt="" />
}

function WindowChrome({ currentLabel, onError }: { currentLabel: string; onError: (s: string) => void }) {
  const [maximized, setMaximized] = useState(false)
  const sync = useCallback(async () => {
    try {
      if (window.runtime?.WindowIsMaximised) setMaximized(await window.runtime.WindowIsMaximised())
    } catch {
      /* A failed read must not invent a maximized state. */
    }
  }, [])
  useEffect(() => {
    void sync()
    const timer = window.setInterval(() => void sync(), 1500)
    window.addEventListener("resize", sync)
    window.addEventListener("focus", sync)
    return () => {
      window.clearInterval(timer)
      window.removeEventListener("resize", sync)
      window.removeEventListener("focus", sync)
    }
  }, [sync])
  const minimize = () => {
    if (window.runtime?.WindowMinimise) window.runtime.WindowMinimise()
    else onError("桌面窗口控制尚未就绪")
  }
  const maximize = () => {
    if (window.runtime?.WindowToggleMaximise) {
      window.runtime.WindowToggleMaximise()
      window.setTimeout(() => void sync(), 140)
    } else onError("桌面窗口控制尚未就绪")
  }
  return (
    <header className="workspace-top window-chrome">
      <div className="chrome-drag" onDoubleClick={maximize} data-testid="window-drag">
        <strong className="chrome-product">Velora</strong>
        {currentLabel && (
          <>
            <span className="chrome-divider">/</span>
            <span className="chrome-page">{currentLabel}</span>
          </>
        )}
      </div>
      <div className="window-controls" aria-label="窗口控制">
        <button type="button" title="最小化" aria-label="最小化" onClick={minimize}>
          <Minus />
        </button>
        <button
          type="button"
          title={maximized ? "还原窗口" : "最大化"}
          aria-label={maximized ? "还原窗口" : "最大化"}
          onClick={maximize}
        >
          {maximized ? <Copy /> : <Square />}
        </button>
        <button
          type="button"
          className="window-close"
          title="关闭窗口"
          aria-label="关闭窗口"
          onClick={() => void invoke("CloseWindow").catch((e) => onError(errorText(e)))}
        >
          <X />
        </button>
      </div>
    </header>
  )
}

export function App() {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null)
  const [loadError, setLoadError] = useState("")
  const [notice, setNotice] = useState("")
  const [pending, setPending] = useState("")
  const [page, setPage] = useState("nodes")
  const [networkShortcut, setNetworkShortcut] = useState(false)
  const [nodeGroup, setNodeGroup] = useState(0)
  const [collapsed, setCollapsed] = useState(false)
  const [selectedId, setSelectedId] = useState(0)
  const inFlight = useRef<Promise<void> | null>(null)
  const busy = useRef(false)

  const refresh = useCallback(async () => {
    if (inFlight.current) await inFlight.current
    if (inFlight.current) return inFlight.current
    const request = (async () => {
      try {
        const safe = normalizeSnapshot(await invoke<Snapshot>("Snapshot"))
        setSnapshot(safe)
        setLoadError("")
      } catch (e) {
        setLoadError(errorText(e))
        setSnapshot((prev) =>
          prev ? { ...prev, status_verified: false, status_error: "无法刷新本地状态" } : null
        )
      }
    })()
    inFlight.current = request
    try {
      await request
    } finally {
      if (inFlight.current === request) inFlight.current = null
    }
  }, [])

  useEffect(() => {
    void refresh()
    let timer = 0
    const onState = () => {
      window.clearTimeout(timer)
      timer = window.setTimeout(() => void refresh(), 100)
    }
    let cleanup = subscribe("veyra:state", onState)
    const fallback = window.setInterval(() => {
      void refresh()
      if (!window.runtime?.EventsOn) {
        cleanup()
        cleanup = subscribe("veyra:state", onState)
      }
    }, 3000)
    return () => {
      cleanup()
      window.clearTimeout(timer)
      window.clearInterval(fallback)
    }
  }, [refresh])

  useAppearance(snapshot)
  const nodeTests = useNodeTests(snapshot, refresh)

  const run: RunAction = async (name, task) => {
    if (busy.current) return false
    busy.current = true
    setPending(name)
    setNotice("")
    try {
      await task()
      await refresh()
      return true
    } catch (e) {
      setNotice(errorText(e))
      await refresh()
      return false
    } finally {
      busy.current = false
      setPending("")
    }
  }

  const activeSection = nav.find((section) => section.items.some((item) => item.id === page)) || nav[0]
  const activeItem = activeSection.items.find((item) => item.id === page) || activeSection.items[0]

  return (
    <div className={cn("app-shell", collapsed && "collapsed")}>
      <WindowChrome currentLabel={activeItem.label} onError={setNotice} />
      <aside className="sidebar">
        <div className="brand">
          <div className="brand-mark">
            <BrandImage snapshot={snapshot} pending={pending} />
          </div>
          <div className="brand-copy">
            <strong>
              Velora<span>.</span>
            </strong>
          </div>
          <Button
            variant="ghost"
            size="icon-sm"
            className="collapse-control"
            aria-label={collapsed ? "展开侧栏" : "收起侧栏"}
            title={collapsed ? "展开侧栏" : "收起侧栏"}
            onClick={() => setCollapsed(!collapsed)}
          >
            {collapsed ? <ChevronRight /> : <PanelLeft />}
          </Button>
        </div>

        <nav className="nav-scroll" aria-label="应用导航">
          <div className="nav-section">
            {nav.map((section) => {
              const badge =
                section.id === "nodes"
                  ? snapshot?.profiles.length
                  : section.id === "subscriptions"
                    ? snapshot?.groups.filter((g) => g.type === "subscription").length || undefined
                    : section.id === "connections" && snapshot?.status.running
                      ? snapshot?.status.active_conns
                      : undefined
              return (
                <button
                  key={section.id}
                  type="button"
                  title={section.label}
                  aria-current={activeSection.id === section.id ? "page" : undefined}
                  aria-label={section.label}
                  className={cn("nav-item", activeSection.id === section.id && "active")}
                  onClick={() => { setNetworkShortcut(false); setPage(section.id) }}
                >
                  <section.icon aria-hidden />
                  <span>{section.label}</span>
                  {badge !== undefined && badge > 0 && <small>{badge}</small>}
                </button>
              )
            })}
          </div>
        </nav>

        <CoreStatus snapshot={snapshot} />
      </aside>

      <main className="main-shell">
        {page === "nodes" && (snapshot ? (
          <NetworkBar snapshot={snapshot} pending={pending} run={run} selectedId={selectedId} />
        ) : (
          <UnavailableNetworkBar />
        ))}

        {(notice || snapshot?.status_error || loadError) && (
          <div role="alert" className="alert-banner">
            <CircleAlert className="size-4 shrink-0" />
            <span>{notice || snapshot?.status_error || loadError}</span>
            {page === "nodes" && snapshot?.status_verified && !snapshot.status.running &&
              /本地端口|出口网卡|新节点验证失败|HTTPS 检测/.test(notice) && (
              <Button size="sm" variant="outline" onClick={() => {
                setNotice("")
                setNetworkShortcut(true)
                setPage("settings")
              }}>调整网络</Button>
            )}
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                setNotice("")
                void refresh()
              }}
            >
              刷新
            </Button>
          </div>
        )}

        {pending && (
          <div role="status" className="pending-bar">
            <LoaderCircle className="size-4 animate-spin" aria-hidden />
            <small>{pending}…</small>
          </div>
        )}

        <div className="workspace-scroll">
          {activeSection.items.length > 1 && (
            <nav className="section-tabs" aria-label="当前工作区">
              {activeSection.items.map((item) => (
                <button
                  type="button"
                  key={item.id}
                  aria-current={page === item.id ? "page" : undefined}
                  className={cn("section-tab", page === item.id && "active")}
                  onClick={() => setPage(item.id)}
                >
                  {item.label}
                </button>
              ))}
            </nav>
          )}

          {!snapshot ? (
            <div className="loading-view surface">
              <div className="empty-icon">
                <Server />
              </div>
              <h2>正在连接本地服务</h2>
              <p>{loadError || "等待守护进程返回实际状态。"}</p>
              <Button variant="outline" onClick={() => void refresh()}>
                <RefreshCw />
                重试
              </Button>
            </div>
          ) : page === "nodes" ? (
            <NodesPage
              initialGroup={nodeGroup}
              snapshot={snapshot}
              run={run}
              tests={nodeTests}
              pending={!!pending}
              onNavigate={setPage}
              selectedId={selectedId || snapshot.status.active_profile_id || snapshot.settings.active_profile_id}
              setSelectedId={setSelectedId}
            />
          ) : (
            <div className="management-content">
              <ManagementPage
                page={page}
                networkShortcut={networkShortcut}
                snapshot={snapshot}
                refresh={refresh}
                onOpenGroup={(id) => {
                  setNodeGroup(id)
                  setPage("nodes")
                }}
              />
            </div>
          )}
        </div>
      </main>
    </div>
  )
}

import { useErrorToast, usePendingToast, useToast } from "@/components/ui/toast"
import { startTransition, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react"
import {
  Activity, ChevronRight, GitBranch, Home, Layers3,
  PanelLeft, RefreshCw, Server, Settings2,
} from "lucide-react"
import { Progress } from "@/components/ui/progress"
import { Button } from "@/components/ui/button"
import { CoreStatus, NetworkBar, UnavailableNetworkBar } from "@/components/network-bar"
import { WindowChrome } from "@/components/window-chrome"
import { invoke, normalizeSnapshot, subscribe, type Snapshot } from "@/bridge"
import { applyAccent } from "@/lib/accent"
import { cleanIPCError } from "@/lib/format"
import { usePageVisible } from "@/lib/page-visible"
import { smoothLogo } from "@/lib/smooth-logo"
import { cn } from "@/lib/utils"
import { NodesPage, useNodeTests, type RunAction } from "@/pages/nodes"
import { ManagementPage } from "@/pages/management"
import fastSVG from "../../internal/brand/assets/app-fast.svg?raw"
import normalSVG from "../../internal/brand/assets/app-normal.svg?raw"
import slowSVG from "../../internal/brand/assets/app-slow.svg?raw"
import idleSVG from "../../internal/brand/assets/app-disconnected.svg?raw"
import connectingSVG from "../../internal/brand/assets/app-connecting.svg?raw"

const nav = [
  { label: "首页仪表盘", id: "home", icon: Home, items: [{ id: "home", label: "首页仪表盘" }] },
  { label: "节点管理器", id: "nodes", icon: Server, items: [{ id: "nodes", label: "代理节点" }] },
  { label: "订阅管理", id: "subscriptions", icon: Layers3, items: [{ id: "subscriptions", label: "订阅管理" }] },
  { label: "路由策略", id: "groups", icon: GitBranch, items: [{ id: "groups", label: "代理组与覆写" }, { id: "rules", label: "路由规则" }] },
  { label: "连接监控", id: "connections", icon: Activity, items: [{ id: "connections", label: "实时连接" }, { id: "logs", label: "运行日志" }, { id: "tools", label: "诊断工具" }] },
  { label: "系统设置", id: "settings", icon: Settings2, items: [{ id: "settings", label: "常规与外观" }, { id: "cores", label: "内核管理" }, { id: "updates", label: "客户端更新" }, { id: "backups", label: "本地备份" }] },
]

function useAppearance(s: Snapshot | null) {
  const [systemDark, setDark] = useState(() => window.matchMedia("(prefers-color-scheme: dark)").matches)
  useEffect(() => {
    const q = window.matchMedia("(prefers-color-scheme: dark)")
    const fn = () => setDark(q.matches)
    q.addEventListener("change", fn)
    return () => q.removeEventListener("change", fn)
  }, [])
  useLayoutEffect(() => {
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

export function App() {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null)
  const [loadError, setLoadError] = useState("")
  const { show, setError } = useToast()
  const { show: showStatus } = useToast()
  const [pending, setPending] = useState("")
  const [page, selectPage] = useState("home")
  const workspace = useRef<HTMLDivElement>(null)
  const setPage = (next: string) => startTransition(() => selectPage(next))
  useLayoutEffect(() => { workspace.current?.scrollTo(0, 0) }, [page])
  const visible = usePageVisible()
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
        setLoadError(cleanIPCError(e))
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
    if (!visible) return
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
  }, [refresh, visible])

  useAppearance(snapshot)
  const nodeTests = useNodeTests(snapshot, refresh)

  const { show: progress } = useToast()
  const batch = nodeTests.testProgress
  useEffect(() => {
    if (!batch) return
    const percent = Math.floor(100 * batch.done / batch.total)
    const running = batch.done < batch.total
    progress({kind: running ? "pending" : "success", persistent: running, body: (
      <div className="test-progress">
        <div className="test-progress-info">
          <span className="test-progress-title">
            {batch.mode === "tcp" ? "TCP 握手" : "URL 测速"}{!running && "完成"}
            <strong>{batch.done}/{batch.total}</strong>
          </span>
          <span className="text-success">{batch.passed} 通过</span>
          <span className={batch.done > batch.passed ? "text-destructive" : undefined}>
            {batch.done - batch.passed} 失败
          </span>
          <strong className="test-percent">{percent}%</strong>
        </div>
        <Progress aria-label="节点测速进度" value={percent} />
      </div>
    )})
  }, [batch, progress])

  const lists = snapshot?.status.rule_sets
  const updating = useRef(false)
  const { setMessage: ruleFeedback } = useToast()
  useErrorToast(lists?.error ?? "")
  usePendingToast(lists?.updating ? "正在更新本地规则集…" : "")
  useEffect(() => {
    if (updating.current && lists && !lists.updating && !lists.error) {
      ruleFeedback("本地规则集已更新，共 " + lists.lists.reduce((sum, item) => sum + item.count, 0).toLocaleString() + " 条")
    }
    updating.current = !!lists?.updating
  }, [lists, ruleFeedback])
  usePendingToast(pending && pending + "…")
  const statusError = loadError || snapshot?.status_error
  useEffect(() => {
    if (!statusError) return
    showStatus({kind: "error", body: statusError, persistent: true, action: {label: "刷新", run: () => void refresh()}})
    return () => showStatus()
  }, [statusError, showStatus, refresh])

  const run: RunAction = async (name, task) => {
    if (busy.current) return false
    busy.current = true
    setPending(name)
    show()
    try {
      await task()
      await refresh()
      return true
    } catch (e) {
      const body = cleanIPCError(e)
      const network = (page === "nodes" || page === "home") && snapshot?.status_verified && !snapshot.status.running &&
        /本地端口|出口网卡|新节点验证失败|HTTPS 检测/.test(body)
      show({
        kind: "error", body,
        action: network ? { label: "调整网络", run: () => startTransition(() => {
          setNetworkShortcut(true)
          selectPage("settings")
        }) } : { label: "刷新", run: () => void refresh() },
      })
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
      <WindowChrome currentLabel={activeItem.label} status={snapshot?.status_verified ? snapshot.status : undefined} onError={setError} />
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
                  onClick={() => startTransition(() => { setNetworkShortcut(false); selectPage(section.id) })}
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

      <Suspense fallback={null}>
      <main className="main-shell">
        {page === "home" && (snapshot ? (
          <NetworkBar snapshot={snapshot} pending={pending} run={run} selectedId={selectedId} />
        ) : (
          <UnavailableNetworkBar />
        ))}

        <div className="workspace-scroll" ref={workspace}>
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
              <p>等待守护进程返回实际状态。</p>
              <Button variant="outline" onClick={() => void refresh()}>
                <RefreshCw />
                重试
              </Button>
            </div>
          ) : page === "nodes" || page === "home" ? (
            <NodesPage
              key={page}
              home={page === "home"}
              initialGroup={page === "nodes" ? nodeGroup : 0}
              snapshot={snapshot}
              run={run}
              tests={nodeTests}
              pending={!!pending}
              onNavigate={setPage}
              selectedId={snapshot.profiles.some((p) => p.id === selectedId) ? selectedId : snapshot.status.active_profile_id || snapshot.settings.active_profile_id || snapshot.profiles[0]?.id || 0}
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
      </Suspense>
    </div>
  )
}

import { useState } from "react"
import { ArrowRightLeft, Cpu, Monitor, Power, Radio, Shield, PowerCircle } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Switch } from "@/components/ui/switch"
import { invoke, type Snapshot } from "@/bridge"
import type { RunAction } from "@/pages/nodes"
import { protocolLabel } from "@/pages/nodes/node-tests"
import { cn } from "@/lib/utils"

export function coreName(kind: string) {
  return kind === "xray" ? "Xray" : kind === "mihomo" ? "Mihomo" : kind
}

export function coreLabel(status: Snapshot["status"]) {
  const primary = coreName(status.core_type) || "代理内核"
  return status.transport_core ? `${primary} + ${coreName(status.transport_core)}` : primary
}

export function CoreStatus({ snapshot }: { snapshot: Snapshot | null }) {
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

export function NetworkBar({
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
  const [tunConfirm, setTunConfirm] = useState<"preselect" | "enable" | null>(null)
  const [modePending, setModePending] = useState("")
  const hasNodes = snapshot.profiles.length > 0
  const canConnect = verified && (s.running || s.core_external || (hasNodes && s.tun_state !== "restore_failed"))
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

  const systemReason = !verified ? "状态待核实" : !s.running && !s.system_proxy
    ? snapshot.settings.auto_set_system_proxy ? "连接节点时自动开启" : "连接节点后可开启"
    : null
  const needsAdmin = s.windows_tun_access === "standard"
  const preselect = verified && !s.running && !s.core_external && !s.tun_enabled && (!s.tun_state || s.tun_state === "off")
  const tunChecked = verified && (preselect ? !!s.tun_on_connect : s.tun_enabled)
  const confirmingPreference = tunConfirm === "preselect"
  const explainAdmin = needsAdmin && !confirmingPreference
  const tunReason = (() => {
    if (!verified) return "状态待核实"
    if (s.tun_state === "restore_failed") return "路由恢复未确认"
    if (s.tun_enabled) return null
    if (s.core_external) return "请改用节点连接"
    if (!s.running && !preselect) return "等待 TUN 恢复"
    if (snapshot.settings.allow_lan && !tunChecked) return "需先关闭局域网共享"
    if (preselect) return null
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

  const applyTun = (next: boolean) => {
    if (preselect) {
      void run(next ? "预选 TUN" : "取消预选 TUN", () => invoke("SetProxyMode", { tun_on_connect: next }))
    } else {
      void run(next ? "启用 TUN" : "恢复 TUN", () => invoke("SetProxyMode", { tun_enabled: next }))
    }
  }

  const tunName = snapshot.capabilities.default_tun_name ? snapshot.settings.tun_interface_name : ""
  const tunDNS = snapshot.settings.tun_fake_ip ? "Fake-IP" : "真实 IP"
  const tunHint = (() => {
    if (tunReason) return tunReason
    if (s.tun_enabled) return `${tunDNS} · 已接管 ${tunName || "虚拟网卡"}`
    if (preselect) {
      if (!tunChecked) return "可在连接前预选"
      if (snapshot.settings.allow_lan) return "已预选 · 需关闭局域网共享"
      return needsAdmin ? "已预选 · 需管理员权限" : "已预选 · 连接时启用"
    }
    return needsAdmin ? "需要管理员权限 · 查看说明" : "未开启"
  })()
  const running = verified && s.running
  const nodeName = !verified ? "状态待核实" : running
    ? s.active_name || coreLabel(s)
    : selected?.name || "代理未连接"
  const current = running ? snapshot.profiles.find((p) => p.id === s.active_profile_id) : selected
  const protocol = verified && (current ? protocolLabel(current) : s.active_protocol?.toUpperCase())
  const address = running ? s.active_address : selected ? selected.address + ":" + selected.port : ""
  const status = !verified ? "状态待核实" : !running ? "未连接" : s.connectivity_state === "failed"
    ? "检测失败 · 本地核心仍在运行" : s.connectivity_state === "verified" ? "已连接" : "内核运行中"
  const access = !running ? "" : s.tun_enabled && s.system_proxy ? "TUN 与系统代理已接管"
    : s.tun_enabled ? "TUN 已接管"
    : s.system_proxy ? "系统代理已开启"
    : `仅本地端口 :${s.mixed_port || snapshot.settings.mixed_port}`
  const localOnly = running && !s.system_proxy && !s.tun_enabled
  const failed = running && s.connectivity_state === "failed"
  const state = !running ? "idle" : failed ? "failed"
    : s.connectivity_state === "verified" ? "verified" : "running"

  return (
    <header className="network-header" aria-label="网络控制台">
      <section className="connection-line dashboard-panel" data-state={state}>
        <div className="dashboard-title">
          <h2>连接控制中心</h2>
          {running && <Button size="xs" variant="ghost" disabled={!!pending}
            onClick={() => void run("检测连接", () => invoke("CheckConnection"))}>
            <Radio /> 检测连接
          </Button>}
        </div>
        <div className="power-area">
          <button type="button" className="connect-button" disabled={!!pending || !canConnect}
            aria-label={s.running || s.core_external ? "断开" : "连接"} onClick={connect}>
            <Power aria-hidden />
          </button>
          <div className="connection-state">{status}</div>
          <div className="connection-detail-row" title={s.connectivity_detail}>
            {running ? <>
              <span className={cn(localOnly && "local-only")}>{access}</span>
              {!failed && <span>{s.connectivity_state === "verified"
                ? "检测目标可达 · " + (s.connectivity_latency_ms || 0) + " ms" : "远端连通性未检测"}</span>}
            </> : !verified ? "正在核对内核状态" : selected ? "点击一键开启连接" : "导入节点或添加订阅后即可连接"}
          </div>
        </div>
        <div className="connection-copy">
          <div className="dashboard-caption">
            <span>{running ? "当前连接节点" : "当前预选节点"}</span>
            {canSwitchSelected && <button className="switch-node" disabled={!!pending} onClick={switchNode}
              title={"切换到 " + selected.name}><ArrowRightLeft /><span className="truncate">切换到 {selected.name}</span></button>}
          </div>
          <div className="connection-title">
            <strong className="truncate" title={nodeName}>{nodeName}</strong>
            {protocol && <span className="protocol-label">{protocol}</span>}
          </div>
          <div className="connection-address truncate">{verified && address || "—"}</div>
        </div>
      </section>

      <section className="network-controls dashboard-panel">
        <div className="dashboard-title"><h2>代理模式与系统控制</h2></div>
        <div className="mode-control">
          <span className="control-caption">代理模式 <span lang="en">(Proxy Mode)</span></span>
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
          {!currentMode && verified && <span className="control-note">{s.routing_name || "自定义"}</span>}
        </div>

        <div className="access-control" data-active={verified && s.system_proxy} title={systemReason || "系统代理"}>
          <div className="access-icon">
            <Monitor />
          </div>
          <div className="access-text">
            <label htmlFor="system-proxy">系统代理</label>
            <small>{systemReason || (s.system_proxy ? `已开启 · 端口 ${s.mixed_port}` : "未开启")}</small>
          </div>
          <Switch
            id="system-proxy"
            aria-label="系统代理"
            checked={verified && s.system_proxy}
            disabled={!!pending || !!systemReason}
            onCheckedChange={(next) =>
              void run("切换系统代理", () => invoke("SetProxyMode", { system_proxy: next }))
            }
          />
        </div>

        <div className="access-control" data-active={verified && s.tun_enabled} title={`${tunHint} · ${snapshot.settings.tun_stack}`}>
          <div className="access-icon">
            <Shield />
          </div>
          <div className="access-text">
            <label htmlFor="tun-mode">TUN 模式</label>
            <small id="tun-hint" className={cn(s.tun_state === "restore_failed" && "text-destructive")}>
              {tunHint}
            </small>
          </div>
          {s.tun_state === "restore_failed" && verified ? (
            <Button size="sm" variant="outline" disabled={!!pending} onClick={() => applyTun(false)}>
              恢复
            </Button>
          ) : (
            <Switch
              id="tun-mode"
              aria-label="TUN 模式"
              aria-describedby="tun-hint"
              checked={tunChecked}
              disabled={!!pending || !!tunReason}
              onCheckedChange={(next) => next ? setTunConfirm(preselect ? "preselect" : "enable") : applyTun(false)}
            />
          )}
        </div>
        <div className="access-control" data-active={!!snapshot.capabilities.auto_start}>
          <div className="access-icon"><PowerCircle /></div>
          <div className="access-text">
            <label htmlFor="auto-start">开机自启</label>
            {snapshot.capabilities.auto_start === undefined && <small>当前环境不可用</small>}
          </div>
          <Switch id="auto-start" aria-label="开机自启" checked={!!snapshot.capabilities.auto_start}
            disabled={!!pending || snapshot.capabilities.auto_start === undefined}
            onCheckedChange={(next) => void run("保存开机自启设置", () => invoke("SetAutoStart", next))} />
        </div>
      </section>

      <Dialog open={tunConfirm !== null} onOpenChange={(open) => { if (!open) setTunConfirm(null) }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{confirmingPreference ? "预选 TUN 模式" : explainAdmin ? "开启 TUN 需要管理员权限" : "启用 TUN 模式"}</DialogTitle>
            <DialogDescription>
              {!explainAdmin && <>
                {confirmingPreference
                  ? "现在只保存选择。以后连接节点时，TUN 将接管系统路由和 DNS。"
                  : <>将创建虚拟网卡{tunName && `「${tunName}」`}，接管系统路由和 DNS。以后连接节点时也会启用 TUN。</>}
                当前使用{tunDNS}模式。关闭开关即可取消。
              </>}
              {s.windows_tun_access && "Velora 已内置 Wintun，启用前请关闭其他软件的 TUN。"}
              {needsAdmin && "请从托盘退出 Velora，右键 velora.exe，选择「以管理员身份运行」。只用系统代理时无需管理员权限。"}
              {!s.windows_tun_access && "请确认已授予系统网络权限。"}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setTunConfirm(null)}>
              {explainAdmin ? "知道了" : "取消"}
            </Button>
            {!explainAdmin && <Button
              disabled={!!pending || !!tunReason || tunChecked || preselect !== confirmingPreference}
              onClick={() => {
                setTunConfirm(null)
                applyTun(true)
              }}
            >
              {confirmingPreference ? "确认预选" : "确认启用"}
            </Button>}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </header>
  )
}

export function UnavailableNetworkBar() {
  return (
    <header className="network-header" aria-label="网络控制台" aria-busy="true">
      <div className="dashboard-panel" />
      <div className="dashboard-panel" />
    </header>
  )
}

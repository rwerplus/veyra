import { useState } from "react"
import { ArrowRightLeft, Cpu, Monitor, Power, Shield } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Switch } from "@/components/ui/switch"
import { invoke, type Snapshot } from "@/bridge"
import type { RunAction } from "@/pages/nodes"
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
    return needsAdmin ? "需要管理员权限 · 查看说明" : "未启用虚拟网卡接管"
  })()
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
      </div>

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

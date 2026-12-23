import { useEffect, useMemo, useRef, useState } from "react"
import {
  ArrowDown, ArrowUp, ChevronDown, ClipboardPaste, Ellipsis, FolderOpen,
  Gauge, Globe2, Plus, Search, Server, Trash2, Pencil, Power, ListFilter,
  Check, Upload, ArrowUpDown, Copy,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Progress } from "@/components/ui/progress"
import { Label } from "@/components/ui/label"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Textarea } from "@/components/ui/textarea"
import { Choice } from "@/pages/management-form"
import { invoke, type Profile, type Snapshot, type PingResult } from "@/bridge"
import { cn } from "@/lib/utils"

export type RunAction = (name: string, task: () => Promise<unknown>) => Promise<boolean>

export const bytes = (value: number) => {
  const v = Number.isFinite(value) ? Math.max(0, value) : 0
  const units = ["B", "KB", "MB", "GB", "TB"]
  let n = v
  let i = 0
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024
    i++
  }
  return n.toLocaleString("zh-CN", { maximumFractionDigits: i ? 1 : 0 }) + " " + units[i]
}

export const rate = (n: number) => bytes(n) + "/s"
const latency = (n: number) => (n < 0 ? "未测试" : n === 0 ? "失败" : n + " ms")

type Field = { key: string; label: string; kind?: "secret" | "number" | "bool" | "array" | "json"; protocols?: string[] }
const fields: Field[] = [
  { key: "uuid", label: "UUID", kind: "secret", protocols: ["vless", "vmess", "tuic"] },
  { key: "username", label: "用户名", protocols: ["socks", "socks5", "http", "https"] },
  { key: "password", label: "密码", kind: "secret", protocols: ["ss", "trojan", "hy2", "hysteria2", "tuic", "socks", "socks5", "http", "https"] },
  { key: "method", label: "加密方法", protocols: ["ss"] },
  { key: "flow", label: "Flow", protocols: ["vless"] },
  { key: "security", label: "Security", protocols: ["vmess"] },
  { key: "alter_id", label: "Alter ID", kind: "number", protocols: ["vmess"] },
  { key: "network", label: "传输类型", protocols: ["vless", "vmess", "trojan"] },
  { key: "path", label: "Path", protocols: ["vless", "vmess", "trojan"] },
  { key: "host", label: "Host", protocols: ["vless", "vmess", "trojan"] },
  { key: "service_name", label: "gRPC ServiceName", protocols: ["vless", "vmess", "trojan"] },
  { key: "headers", label: "传输 Headers", kind: "json", protocols: ["vless", "vmess", "trojan"] },
  { key: "tls", label: "TLS", kind: "bool" },
  { key: "sni", label: "SNI" },
  { key: "alpn", label: "ALPN（逗号分隔）", kind: "array" },
  { key: "fingerprint", label: "uTLS 指纹" },
  { key: "tls_record_fragment", label: "TLS 记录分片", kind: "bool" },
  { key: "reality", label: "Reality", kind: "bool", protocols: ["vless"] },
  { key: "reality_public_key", label: "Reality 公钥", protocols: ["vless"] },
  { key: "reality_short_id", label: "Reality Short ID", protocols: ["vless"] },
  { key: "server_ports", label: "端口跳跃（逗号分隔）", kind: "array", protocols: ["hy2", "hysteria2"] },
  { key: "hop_interval", label: "跳跃间隔", protocols: ["hy2", "hysteria2"] },
  { key: "obfs", label: "混淆方式", protocols: ["hy2", "hysteria2"] },
  { key: "obfs_password", label: "混淆密码", kind: "secret", protocols: ["hy2", "hysteria2"] },
  { key: "up_mbps", label: "上行 Mbps", kind: "number", protocols: ["hy2", "hysteria2"] },
  { key: "down_mbps", label: "下行 Mbps", kind: "number", protocols: ["hy2", "hysteria2"] },
  { key: "congestion_control", label: "拥塞控制", protocols: ["tuic"] },
  { key: "udp_relay_mode", label: "UDP 转发", protocols: ["tuic"] },
  { key: "zero_rtt", label: "0-RTT 握手", kind: "bool", protocols: ["tuic"] },
]

function parseConfig(raw: string): Record<string, unknown> {
  const parsed: unknown = JSON.parse(raw || "{}")
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error("高级参数必须为 JSON 对象")
  return parsed as Record<string, unknown>
}

function NodeEditor({
  profile,
  groups,
  onClose,
  run,
  pending,
}: {
  profile: Profile
  groups: Snapshot["groups"]
  onClose: () => void
  run: RunAction
  pending: boolean
}) {
  const [draft, setDraft] = useState(profile)
  const [advanced, setAdvanced] = useState(false)
  const [error, setError] = useState("")
  const [headerError, setHeaderError] = useState(false)
  const [raw, setRaw] = useState(profile.config_json || "{}")
  let config: Record<string, unknown> = {}
  try {
    config = parseConfig(raw)
  } catch {
    /* repair through raw editor */
  }
  const setField = (key: string, value: unknown) => {
    try {
      const next = parseConfig(raw)
      if (value === "" || value === undefined) delete next[key]
      else next[key] = value
      delete next.raw_uri
      setRaw(JSON.stringify(next, null, 2))
      setError("")
    } catch {
      setError("请先修复高级参数 JSON")
    }
  }
  const save = async () => {
    try {
      if (headerError && !advanced) throw new Error("Headers 参数尚未通过 JSON 校验")
      if (
        !draft.name.trim() ||
        !draft.address.trim() ||
        !Number.isInteger(draft.port) ||
        draft.port < 1 ||
        draft.port > 65535
      )
        throw new Error("请检查名称、服务器地址及端口")
      const next = parseConfig(raw)
      if (next.insecure === true) throw new Error("安全模式不允许跳过证书验证")
      const ok = await run("保存节点", () => invoke("SaveProfile", { ...draft, config_json: JSON.stringify(next) }))
      if (ok) onClose()
    } catch (e) {
      setError(e instanceof Error ? e.message : "节点参数无效")
    }
  }
  const protocolOptions = Array.from(
    new Set([draft.protocol, "vless", "vmess", "ss", "trojan", "hy2", "tuic", "socks", "http", "https"])
  ).map((p) => ({ value: p, label: p.toUpperCase() }))
  const groupOptions = groups.map((g) => ({ value: String(g.id), label: g.name }))

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !pending) onClose()
      }}
    >
      <DialogContent className="max-h-[88dvh] overflow-auto sm:max-w-[42rem]">
        <DialogHeader>
          <DialogTitle>{profile.id ? "编辑节点" : "新建节点"}</DialogTitle>
          <DialogDescription>填写节点服务器与协议参数，保存前将自动通过本地核心校验。</DialogDescription>
        </DialogHeader>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
          <div className="grid gap-1.5">
            <Label>节点名称</Label>
            <Input
              placeholder="例如：香港 IEPL 01"
              value={draft.name}
              onChange={(e) => setDraft({ ...draft, name: e.target.value })}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>所属分组</Label>
            <Choice
              value={String(draft.group_id)}
              options={groupOptions}
              onChange={(v) => setDraft({ ...draft, group_id: Number(v) })}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>服务器地址</Label>
            <Input
              placeholder="域名或 IP 地址"
              value={draft.address}
              onChange={(e) => setDraft({ ...draft, address: e.target.value })}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>端口</Label>
            <Input
              type="number"
              min={1}
              max={65535}
              value={draft.port}
              onChange={(e) => setDraft({ ...draft, port: Number(e.target.value) })}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>协议类型</Label>
            <Choice
              value={draft.protocol}
              options={protocolOptions}
              onChange={(v) => setDraft({ ...draft, protocol: v })}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>地区标识（可选）</Label>
            <Input
              placeholder="例如 HK / JP / US"
              value={draft.country_code}
              maxLength={8}
              onChange={(e) => setDraft({ ...draft, country_code: e.target.value })}
            />
          </div>
        </div>

        <div className="flex justify-between items-center border-t pt-3">
          <span className="text-sm font-semibold">协议连接参数</span>
          <Button variant="outline" size="sm" onClick={() => setAdvanced(!advanced)}>
            {advanced ? "可视化表单" : "高级 JSON"}
            <ChevronDown />
          </Button>
        </div>

        {advanced ? (
          <Textarea
            className="font-mono text-xs min-h-52"
            spellCheck={false}
            value={raw}
            onChange={(e) => setRaw(e.target.value)}
          />
        ) : (
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            {fields
              .filter((f) => !f.protocols || f.protocols.includes(draft.protocol))
              .map((f) => {
                const val = config[f.key]
                const id = "field-" + f.key
                if (f.kind === "bool")
                  return (
                    <div
                      key={f.key}
                      className="flex items-center justify-between gap-2 border rounded-md bg-muted/25 px-3 py-2"
                    >
                      <Label htmlFor={id} className="cursor-pointer">
                        {f.label}
                      </Label>
                      <Switch id={id} checked={val === true} onCheckedChange={(v) => setField(f.key, v)} />
                    </div>
                  )
                if (f.kind === "array" || f.kind === "json")
                  return (
                    <div key={f.key} className="grid gap-1.5">
                      <Label>{f.label}</Label>
                      <Input
                        defaultValue={
                          f.kind === "array"
                            ? Array.isArray(val)
                              ? val.join(",")
                              : ""
                            : val === undefined
                              ? ""
                              : JSON.stringify(val)
                        }
                        onBlur={(e) => {
                          const v = e.target.value
                          if (f.kind === "json") {
                            try {
                              const h = v ? JSON.parse(v) : undefined
                              if (h !== undefined && (!h || typeof h !== "object" || Array.isArray(h)))
                                throw new Error("headers")
                              setHeaderError(false)
                              setField(f.key, h)
                            } catch {
                              setHeaderError(true)
                              setError("Headers 需为 JSON 对象；可在高级 JSON 中编辑")
                            }
                          } else {
                            setField(
                              f.key,
                              v
                                .split(",")
                                .map((x) => x.trim())
                                .filter(Boolean)
                            )
                          }
                        }}
                      />
                    </div>
                  )
                return (
                  <div key={f.key} className="grid gap-1.5">
                    <Label>{f.label}</Label>
                    <Input
                      autoComplete="off"
                      type={f.kind === "secret" ? "password" : f.kind === "number" ? "number" : "text"}
                      value={String(val ?? "")}
                      onChange={(e) => {
                        const v = e.target.value
                        setField(f.key, f.kind === "number" ? (v === "" ? undefined : Number(v)) : v)
                      }}
                    />
                  </div>
                )
              })}
            {config.insecure === true && (
              <div className="sm:col-span-2 flex gap-3 items-center justify-between rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-sm text-destructive">
                <span>旧配置跳过了 TLS 证书验证，启动前须恢复验证。</span>
                <Button size="sm" variant="outline" onClick={() => setField("insecure", false)}>
                  恢复证书验证
                </Button>
              </div>
            )}
          </div>
        )}
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
        <DialogFooter>
          <Button variant="outline" disabled={pending} onClick={onClose}>
            取消
          </Button>
          <Button disabled={pending} onClick={save}>
            保存并校验
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function emptyProfile(groupID: number): Profile {
  return {
    id: 0,
    group_id: groupID,
    name: "",
    protocol: "vless",
    core_type: "singbox",
    address: "",
    port: 443,
    config_json: "{}",
    latency_ms: -1,
    speed_dl_bps: 0,
    speed_ul_bps: 0,
    country_code: "",
    sort_order: 0,
    created_at: 0,
    updated_at: 0,
  }
}

function TrafficChart({ snapshot }: { snapshot: Snapshot }) {
  const s = snapshot.status
  const dl = snapshot.download_series
  const ul = snapshot.upload_series
  const max = Math.max(1, ...dl, ...ul)
  const line = (values: number[]) =>
    values.map((v, i) => `${i * (420 / Math.max(1, values.length - 1))},${66 - (Math.max(0, v) / max) * 56}`).join(" ")
  return (
    <section className="traffic-strip surface">
      <div className="traffic-metric">
        <span className="metric-label">
          <ArrowDown /> 下行速率
        </span>
        <strong>{s.core_stats_available ? rate(s.download_rate_bps) : "—"}</strong>
        <small>{s.core_stats_available ? `累计 ${bytes(s.download_bytes)}` : "统计不可用"}</small>
      </div>
      <div className="traffic-metric">
        <span className="metric-label upload">
          <ArrowUp /> 上行速率
        </span>
        <strong>{s.core_stats_available ? rate(s.upload_rate_bps) : "—"}</strong>
        <small>{s.core_stats_available ? `累计 ${bytes(s.upload_bytes)}` : "统计不可用"}</small>
      </div>
      <div className="traffic-metric">
        <span className="metric-label">
          <Globe2 /> 活跃连接
        </span>
        <strong>{s.running && s.core_connection_available ? s.active_conns : 0}</strong>
        <small>本地混合端口 {s.mixed_port || snapshot.settings.mixed_port}</small>
      </div>
      <div className="spark">
        <div className="flex justify-between gap-2 items-center text-xs text-muted-foreground">
          <span>实时吞吐趋势</span>
          <span>{s.running ? "实时采样" : "待机"}</span>
        </div>
        <svg role="img" aria-label="实际实时上传与下载流量" viewBox="0 0 420 72" preserveAspectRatio="none">
          <path d="M0 18H420 M0 42H420 M0 66H420" stroke="var(--border)" strokeDasharray="2 5" fill="none" />
          {s.core_stats_available && dl.length > 0 && (
            <>
              <polygon points={`0,66 ${line(dl)} 420,66`} fill="var(--brand)" opacity=".1" />
              <polyline
                points={line(dl)}
                stroke="var(--brand)"
                strokeWidth="1.75"
                vectorEffect="non-scaling-stroke"
                fill="none"
              />
              <polyline
                points={line(ul)}
                stroke="var(--upload)"
                strokeWidth="1.5"
                vectorEffect="non-scaling-stroke"
                fill="none"
              />
            </>
          )}
        </svg>
      </div>
    </section>
  )
}

const needsXray = (p: Profile) => {
  try {
    return ["xhttp", "splithttp"].includes(String(JSON.parse(p.config_json || "{}").network || "").toLowerCase())
  } catch {
    return false
  }
}

// Keep one live batch and its results while the user navigates between pages.
export function useNodeTests(snapshot: Snapshot | null, refresh: () => Promise<void>) {
  const [checks, setChecks] = useState<Record<number, PingResult | undefined>>({})
  const [checking, setChecking] = useState<number[]>([])
  const [testProgress, setTestProgress] = useState<{ done: number; total: number; passed: number; mode: string } | null>(null)
  const pingInFlight = useRef(false)

  // Latency testing runs concurrently in the background without locking
  // connection switching, system proxy, or navigation!
  const testNodes = (ids: number[]) => {
    if (!snapshot || pingInFlight.current || !ids.length) return
    pingInFlight.current = true
    void (async () => {
      try {
        const unique = [...new Set(ids)]
        const mode = snapshot.settings.test_mode
        setChecking(unique)
        setTestProgress({ done: 0, total: unique.length, passed: 0, mode })
        setChecks((prev) => {
          const next = { ...prev }
          for (const id of unique) delete next[id]
          return next
        })
        const concurrency = Math.max(1, Math.min(16, snapshot.settings.test_concurrency || 8))
        let done = 0
        let passed = 0
        const pool = async (items: number[], limit: number) => {
          let cursor = 0
          const worker = async () => {
            while (cursor < items.length) {
              const id = items[cursor++]
              let checked: PingResult
              try {
                checked = await invoke<PingResult>("PingOne", id)
                if (checked.profile_id !== id) throw Error("测速返回了其他节点")
              } catch (e) {
                checked = { profile_id: id, latency_ms: -1, error: e instanceof Error ? e.message : String(e) }
              }
              if (checked.latency_ms > 0 && !checked.error) passed++
              done++
              setChecks((prev) => ({ ...prev, [id]: checked }))
              setChecking((prev) => prev.filter((p) => p !== id))
              setTestProgress({ done, total: unique.length, passed, mode })
            }
          }
          await Promise.all(Array.from({ length: Math.min(limit, items.length) }, worker))
        }
        const native = unique.filter((id) => snapshot.profiles.some((p) => p.id === id && needsXray(p)))
        const standard = unique.filter((id) => !native.includes(id))
        if (concurrency === 1) {
          await pool(standard, 1)
          await pool(native, 1)
        } else {
          const nativeSlots = native.length ? Math.min(2, standard.length ? concurrency - 1 : concurrency) : 0
          await Promise.all([pool(standard, concurrency - nativeSlots), pool(native, nativeSlots)])
        }
        try {
          await invoke("RefreshAll")
          await refresh()
        } catch {
          /* individual checks are already displayed */
        }
      } finally {
        pingInFlight.current = false
        setChecking([])
      }
    })()
  }

  return { checks, checking, testProgress, testNodes }
}

export function NodesPage({
  snapshot,
  run,
  tests,
  pending,
  onNavigate,
  selectedId,
  setSelectedId,
  initialGroup = 0,
}: {
  snapshot: Snapshot
  run: RunAction
  tests: ReturnType<typeof useNodeTests>
  pending: boolean
  onNavigate: (page: string) => void
  selectedId: number
  setSelectedId: (id: number) => void
  initialGroup?: number
}) {
  const [search, setSearch] = useState("")
  const [group, setGroup] = useState(initialGroup)
  useEffect(() => {
    setGroup(initialGroup)
  }, [initialGroup])
  const [sort, setSort] = useState(false)
  const [editing, setEditing] = useState<Profile | null>(null)
  const [deleting, setDeleting] = useState<Profile | null>(null)
  const [importOpen, setImportOpen] = useState(false)
  const [content, setContent] = useState("")
  const [importError, setImportError] = useState("")
  const [clipboardBusy, setClipboardBusy] = useState(false)
  const [importGroup, setImportGroup] = useState(0)
  const [result, setResult] = useState("")
  const { checks, checking, testProgress, testNodes } = tests
  const rawURIOf = (p: Profile) => {
    try {
      const uri = JSON.parse(p.config_json || "{}").raw_uri
      return typeof uri === "string" && uri.trim() ? uri.trim() : ""
    } catch {
      return ""
    }
  }

  const installXray = () =>
    void run("安装官方 Xray", async () => {
      const release = await invoke<{ version: string }>("CheckCoreRelease", "xray")
      if (!release.version) throw Error("未找到官方 Xray 稳定版本")
      await invoke("InstallCore", { kind: "xray", version: release.version })
      setResult("官方 Xray 已安装，可重新测试 XHTTP 节点")
    })

  const shown = useMemo(() => {
    const q = search.trim().toLowerCase()
    const list = snapshot.profiles.filter(
      (p) =>
        (!group || p.group_id === group) &&
        (!q || `${p.name} ${p.protocol} ${p.address} ${p.country_code}`.toLowerCase().includes(q))
    )
    if (sort) {
      list.sort((a, b) => {
        const la = checks[a.id]?.latency_ms ?? a.latency_ms
        const lb = checks[b.id]?.latency_ms ?? b.latency_ms
        return (la > 0 ? la : Infinity) - (lb > 0 ? lb : Infinity)
      })
    }
    return list
  }, [snapshot.profiles, group, search, sort, checks])

  const s = snapshot.status
  function openImport() {
    setImportGroup(group || snapshot.groups[0]?.id || 0)
    setImportError("")
    setContent("")
    setImportOpen(true)
  }

  const quickClipboardImport = async () => {
    const targetGroup = group || snapshot.groups[0]?.id || 0
    if (!targetGroup) {
      openImport()
      return
    }
    try {
      const clip = (await invoke<string>("ClipboardText")).trim()
      if (!clip) {
        openImport()
        return
      }
      let response: { imported?: Profile[]; errors?: string[] } | undefined
      const ok = await run("剪贴板导入节点", async () => {
        response = await invoke("ImportContent", targetGroup, clip)
      })
      if (ok) {
        const count = response?.imported?.length ?? 0
        const failed = response?.errors?.length ?? 0
        setResult(`已从剪贴板导入 ${count} 个节点${failed ? `（跳过 ${failed} 项）` : ""}`)
      }
    } catch {
      openImport()
    }
  }

  const paste = async () => {
    setClipboardBusy(true)
    try {
      setContent(await invoke<string>("ClipboardText"))
      setImportError("")
    } catch {
      setImportError("无法读取剪贴板，请手动粘贴。")
    } finally {
      setClipboardBusy(false)
    }
  }

  const importNodes = async () => {
    if (!content.trim() || !importGroup) return
    let response: { imported?: Profile[]; errors?: string[] } | undefined
    const ok = await run("导入节点", async () => {
      response = await invoke("ImportContent", importGroup, content)
    })
    if (ok) {
      const count = response?.imported?.length ?? 0
      const failed = response?.errors?.length ?? 0
      setResult(`已导入 ${count} 个节点${failed ? ` · ${failed} 项未通过校验` : ""}`)
      setImportOpen(false)
      setContent("")
    }
  }

  const connectOrSwitch = (p: Profile) => {
    if (pending || !snapshot.status_verified) return
    const active = s.running && s.active_profile_id === p.id
    if (s.core_external && !active) return
    setSelectedId(p.id)
    void run(active ? "断开连接" : s.running ? "切换节点" : "连接节点", () =>
      active ? invoke("StopCore") : invoke("StartProfile", p.id)
    )
  }

  const isPinging = checking.length > 0
  const percent = testProgress ? Math.floor((100 * testProgress.done) / testProgress.total) : 0

  return (
    <div className="nodes-page">
      <div className="page-heading">
        <div>
          <h1>代理节点</h1>
          <p className="page-subtitle">
            共 {snapshot.profiles.length} 个节点 · {snapshot.groups.length} 个分组
          </p>
        </div>
        <div className="flex gap-2 flex-wrap justify-end">
          <Button variant="outline" disabled={pending} onClick={() => void quickClipboardImport()}>
            <ClipboardPaste />
            剪贴板导入
          </Button>
          <Button variant="outline" disabled={pending} onClick={() => onNavigate("subscriptions")}>
            <FolderOpen />
            订阅管理
          </Button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button disabled={pending}>
                <Plus /> 添加节点
                <ChevronDown />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={openImport}>
                <ClipboardPaste /> 导入链接 / Clash 配置
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => setEditing(emptyProfile(group || snapshot.groups[0]?.id || 0))}>
                <Plus /> 手动新建节点
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>

      <TrafficChart snapshot={snapshot} />

      {result && (
        <div className="notice">
          <Check className="size-4 shrink-0" />
          <span>{result}</span>
        </div>
      )}

      <section className="node-table surface">
        <div className="node-toolbar">
          <div className="group-tabs">
            <button className={cn("group-tab", group === 0 && "active")} onClick={() => setGroup(0)}>
              全部 <span>{snapshot.profiles.length}</span>
            </button>
            {snapshot.groups.map((g) => (
              <button
                key={g.id}
                className={cn("group-tab", group === g.id && "active")}
                onClick={() => setGroup(g.id)}
              >
                {g.name}
                <span>{snapshot.profiles.filter((p) => p.group_id === g.id).length}</span>
              </button>
            ))}
          </div>
          <div className="node-search-row">
            <div className="relative min-w-0 flex-1 sm:max-w-xs">
              <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
              <Input
                className="pl-9"
                placeholder="搜索节点名称、服务器或协议…"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                aria-label="搜索节点"
              />
            </div>
            <Button
              variant="outline"
              size="sm"
              disabled={!shown.length || isPinging}
              onClick={() => testNodes(shown.map((p) => p.id))}
            >
              <Gauge />
              {isPinging ? "测速中…" : "测速"}
            </Button>
            <Button variant={sort ? "secondary" : "outline"} size="sm" aria-pressed={sort} onClick={() => setSort(!sort)}>
              <ArrowUpDown /> 延迟排序
            </Button>
            <Badge variant="outline" className="ml-auto">
              {shown.length} 项
            </Badge>
          </div>
        </div>

        {testProgress && (
          <div className="test-progress">
            <div className="test-progress-info">
              <span className="test-progress-title">
                {isPinging ? <Gauge aria-hidden /> : <Check aria-hidden />}
                {testProgress.mode === "tcp" ? "TCP 握手" : "URL 测速"}{!isPinging && "完成"}
                <strong>{testProgress.done}/{testProgress.total}</strong>
              </span>
              <span className="text-success">{testProgress.passed} 通过</span>
              <span className={testProgress.done > testProgress.passed ? "text-destructive" : undefined}>
                {testProgress.done - testProgress.passed} 失败
              </span>
              <strong className="test-percent">{percent}%</strong>
            </div>
            <Progress
              aria-label="节点测速进度"
              aria-valuetext={`已完成 ${testProgress.done} 项，共 ${testProgress.total} 项`}
              value={percent}
            />
          </div>
        )}

        {!shown.length ? (
          <div className="empty-node">
            <div className="empty-icon">
              <Server />
            </div>
            <h2>{snapshot.profiles.length ? "没有匹配的节点" : "还没有代理节点"}</h2>
            <p>
              {snapshot.profiles.length
                ? "尝试调整搜索关键词或切换到其他分组。"
                : "支持粘贴分享链接、Base64 订阅内容、Clash YAML 或添加远程机场订阅。"}
            </p>
            <div className="flex gap-2 justify-center flex-wrap">
              {snapshot.profiles.length ? (
                <Button
                  variant="outline"
                  onClick={() => {
                    setSearch("")
                    setGroup(0)
                  }}
                >
                  <ListFilter />
                  清除筛选
                </Button>
              ) : (
                <>
                  <Button onClick={openImport}>
                    <Upload /> 导入节点
                  </Button>
                  <Button variant="outline" onClick={() => onNavigate("subscriptions")}>
                    添加订阅
                  </Button>
                </>
              )}
            </div>
          </div>
        ) : (
          <Table className="node-grid">
            <TableHeader>
              <TableRow>
                <TableHead className="w-11"></TableHead>
                <TableHead>节点名称</TableHead>
                <TableHead>协议</TableHead>
                <TableHead>服务器</TableHead>
                <TableHead>延迟</TableHead>
                <TableHead className="text-right">操作</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {shown.map((p) => {
                const active = s.running && s.active_profile_id === p.id
                const selected = p.id === selectedId
                const checked = checks[p.id]
                const busy = checking.includes(p.id)
                const value = checked ? checked.latency_ms : p.latency_ms
                const requiresXray = needsXray(p)
                const fail = !!checked?.error
                const shareURI = rawURIOf(p)
                const groupName = snapshot.groups.find((g) => g.id === p.group_id)?.name || "默认分组"
                const pillClass = busy
                  ? "latency-idle"
                  : fail || value === 0
                    ? "latency-fail"
                    : value > 0 && value < 120
                      ? "latency-fast"
                      : value >= 120 && value < 260
                        ? "latency-medium"
                        : value >= 260
                          ? "latency-slow"
                          : "latency-idle"

                return (
                  <TableRow
                    key={p.id}
                    data-state={selected ? "selected" : undefined}
                    onClick={() => setSelectedId(p.id)}
                    onDoubleClick={() => {
                      if (!active) connectOrSwitch(p)
                    }}
                    className={cn("cursor-pointer select-none", active && "active-node")}
                  >
                    <TableCell>
                      <button
                        type="button"
                        aria-label={`选择 ${p.name}`}
                        aria-pressed={selected}
                        onClick={(e) => {
                          e.stopPropagation()
                          setSelectedId(p.id)
                        }}
                        className={cn("row-radio", selected && "checked")}
                      >
                        {selected && <span />}
                      </button>
                    </TableCell>
                    <TableCell>
                      <div className="flex items-center gap-2.5">
                        <div className="node-icon">
                          <Server className="size-4" />
                        </div>
                        <div className="min-w-0">
                          <div className="font-medium truncate max-w-60" title={p.name}>
                            {p.name}
                          </div>
                          <small className="text-muted-foreground text-xs">
                            {p.country_code ? `${p.country_code} · ${groupName}` : groupName}
                            {active && <span className="active-note"> · 当前已连接</span>}
                          </small>
                        </div>
                      </div>
                    </TableCell>
                    <TableCell>
                      <Badge variant="secondary" className="font-medium">
                        {p.protocol.toUpperCase()}
                        {requiresXray ? " · XHTTP" : ""}
                      </Badge>
                    </TableCell>
                    <TableCell className="max-w-44 truncate font-mono text-xs text-muted-foreground" title={`${p.address}:${p.port}`}>
                      {p.address}:{p.port}
                    </TableCell>
                    <TableCell>
                      <div className="min-w-0">
                        <span title={checked?.error} className={cn("latency-pill tabular-nums", pillClass)}>
                          {busy ? "测试中…" : fail ? (checked?.error?.includes("超时") ? "超时" : "失败") : latency(value)}
                        </span>
                        {fail && (
                          <div title={checked?.error} className="max-w-48 truncate text-xs text-destructive mt-0.5">
                            {checked?.error}
                          </div>
                        )}
                        {requiresXray && !busy && checked?.error?.includes("安装官方 Xray") && (
                          <Button
                            variant="link"
                            size="sm"
                            className="h-auto p-0 text-xs"
                            disabled={pending}
                            onClick={(e) => {
                              e.stopPropagation()
                              installXray()
                            }}
                          >
                            安装 Xray
                          </Button>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex gap-1 justify-end items-center">
                        <Button
                          size="xs"
                          variant={active ? "secondary" : "outline"}
                          title={active ? "断开此节点" : s.running ? "切换到此节点" : "连接此节点"}
                          disabled={pending || !snapshot.status_verified || (s.core_external && !active)}
                          onClick={(e) => {
                            e.stopPropagation()
                            connectOrSwitch(p)
                          }}
                        >
                          <Power />
                          {active ? "断开" : s.running ? "切换" : "连接"}
                        </Button>
                        <Button
                          size="icon-sm"
                          variant="ghost"
                          title="单独测速"
                          aria-label={`测速 ${p.name}`}
                          disabled={isPinging}
                          onClick={(e) => {
                            e.stopPropagation()
                            testNodes([p.id])
                          }}
                        >
                          <Gauge />
                        </Button>
                        <DropdownMenu>
                          <DropdownMenuTrigger asChild onClick={(e) => e.stopPropagation()}>
                            <Button size="icon-sm" variant="ghost" title="更多操作">
                              <Ellipsis />
                            </Button>
                          </DropdownMenuTrigger>
                          <DropdownMenuContent align="end">
                            <DropdownMenuItem disabled={pending} onSelect={() => setEditing(p)}>
                              <Pencil /> 编辑参数
                            </DropdownMenuItem>
                            <DropdownMenuItem disabled={isPinging} onSelect={() => testNodes([p.id])}>
                              <Gauge /> 延迟测速
                            </DropdownMenuItem>
                            {shareURI && (
                              <DropdownMenuItem
                                onSelect={() =>
                                  void invoke("CopyText", shareURI).then(() => setResult(`已复制「${p.name}」分享链接`))
                                }
                              >
                                <Copy /> 复制分享链接
                              </DropdownMenuItem>
                            )}
                            <DropdownMenuItem
                              disabled={pending || active}
                              variant="destructive"
                              onSelect={() => setDeleting(p)}
                            >
                              <Trash2 /> 删除节点
                            </DropdownMenuItem>
                          </DropdownMenuContent>
                        </DropdownMenu>
                      </div>
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        )}

        <footer className="table-footer">
          <span>
            显示 {shown.length} / {snapshot.profiles.length} 个节点 · 双击任意节点可直接连接或切换
          </span>
          <span className="flex items-center gap-1.5">
            <span className={cn("status-dot", s.running && "online")} />
            {s.running ? `当前连接：${s.active_name}` : "本地节点库就绪"}
          </span>
        </footer>
      </section>

      {editing && (
        <NodeEditor
          key={editing.id}
          profile={editing}
          groups={snapshot.groups}
          pending={pending}
          run={run}
          onClose={() => setEditing(null)}
        />
      )}

      <Dialog
        open={importOpen}
        onOpenChange={(v) => {
          if (!pending) setImportOpen(v)
        }}
      >
        <DialogContent className="sm:max-w-[38rem]">
          <DialogHeader>
            <DialogTitle>导入代理节点</DialogTitle>
            <DialogDescription>
              支持 VLESS / VMess / Trojan / SS / Hysteria2 / TUIC 分享链接、Base64 订阅内容及 Clash YAML 节点列表。
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <Label>导入至分组</Label>
            <Choice
              value={String(importGroup)}
              options={snapshot.groups.map((g) => ({ value: String(g.id), label: g.name }))}
              onChange={(v) => setImportGroup(Number(v))}
            />
          </div>
          <Textarea
            aria-label="节点链接或配置"
            value={content}
            onChange={(e) => setContent(e.target.value)}
            placeholder="粘贴 vless://、vmess://、hy2://、trojan://、ss:// 链接，或 Clash YAML proxies 配置…"
            className="font-mono text-xs min-h-40"
            spellCheck={false}
          />
          {importError && (
            <p role="alert" className="text-sm text-destructive">
              {importError}
            </p>
          )}
          <DialogFooter className="gap-2 sm:justify-between">
            <Button type="button" variant="outline" disabled={clipboardBusy || pending} onClick={() => void paste()}>
              <ClipboardPaste /> 从剪贴板粘贴
            </Button>
            <div className="flex gap-2 justify-end">
              <Button type="button" variant="outline" disabled={pending} onClick={() => setImportOpen(false)}>
                取消
              </Button>
              <Button type="button" disabled={pending || !content.trim() || !importGroup} onClick={() => void importNodes()}>
                导入节点
              </Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={!!deleting}
        onOpenChange={(v) => {
          if (!v && !pending) setDeleting(null)
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>删除节点</DialogTitle>
            <DialogDescription>确定从本地配置中永久移除「{deleting?.name}」？</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" disabled={pending} onClick={() => setDeleting(null)}>
              取消
            </Button>
            <Button
              variant="destructive"
              disabled={pending}
              onClick={async () => {
                if (!deleting) return
                const ok = await run("删除节点", () => invoke("DeleteProfile", deleting.id))
                if (ok) setDeleting(null)
              }}
            >
              确认删除
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

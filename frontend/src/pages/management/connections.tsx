import { useEffect, useMemo, useState } from "react"
import { RefreshCw, Search, Check, ArrowDown, ArrowUp, Globe2, Split, X, Pause, Play } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { invoke } from "@/bridge"
import { bytes, rate } from "@/lib/format"
import { usePageVisible } from "@/lib/page-visible"
import { cn } from "@/lib/utils"
import { useConfirm } from "../management-confirm"
import { type JSONRecord, asList, Choice, Field } from "../management-form"
import {
  type PageProps, list, str, num, rec, opts, errorText,
  useAction, Notice, Header, Box, targets,
} from "./shared"

export default function Connections({ snapshot, refresh }: PageProps) {
  const confirmAction = useConfirm()
  const s = rec(snapshot)
  const status = rec(s.status)
  const a = useAction(refresh)
  const [query, setQuery] = useState("")
  const [group, setGroup] = useState(true)
  const [paused, setPaused] = useState(false)
  const pageVisible = usePageVisible()
  const [closed, setClosed] = useState<string[]>([])
  const [menu, setMenu] = useState<JSONRecord | null>(null)
  const [kind, setKind] = useState("")
  const [target, setTarget] = useState("proxy")
  const [native, setNative] = useState<JSONRecord>({})
  const [openedFor, setOpenedFor] = useState("")
  const [revision, setRevision] = useState(0)

  const [live, setLive] = useState<JSONRecord[] | null>(null)
  const [liveError, setLiveError] = useState("")
  const [readVersion, setReadVersion] = useState(0)

  const canRead =
    snapshot.status_verified === true &&
    snapshot.visible !== false &&
    status.running === true &&
    (!status.core_external || status.core_connection_available === true)
  const coreIdentity = String(status.started_at || 0) + ":" + str(status.core_type) + ":" + str(status.active_profile_id)

  useEffect(() => {
    if (!pageVisible) return
    let disposed = false
    let timer = 0
    if (!canRead) {
      setLive(null)
      setLiveError("")
      return
    }
    if (paused) return
    const read = async () => {
      try {
        const result = await invoke<unknown>("ListLiveConnections")
        if (disposed) return
        if (result !== null && !Array.isArray(result)) throw Error("连接列表格式无效")
        setLive(list(result))
        setLiveError("")
      } catch (e) {
        if (disposed) return
        setLive(null)
        setLiveError(errorText(e))
      } finally {
        if (!disposed) timer = window.setTimeout(() => void read(), 1000)
      }
    }
    void read()
    return () => {
      disposed = true
      window.clearTimeout(timer)
    }
  }, [canRead, coreIdentity, readVersion, paused, pageVisible])

  const app = (c: JSONRecord) => str(c.process_name || c.process_path || "其他流量")
  const rows = useMemo(() => {
    const q = query.trim().toLowerCase()
    const source = canRead && live ? live : []
    if (!q) return source
    return source.filter((c) =>
      [c.host, c.domain, c.destination_ip, c.process_name, c.process_path, c.outbound, c.rule]
        .join(" ")
        .toLowerCase()
        .includes(q)
    )
  }, [canRead, live, query])

  const groupedRows = useMemo(() => {
    if (!group) return [["全部", rows] as const]
    const map = new Map<string, JSONRecord[]>()
    for (const c of rows) {
      const k = app(c)
      const bucket = map.get(k)
      if (bucket) bucket.push(c)
      else map.set(k, [c])
    }
    return Array.from(map.entries())
  }, [group, rows])

  const choices = menu
    ? [
        { value: "process_path", label: "应用路径 · " + str(menu.process_path) },
        { value: "process_name", label: "应用名称 · " + str(menu.process_name) },
        { value: "domain", label: "目标域名 · " + str(menu.domain) },
        { value: "ip_cidr", label: "目标 IP · " + str(menu.destination_ip) },
      ].filter((x) => !x.label.endsWith(" · "))
    : []

  const external = status.core_external === true
  const ruleMode = external
    ? status.core_type === "mihomo" && status.core_mode === "rule"
    : !["全局代理", "直连模式"].includes(str(status.routing_name))
  const session = coreIdentity + ":" + (external ? str(status.core_mode) : num(status.active_routing_id))
  const options = external ? opts(asList(native.targets).map(str)) : targets(s)
  const groups = external
    ? opts(asList(native.groups).map(str)).filter((g) => options.some((o) => o.value === g.value))
    : snapshot.policy.groups.map((g) => ({ value: "group:" + g.id, label: g.name }))
  const liveMatch = menu && live?.some((row) => row.id === menu.id)
  const disabledReason = !ruleMode ? "请先在连接工作台切换到规则模式。"
    : !canRead || session !== openedFor ? "运行状态已变化，请重新选择连接。"
    : !liveMatch ? "连接已结束或无法核实，请重新选择。"
    : !external && revision !== snapshot.policy.revision ? "分流规则已更新，请重新选择。"
    : external && !native.revision ? "正在读取原生代理组，读取失败请重新打开。" : ""

  async function open(c: JSONRecord) {
    if (a.busy) return
    a.setError("")
    a.setMessage("")
    setOpenedFor(session)
    setRevision(snapshot.policy.revision)
    setMenu(c)
    setKind(c.domain ? "domain" : c.destination_ip ? "ip_cidr" : c.process_path ? "process_path" : "process_name")
    setTarget("")
    setNative({})
    if (external && ruleMode) {
      await a.run(async () => setNative(rec(await invoke("NativeRuleTargets"))), "", false)
    }
  }

  function assign() {
    if (!menu || disabledReason || !options.some((o) => o.value === target)) return
    const label = options.find((o) => o.value === target)?.label
    void a.run(async () => {
      await invoke(external ? "AssignNativeRule" : "AssignConnectionRule", {
        connection_id: menu.id, kind, target, revision: external ? native.revision : String(revision),
      })
      setMenu(null)
      setReadVersion((v) => v + 1)
    }, "已保存分流规则。后续匹配的连接将使用「" + label + "」。")
  }

  const closeAll = async () => {
    if (!rows.length || a.busy) return
    if (!(await confirmAction(`确定断开当前显示的 ${rows.length} 条连接？`))) return
    const ids = rows.map((c) => c.id)
    void a.run(async () => {
      let failed = 0
      for (const id of ids) {
        try {
          await invoke("CloseConnection", id)
        } catch {
          failed++
        }
      }
      setReadVersion((v) => v + 1)
      a.setMessage(`已断开 ${ids.length - failed} 条连接${failed ? `（${failed} 条已结束或失败）` : ""}`)
    })
  }

  return (
    <>
      <Header
        title="实时连接"
        subtitle="监控当前经过核心的活跃会话，支持按应用聚合、强制断开或右键添加快捷分流"
        extra={
          <>
            <div className="relative w-56">
              <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
              <Input
                className={cn("pl-9", query && "pr-8")}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="搜索应用、域名、出站…"
              />
              {query && (
                <button
                  type="button"
                  aria-label="清除搜索"
                  onClick={() => setQuery("")}
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                >
                  <X className="size-3.5" />
                </button>
              )}
            </div>
            <Button variant="outline" size="sm" onClick={() => setGroup(!group)}>
              {group ? "按应用分组" : "平铺列表"}
            </Button>
            <Button
              variant={paused ? "secondary" : "outline"}
              size="sm"
              disabled={!canRead}
              onClick={() => setPaused((p) => !p)}
            >
              {paused ? <Play /> : <Pause />}
              {paused ? "继续刷新" : "暂停刷新"}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!rows.length || a.busy}
              onClick={() => void closeAll()}
            >
              断开全部
            </Button>
            <Button variant="outline" size="sm" disabled={!canRead} onClick={() => setReadVersion((v) => v + 1)}>
              <RefreshCw />
              刷新
            </Button>
          </>
        }
      />
      <Notice a={a} />
      {status.core_external && !status.core_connection_available ? (
        <Box>当前独立内核未启用逐连接监控接口。</Box>
      ) : (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <Box className="p-3.5 space-y-1">
              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <ArrowDown className="size-3.5 text-primary" />
                实时下行
              </div>
              <div className="font-semibold text-lg tabular-nums">{rate(num(status.download_rate_bps))}</div>
            </Box>
            <Box className="p-3.5 space-y-1">
              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <ArrowUp className="size-3.5 text-sky-500" />
                实时上行
              </div>
              <div className="font-semibold text-lg tabular-nums">{rate(num(status.upload_rate_bps))}</div>
            </Box>
            <Box className="p-3.5 space-y-1">
              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <Globe2 className="size-3.5 text-primary" />
                活跃会话
                {paused && <Badge variant="secondary" className="ml-1 text-[10px]">已暂停</Badge>}
              </div>
              <div className="font-semibold text-lg tabular-nums">
                {status.running
                  ? query.trim() && live
                    ? `${rows.length} / ${live.length}`
                    : rows.length
                  : 0}
              </div>
            </Box>
          </div>

          <Box>
            {groupedRows.map(([key, items]) => (
              <div key={key} className="space-y-1.5">
                {group && rows.length > 0 && (
                  <Button
                    variant="ghost"
                    size="sm"
                    className="w-full justify-start font-medium"
                    onClick={() =>
                      setClosed(closed.includes(key) ? closed.filter((x) => x !== key) : [...closed, key])
                    }
                  >
                    {closed.includes(key) ? "▸" : "▾"} {key}
                    <Badge variant="secondary" className="ml-2">
                      {items.length}
                    </Badge>
                  </Button>
                )}
                {(!group || !closed.includes(key)) &&
                  items.map((c) => (
                      <div
                        key={str(c.id)}
                        onContextMenu={(e) => {
                          e.preventDefault()
                          void open(c)
                        }}
                        className="flex flex-wrap items-center gap-2.5 rounded-lg border bg-muted/15 px-3 py-2 hover:bg-muted/40 transition-colors"
                      >
                        <div className="min-w-40 flex-1">
                          <div className="text-sm font-medium break-all">
                            {str(c.host || c.domain || c.destination_ip)}
                          </div>
                          <div className="text-xs text-muted-foreground mt-0.5">
                            {str(c.process_name || "未知进程")} · {str(c.network).toUpperCase()} · 规则：{str(c.rule)}
                          </div>
                        </div>
                        <Badge variant="outline">{str(c.outbound)}</Badge>
                        <span className="text-xs text-muted-foreground tabular-nums">
                          ↓ {bytes(num(c.download_bytes))} · ↑ {bytes(num(c.upload_bytes))}
                        </span>
                        <Button size="xs" variant="outline" onClick={() => void open(c)}>
                          <Split className="size-3" />
                          分流
                        </Button>
                        <Button
                          variant="ghost"
                          size="xs"
                          disabled={a.busy}
                          onClick={() =>
                            void a.run(async () => {
                              await invoke("CloseConnection", c.id)
                              setReadVersion((v) => v + 1)
                            }, "已断开该连接")
                          }
                        >
                          关闭
                        </Button>
                      </div>
                    ))}
              </div>
            ))}
            {!rows.length && (
              <p
                role={liveError ? "alert" : undefined}
                className={cn(
                  "py-8 text-center text-sm",
                  liveError ? "text-destructive" : "text-muted-foreground"
                )}
              >
                {!snapshot.status_verified
                  ? "无法读取核心状态"
                  : !status.running
                    ? "代理核心未运行，连接节点并开启系统代理或 TUN 后可在此查看实时流量会话。"
                    : liveError
                      ? "读取实时连接失败：" + liveError
                      : !canRead
                        ? "连接监控已暂停"
                        : live === null
                          ? paused
                            ? "已暂停刷新"
                            : "正在读取实时连接…"
                          : query
                            ? "没有匹配的连接"
                            : "当前没有活跃连接；请确认系统代理或 TUN 已开启且有流量经过 Velora。"}
              </p>
            )}
          </Box>
        </>
      )}

      <Dialog
        open={menu !== null}
        onOpenChange={(openFlag) => {
          if (!openFlag && !a.busy) setMenu(null)
        }}
      >
        <DialogContent className="sm:max-w-lg max-h-[90vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>选择代理组分流</DialogTitle>
            <DialogDescription>
              保存会替换相同匹配条件的规则并重载内核，已有连接可能断开。新规则对后续匹配的连接生效。
            </DialogDescription>
          </DialogHeader>
          {a.error && <p role="alert" className="text-sm text-destructive">{a.error}</p>}
          {menu && <p className="text-sm break-all">当前连接 · {str(menu.host || menu.domain || menu.destination_ip)}</p>}
          {menu && (
            <div className="space-y-3.5">
              <Field name="匹配维度">
                <Choice value={kind} options={choices} onChange={setKind} />
              </Field>
              <Field name="代理组">
                {groups.length ? <div className="grid grid-cols-2 gap-2 max-h-52 overflow-y-auto p-1">
                  {groups.map((g) => (
                    <Button key={g.value} size="sm" variant={target === g.value ? "default" : "outline"}
                      className={target === g.value ? "ring-2 ring-primary ring-offset-1" : ""}
                      aria-pressed={target === g.value} disabled={!!disabledReason || a.busy}
                      onClick={() => setTarget(g.value)} title={g.label}>
                      {target === g.value && <Check aria-hidden />}
                      <span className="truncate">{g.label}</span>
                    </Button>
                  ))}
                </div> : !external && <span className="text-xs">请先在「代理组与覆写」载入内置分流或创建代理组。</span>}
              </Field>
              <Field name="所有出口（含节点、直连与拦截）">
                <Choice value={target} options={options} onChange={setTarget} disabled={!!disabledReason || a.busy} />
              </Field>
              {disabledReason && <div className="text-xs text-destructive">{disabledReason}</div>}
            </div>
          )}
          <DialogFooter>
            <Button variant="outline" onClick={() => setMenu(null)}>
              取消
            </Button>
            <Button
              disabled={a.busy || !!disabledReason || !choices.some((c) => c.value === kind) || !options.some((o) => o.value === target)}
              onClick={assign}
            >
              保存分流
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}


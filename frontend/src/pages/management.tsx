import { applyAccent } from "@/lib/accent"
import { useEffect, useRef, useState } from "react"
import type { ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import {
  Plus, RefreshCw, Pencil, Trash2, Upload, Rss, ChevronDown, Search,
  Check, RotateCcw, ExternalLink, ShieldCheck, ArrowDown, ArrowUp, Globe2, Split, X,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { invoke, subscribe, type Snapshot } from "@/bridge"
import { bytes, rate } from "./nodes"
import { builtinPolicy } from "./builtin-policy"
import { MihomoGroups } from "./mihomo-groups"
import { ConfirmProvider, useConfirm } from "./management-confirm"
import {
  type JSONValue, type JSONRecord, asRecord, asString, asList, asNumber,
  Choice, Field, Toggle, JsonForm, move, parseEditorJSON,
} from "./management-form"
import { cn } from "@/lib/utils"

export interface ManagementPageProps {
  page: string
  snapshot: Snapshot
  refresh: () => Promise<void>
  onOpenGroup?: (id: number) => void
  networkShortcut?: boolean
}
type Props = Omit<ManagementPageProps, "page">

const list = (v: unknown): JSONRecord[] => asList(v).map(asRecord)
const str = asString
const num = asNumber
const rec = asRecord
const clone = (r: JSONRecord): JSONRecord => JSON.parse(JSON.stringify(r))
const opts = (arr: string[]) => arr.map((value) => ({ value, label: value }))
const fmt = (n: unknown) =>
  new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 2 }).format(num(n))
const time = (n: unknown) =>
  num(n) ? new Date(num(n) < 1e12 ? num(n) * 1000 : num(n)).toLocaleString("zh-CN") : "尚未更新"
const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e))

function safeHost(rawURL: unknown): string {
  try {
    const u = new URL(str(rawURL))
    return u.host
  } catch {
    return ""
  }
}

function useAction(refresh: () => Promise<void>) {
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState("")
  const [error, setError] = useState("")
  const running = useRef(false)
  async function run<T>(fn: () => Promise<T>, success = "", reload = true): Promise<T | undefined> {
    if (running.current) return
    running.current = true
    setBusy(true)
    setError("")
    setMessage("")
    try {
      const value = await fn()
      if (success) setMessage(success)
      if (reload) {
        try {
          await refresh()
        } catch (e) {
          setError("操作已完成，刷新失败：" + errorText(e))
        }
      }
      return value
    } catch (e) {
      setError(errorText(e))
      return undefined
    } finally {
      running.current = false
      setBusy(false)
    }
  }
  return { busy, error, message, run, setError, setMessage }
}
type Act = ReturnType<typeof useAction>

function Notice({ a }: { a: Act }) {
  return (
    <>
      {a.error && (
        <div
          role="alert"
          className="rounded-lg border border-destructive/35 bg-destructive/8 px-3.5 py-2.5 text-sm text-destructive break-all"
        >
          {a.error}
        </div>
      )}
      {a.message && (
        <div
          role="status"
          className="flex items-center gap-2 rounded-lg border border-emerald-500/25 bg-emerald-500/8 px-3.5 py-2.5 text-sm text-foreground break-all"
        >
          <Check className="size-4 shrink-0 text-success" />
          <span>{a.message}</span>
        </div>
      )}
      {a.busy && (
        <div role="status" className="text-xs text-muted-foreground">
          正在处理…
        </div>
      )}
    </>
  )
}

function Header({ title, subtitle, extra }: { title: string; subtitle?: string; extra?: ReactNode }) {
  return (
    <div className="page-heading">
      <div>
        <h1 className="page-title">{title}</h1>
        {subtitle && <p className="page-subtitle">{subtitle}</p>}
      </div>
      {extra && <div className="flex flex-wrap items-center gap-2">{extra}</div>}
    </div>
  )
}

function Box({
  title,
  description,
  children,
  extra,
  className,
}: {
  title?: string
  description?: string
  children: ReactNode
  extra?: ReactNode
  className?: string
}) {
  return (
    <section className={cn("surface min-w-0 p-4 space-y-3.5", className)}>
      {(title || extra) && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            {title && <h3 className="font-semibold text-sm text-foreground">{title}</h3>}
            {description && <p className="text-xs text-muted-foreground mt-0.5">{description}</p>}
          </div>
          {extra}
        </div>
      )}
      {children}
    </section>
  )
}

function TextField({
  r,
  onChange,
  k,
  label,
  type = "text",
  placeholder,
}: {
  r: JSONRecord
  onChange: (r: JSONRecord) => void
  k: string
  label: string
  type?: string
  placeholder?: string
}) {
  return (
    <Field name={label}>
      <Input
        autoComplete="off"
        type={type}
        placeholder={placeholder}
        value={str(r[k])}
        onChange={(e) => onChange({ ...r, [k]: type === "number" ? Number(e.target.value) : e.target.value })}
      />
    </Field>
  )
}

function BoolField({
  r,
  onChange,
  k,
  label,
  hint,
}: {
  r: JSONRecord
  onChange: (r: JSONRecord) => void
  k: string
  label: string
  hint?: string
}) {
  return (
    <div className="flex items-center justify-between gap-3 rounded-md border bg-muted/20 px-3 py-2.5">
      <div className="min-w-0">
        <div className="text-sm font-medium leading-tight">{label}</div>
        {hint && <div className="text-xs text-muted-foreground mt-0.5">{hint}</div>}
      </div>
      <Toggle value={r[k] === true} onChange={(v) => onChange({ ...r, [k]: v })} />
    </div>
  )
}

function PickField({
  r,
  onChange,
  k,
  label,
  options,
}: {
  r: JSONRecord
  onChange: (r: JSONRecord) => void
  k: string
  label: string
  options: { value: string; label: string }[]
}) {
  return (
    <Field name={label}>
      <Choice value={str(r[k])} options={options} onChange={(v) => onChange({ ...r, [k]: v })} />
    </Field>
  )
}

function Download({ raw, name }: { raw: string; name: string }) {
  const [error, setError] = useState("")
  const [pending, setPending] = useState(false)
  return (
    <div className="flex flex-col gap-1">
      <Button
        variant="outline"
        size="sm"
        disabled={pending || !raw.trim()}
        onClick={async () => {
          setPending(true)
          setError("")
          try {
            await invoke("SaveJSONFile", name.includes("policy") ? "policy" : "groups", raw)
          } catch (e) {
            setError(errorText(e))
          } finally {
            setPending(false)
          }
        }}
      >
        导出 JSON
      </Button>
      {error && (
        <span role="alert" className="text-xs text-destructive">
          {error}
        </span>
      )}
    </div>
  )
}

function FileJSON({ onChange }: { onChange: (v: string) => void }) {
  const [error, setError] = useState("")
  const [pending, setPending] = useState(false)
  return (
    <div>
      <Button
        variant="outline"
        size="sm"
        disabled={pending}
        onClick={async () => {
          setPending(true)
          setError("")
          try {
            const raw = await invoke<string>("OpenJSONFile")
            if (raw) onChange(raw)
          } catch (e) {
            setError(errorText(e))
          } finally {
            setPending(false)
          }
        }}
      >
        打开 JSON 文件
      </Button>
      {error && (
        <span role="alert" className="text-xs text-destructive">
          {error}
        </span>
      )}
    </div>
  )
}

function targets(s: JSONRecord) {
  return [
    { value: "proxy", label: "代理" },
    { value: "direct", label: "直连" },
    { value: "block", label: "拦截" },
    ...list(rec(s.policy).groups).map((g) => ({ value: "group:" + str(g.id), label: "分组 · " + str(g.name) })),
    ...list(s.profiles).map((p) => ({ value: "profile:" + str(p.id), label: "节点 · " + str(p.name) })),
  ]
}

function subscriptionInfo(raw: unknown) {
  const info: Record<string, number> = {}
  for (const part of str(raw).split(";")) {
    const [name, value] = part.split("=").map((s) => s.trim())
    if (!name || !value || !/^[0-9]+$/.test(value)) continue
    const n = Number(value)
    if (Number.isSafeInteger(n) && n >= 0 && ["upload", "download", "total", "expire"].includes(name.toLowerCase()))
      info[name.toLowerCase()] = n
  }
  const used = info.upload !== undefined && info.download !== undefined ? info.upload + info.download : undefined
  return { used, total: info.total, expire: info.expire }
}

function formatSubSyncMsg(prefix: string, r: JSONRecord): string {
  const count = str(r.imported)
  const errs = asList(r.errors).map(str).filter(Boolean)
  if (errs.length > 0) {
    return `${prefix}，共同步 ${count} 个可用节点（已自动跳过 ${errs.length} 项不兼容条目）`
  }
  return `${prefix}，共同步 ${count} 个节点`
}

function Subscriptions({ snapshot, refresh, onOpenGroup }: Props) {
  const confirmAction = useConfirm()
  const s = rec(snapshot)
  const a = useAction(refresh)
  const [draft, setDraft] = useState<JSONRecord | null>(null)
  const [content, setContent] = useState("")
  const [gid, setGid] = useState("")
  const [importOpen, setImportOpen] = useState(false)
  const subscriptions = list(s.groups).filter((g) => g.type === "subscription")
  const create = () => setDraft({ id: 0, name: "", type: "subscription", sub_url: "", sub_auto_update_min: 0, sub_use_proxy: false })
  const showImport = () => {
    setGid(str(list(s.groups)[0]?.id))
    setContent("")
    setImportOpen(true)
  }

  return (
    <>
      <Header
        title="订阅管理"
        subtitle="支持标准 Base64 节点订阅与 Clash YAML 订阅同步，自动统计流量配额与到期时间"
        extra={
          <>
            {subscriptions.length > 0 && (
              <Button
                variant="outline"
                disabled={a.busy}
                onClick={() =>
                  void a.run(async () => {
                    let ok = 0
                    let failed = 0
                    for (const g of subscriptions) {
                      try {
                        await invoke("UpdateSubscription", g.id)
                        ok++
                      } catch {
                        failed++
                      }
                    }
                    a.setMessage(`已更新 ${ok} 个订阅${failed ? `，${failed} 个更新失败` : ""}`)
                  })
                }
              >
                <RefreshCw />
                更新全部
              </Button>
            )}
            <Button variant="outline" disabled={a.busy} onClick={showImport}>
              <Upload />
              导入节点
            </Button>
            <Button disabled={a.busy} onClick={create}>
              <Plus />
              新增订阅
            </Button>
          </>
        }
      />
      <Notice a={a} />
      {subscriptions.length ? (
        <div className="grid grid-cols-1 xl:grid-cols-2 gap-3.5">
          {subscriptions.map((g) => {
            const info = subscriptionInfo(g.sub_userinfo_raw)
            const count = list(s.profiles).filter((p) => p.group_id === g.id).length
            const pct =
              info.total && info.used !== undefined ? Math.min(100, (info.used / info.total) * 100) : undefined
            const host = safeHost(g.sub_url)
            return (
              <article key={str(g.id)} className="surface p-4 flex flex-col gap-3.5">
                <div className="flex gap-3 items-start">
                  <span className="rounded-lg bg-primary/10 text-primary p-2.5 shrink-0">
                    <Rss className="size-4" />
                  </span>
                  <button
                    type="button"
                    className="min-w-0 flex-1 text-left group"
                    onClick={() => onOpenGroup?.(num(g.id))}
                    title="查看此订阅下的节点"
                  >
                    <div className="truncate text-base font-semibold group-hover:text-primary transition-colors">
                      {str(g.name)}
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground mt-0.5">
                      <span>{count} 个节点</span>
                      <span>·</span>
                      <span>{num(g.sub_auto_update_min) > 0 ? `每 ${num(g.sub_auto_update_min)} 分钟自动更新` : "手动更新"}</span>
                      {g.sub_use_proxy && (
                        <>
                          <span>·</span>
                          <span className="text-primary">通过代理拉取</span>
                        </>
                      )}
                      {host && (
                        <>
                          <span>·</span>
                          <span className="font-mono">{host}</span>
                        </>
                      )}
                    </div>
                  </button>
                  <div className="flex gap-1 shrink-0">
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      title="立即同步订阅"
                      aria-label={"更新 " + str(g.name)}
                      disabled={a.busy}
                      onClick={() =>
                        void a.run(async () => {
                          const r = rec(await invoke("UpdateSubscription", g.id))
                          a.setMessage(formatSubSyncMsg(`「${str(g.name)}」更新完成`, r))
                        })
                      }
                    >
                      <RefreshCw />
                    </Button>
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      title="编辑订阅"
                      aria-label={"编辑 " + str(g.name)}
                      disabled={a.busy}
                      onClick={() => setDraft(clone(g))}
                    >
                      <Pencil />
                    </Button>
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      title="删除订阅"
                      aria-label={"删除 " + str(g.name)}
                      disabled={a.busy}
                      onClick={async () => {
                        if (await confirmAction(`确定删除订阅「${str(g.name)}」及其下属节点？`))
                          void a.run(() => invoke("DeleteGroup", g.id), "订阅已删除")
                      }}
                    >
                      <Trash2 />
                    </Button>
                  </div>
                </div>

                {(info.used !== undefined || info.total !== undefined) && (
                  <div className="space-y-1.5 rounded-lg bg-muted/35 p-3">
                    <div className="flex justify-between text-xs">
                      <span className="text-muted-foreground">已用流量配额</span>
                      <span className="font-semibold tabular-nums text-foreground">
                        {info.used !== undefined ? bytes(info.used) : "—"}
                        {info.total !== undefined ? " / " + (info.total === 0 ? "无限制" : bytes(info.total)) : ""}
                      </span>
                    </div>
                    {pct !== undefined && (
                      <div
                        className="h-2 rounded-full bg-secondary overflow-hidden"
                        role="progressbar"
                        aria-label="已用流量"
                        aria-valuenow={Math.round(pct)}
                      >
                        <div
                          className={cn(
                            "h-full rounded-full transition-all",
                            pct > 90 ? "bg-destructive" : "bg-primary"
                          )}
                          style={{ width: pct + "%" }}
                        />
                      </div>
                    )}
                  </div>
                )}

                <div className="border-t pt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                  <span>上次同步：{time(g.sub_last_updated_at)}</span>
                  {info.expire !== undefined && (
                    <span>
                      到期时间：{info.expire === 0 ? "长期有效" : new Date(info.expire * 1000).toLocaleDateString("zh-CN")}
                    </span>
                  )}
                  <Button
                    size="xs"
                    variant="ghost"
                    className="ml-auto text-primary hover:text-primary"
                    onClick={() => onOpenGroup?.(num(g.id))}
                  >
                    查看节点
                    <ExternalLink className="size-3" />
                  </Button>
                </div>
              </article>
            )
          })}
        </div>
      ) : (
        <div className="surface flex flex-col items-center justify-center gap-3 py-16 text-center">
          <div className="empty-icon">
            <Rss />
          </div>
          <h2 className="font-semibold text-base">尚未添加远程订阅</h2>
          <p className="text-xs text-muted-foreground max-w-md">
            添加 HTTPS 订阅链接后，可一键同步全部节点并查看剩余流量与到期时间。
          </p>
          <Button onClick={create}>
            <Plus />
            新增订阅
          </Button>
        </div>
      )}

      <Dialog
        open={draft !== null}
        onOpenChange={(v) => {
          if (!v && !a.busy) setDraft(null)
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{num(draft?.id) ? "编辑订阅" : "新增订阅"}</DialogTitle>
            <DialogDescription>填写机场提供的 HTTPS 订阅地址与自动更新策略。</DialogDescription>
          </DialogHeader>
          {draft && (
            <div className="grid gap-3.5">
              <TextField r={draft} onChange={setDraft} k="name" label="订阅名称" placeholder="例如：主力机场" />
              <TextField
                r={draft}
                onChange={setDraft}
                k="sub_url"
                label="订阅地址（HTTPS）"
                placeholder="https://example.com/api/v1/client/subscribe?token=..."
              />
              <div className="grid gap-3 sm:grid-cols-2">
                <TextField
                  r={draft}
                  onChange={setDraft}
                  k="sub_auto_update_min"
                  label="自动更新间隔（分钟，0 为手动）"
                  type="number"
                />
                <BoolField r={draft} onChange={setDraft} k="sub_use_proxy" label="通过当前代理更新" />
              </div>
            </div>
          )}
          {a.error && (
            <div role="alert" className="text-sm text-destructive">
              {a.error}
            </div>
          )}
          <DialogFooter>
            <Button variant="outline" disabled={a.busy} onClick={() => setDraft(null)}>
              取消
            </Button>
            <Button
              disabled={a.busy || !str(draft?.name).trim() || !str(draft?.sub_url).trim()}
              onClick={() =>
                draft &&
                void a.run(
                  async () => {
                    const isNew = !num(draft.id)
                    const saved = rec(await invoke("SaveGroup", draft))
                    setDraft(null)
                    if (isNew) {
                      try {
                        const r = rec(await invoke("UpdateSubscription", num(saved.id)))
                        a.setMessage(formatSubSyncMsg("已添加并同步订阅", r))
                      } catch (e) {
                        await refresh()
                        throw Error("订阅已保存，但首次拉取失败：" + errorText(e))
                      }
                    }
                  },
                  num(draft.id) ? "订阅设置已保存" : ""
                )
              }
            >
              {num(draft?.id) ? "保存" : "添加并同步"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={importOpen}
        onOpenChange={(v) => {
          if (!a.busy) setImportOpen(v)
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>导入节点</DialogTitle>
            <DialogDescription>粘贴节点分享链接、Base64 订阅内容或 Clash YAML 节点配置。</DialogDescription>
          </DialogHeader>
          <Field name="目标分组">
            <Choice
              value={gid}
              options={list(s.groups).map((g) => ({ value: str(g.id), label: str(g.name) }))}
              onChange={setGid}
            />
          </Field>
          <Field name="节点链接或配置">
            <Textarea
              rows={5}
              className="font-mono text-xs"
              placeholder="粘贴分享链接或 Clash YAML 配置…"
              value={content}
              onChange={(e) => setContent(e.target.value)}
            />
          </Field>
          {a.error && (
            <div role="alert" className="text-sm text-destructive">
              {a.error}
            </div>
          )}
          <DialogFooter>
            <Button variant="outline" disabled={a.busy} onClick={() => setImportOpen(false)}>
              取消
            </Button>
            <Button
              disabled={a.busy || !gid || !content.trim()}
              onClick={() =>
                void a.run(async () => {
                  const r = rec(await invoke("ImportContent", Number(gid), content))
                  const errors = asList(r.errors)
                  a.setMessage(
                    `已导入 ${asList(r.imported).length} 个节点${errors.length ? `（跳过 ${errors.length} 项）` : ""}`
                  )
                  if (!errors.length) {
                    setContent("")
                    setImportOpen(false)
                  }
                })
              }
            >
              导入
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

function PolicyPage({ snapshot, refresh }: Props) {
  const confirmAction = useConfirm()
  const p = rec(rec(snapshot).policy)
  const s = rec(snapshot)
  const a = useAction(refresh)
  const [draft, setDraft] = useState<JSONRecord | null>(null)
  const [gid, setGid] = useState("")
  const [raw, setRaw] = useState("")
  const [preview, setPreview] = useState<JSONValue | undefined>()
  const [previewOnly, setPreviewOnly] = useState(false)
  const [showImport, setShowImport] = useState(false)

  const d = draft || p
  const groups = list(d.groups)
  const group = groups.find((g) => g.id === gid) || groups[0]
  const activeGid = str(group?.id)
  const dirty = draft !== null
  const stale = dirty && draft.revision !== p.revision
  const setGroup = (g: JSONRecord) => setDraft({ ...clone(d), groups: groups.map((x) => (x.id === g.id ? g : x)) })
  const allTargets = targets({ ...s, policy: d }).filter((t) => t.value !== "block" && t.value !== "group:" + activeGid)
  const refs = group
    ? asList(group.outbounds).length
      ? asList(group.outbounds)
      : asList(group.members).map((v) => "profile:" + v)
    : []
  const setRefs = (v: JSONValue[]) =>
    group &&
    setGroup({
      ...group,
      members: [],
      selected: 0,
      outbounds: v,
      default_outbound: v.includes(group.default_outbound || "profile:" + group.selected)
        ? group.default_outbound || "profile:" + group.selected
        : "",
    })
  const mode = snapshot.status.routing_name
  const inRules = snapshot.status.running && !snapshot.status.core_external && !["全局代理", "直连模式"].includes(mode)
  const save = () =>
    void a.run(async () => {
      await invoke("SavePolicy", d)
      setDraft(null)
      setPreview(undefined)
    }, inRules ? "已保存覆写，后续连接按新规则分流" : "已保存覆写，连接节点并切换至规则模式后生效")

  return (
    <>
      <Header
        title="代理组与覆写"
        subtitle="将应用或域名分配到指定代理组。规则模式下保存会重载内核，已有连接可能断开。"
        extra={
          <>
            <Button variant="outline" size="sm" onClick={() => setShowImport(!showImport)}>
              导入 JSON
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={a.busy}
              onClick={() =>
                void a.run(
                  async () => {
                    setRaw(await invoke<string>("ExportGroupJSON", d))
                    setShowImport(true)
                  },
                  "原生组 JSON 已生成",
                  false
                )
              }
            >
              原生导出
            </Button>
            <Download raw={JSON.stringify(d, null, 2)} name="velora-policy.json" />
            {dirty && (
              <Button variant="ghost" size="sm" disabled={a.busy} onClick={() => setDraft(null)}>
                放弃更改
              </Button>
            )}
            <Button size="sm" disabled={!dirty || stale || a.busy} onClick={save}>
              保存覆写
            </Button>
          </>
        }
      />
      <Notice a={a} />
      <Box title="内置分流 · 节点模式" extra={
        <Button size="sm" variant="outline" disabled={a.busy || stale || dirty}
          onClick={() => void a.run(async () => {
            const next = builtinPolicy(snapshot.policy, snapshot.profiles)
            setDraft(rec(next))
            setGid("velora-choice")
            setShowImport(false)
          }, "已合并到草稿，保留现有规则。检查代理组后点击「保存覆写」。", false)}>
          载入内置分流
        </Button>
      }>
        <p className="text-xs text-muted-foreground leading-relaxed">
          添加 8 个手动组和脚本中的 5 条自定义域名规则。可在实时连接中右键指定代理组。
          {snapshot.profiles.length > 8
            ? "节点超过 8 个，请自行勾选组成员。"
            : snapshot.profiles.length > 1
              ? "包含现有节点及延迟选优组，保存后可能启动额外的 Xray 进程并定时测速。"
              : "默认使用当前连接的节点。"}
          完整 DNS、远程规则集、故障转移和负载均衡请用「内核管理 → Mihomo → 内置覆写」。
        </p>
      </Box>
      {stale && (
        <div role="alert" className="flex items-center justify-between rounded-lg border border-destructive/30 bg-destructive/8 p-3 text-destructive text-sm">
          <span>策略配置已在其他操作中更新，当前草稿无法直接覆盖。</span>
          <Button size="sm" variant="outline" onClick={() => setDraft(null)}>
            丢弃并重载
          </Button>
        </div>
      )}

      {showImport && (
        <Box title="JSON 导入 / 导出预览">
          <FileJSON
            onChange={(v) => {
              setRaw(v)
              setPreview(undefined)
            }}
          />
          <Textarea
            rows={5}
            className="font-mono text-xs"
            value={raw}
            spellCheck={false}
            onChange={(e) => {
              setRaw(e.target.value)
              setPreview(undefined)
            }}
          />
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              disabled={a.busy || !raw.trim()}
              onClick={() =>
                void a.run(
                  async () => {
                    try {
                      const candidate = await invoke<JSONRecord>("ImportPolicyJSON", raw)
                      setPreview(candidate)
                      setPreviewOnly(false)
                    } catch (e) {
                      setPreview(parseEditorJSON(raw))
                      setPreviewOnly(true)
                      a.setError("只读查看：" + errorText(e))
                    }
                  },
                  "",
                  false
                )
              }
            >
              解析预览
            </Button>
            <Download raw={raw} name="proxy-groups.json" />
            <Button size="sm" variant="outline" onClick={() => setShowImport(false)}>
              收起
            </Button>
          </div>
          {preview !== undefined && (
            <>
              <JsonForm value={preview} readonly onChange={() => {}} />
              {!previewOnly && (
                <Button
                  size="sm"
                  onClick={() => {
                    setDraft(rec(preview))
                    setPreview(undefined)
                    setShowImport(false)
                  }}
                >
                  载入草稿
                </Button>
              )}
            </>
          )}
        </Box>
      )}

      <div className="grid gap-3.5 lg:grid-cols-[240px_minmax(0,1fr)]">
        <Box
          title="策略组列表"
          extra={
            <Button
              size="xs"
              variant="outline"
              onClick={() => {
                const id = Array.from(crypto.getRandomValues(new Uint8Array(16)), (x) =>
                  x.toString(16).padStart(2, "0")
                ).join("")
                setDraft({
                  ...clone(d),
                  groups: [
                    ...groups,
                    {
                      id,
                      name: "新建策略组",
                      type: "selector",
                      members: [],
                      outbounds: ["proxy", "direct"],
                      interrupt_exist_connections: false,
                    },
                  ],
                })
                setGid(id)
              }}
            >
              <Plus />
              新增
            </Button>
          }
        >
          <div className="space-y-1">
            {groups.map((g) => (
              <button
                type="button"
                key={str(g.id)}
                className={cn(
                  "flex w-full items-center justify-between rounded-md px-3 py-2 text-left text-sm transition-colors",
                  activeGid === str(g.id)
                    ? "bg-primary/12 text-primary font-medium"
                    : "hover:bg-muted text-foreground"
                )}
                onClick={() => setGid(str(g.id))}
              >
                <span className="truncate">{str(g.name)}</span>
                <Badge variant="outline" className="text-[11px] ml-2">
                  {g.type === "urltest" ? "自动测速" : "手动选择"}
                </Badge>
              </button>
            ))}
            {!groups.length && (
              <div className="py-6 text-center text-xs text-muted-foreground">
                暂无自定义策略组，点击右上角「新增」创建
              </div>
            )}
          </div>
        </Box>

        <Box
          title={group ? `编辑策略组 · ${str(group.name)}` : "策略组参数"}
          extra={
            group && (
              <Button
                size="xs"
                variant="ghost"
                className="text-destructive hover:text-destructive"
                onClick={async () => {
                  if (await confirmAction(`确定删除策略组「${str(group.name)}」？`)) {
                    setDraft({ ...clone(d), groups: groups.filter((g) => g.id !== activeGid) })
                    setGid("")
                  }
                }}
              >
                <Trash2 />
                删除此组
              </Button>
            )
          }
        >
          {group ? (
            <div className="space-y-3.5">
              <div className="grid gap-3 md:grid-cols-2">
                <TextField r={group} onChange={setGroup} k="name" label="策略组名称" />
                <TextField r={group} onChange={setGroup} k="tag" label="原生出站 Tag（可选）" />
                <PickField
                  r={group}
                  onChange={(g) =>
                    setGroup(
                      g.type === "selector"
                        ? { ...g, url: "", interval: "", tolerance: null, idle_timeout: "" }
                        : { ...g, default_outbound: "", selected: 0 }
                    )
                  }
                  k="type"
                  label="策略类型"
                  options={[
                    { value: "selector", label: "手动选择 (selector)" },
                    { value: "urltest", label: "自动延迟优选 (urltest)" },
                  ]}
                />
                <BoolField r={group} onChange={setGroup} k="interrupt_exist_connections" label="切换时中断已有连接" />
              </div>

              <Field name="候选出站顺序">
                <div className="space-y-2">
                  {refs.map((v, i) => (
                    <div className="flex items-center gap-1.5" key={i}>
                      <div className="flex-1 min-w-0">
                        <Choice
                          value={str(v)}
                          options={allTargets}
                          onChange={(value) => setRefs(refs.map((x, j) => (i === j ? value : x)))}
                        />
                      </div>
                      <Button size="icon-sm" variant="ghost" disabled={i === 0} onClick={() => setRefs(move(refs, i, -1))}>
                        ↑
                      </Button>
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        disabled={i === refs.length - 1}
                        onClick={() => setRefs(move(refs, i, 1))}
                      >
                        ↓
                      </Button>
                      <Button size="icon-sm" variant="ghost" onClick={() => setRefs(refs.filter((_, j) => i !== j))}>
                        <X className="size-3.5" />
                      </Button>
                    </div>
                  ))}
                  <Button variant="outline" size="sm" onClick={() => setRefs([...refs, "proxy"])}>
                    <Plus />
                    添加候选出站
                  </Button>
                </div>
              </Field>

              {group.type === "selector" ? (
                <PickField
                  r={{
                    ...group,
                    default_outbound: group.default_outbound || (group.selected ? "profile:" + group.selected : ""),
                  }}
                  onChange={(g) => setGroup({ ...g, members: [], selected: 0, outbounds: refs })}
                  k="default_outbound"
                  label="默认选中出站"
                  options={[{ value: "", label: "默认首项" }, ...allTargets.filter((t) => refs.includes(t.value))]}
                />
              ) : (
                <div className="grid gap-3 md:grid-cols-2">
                  <TextField r={group} onChange={setGroup} k="url" label="测速 URL" placeholder="https://www.gstatic.com/generate_204" />
                  <TextField r={group} onChange={setGroup} k="interval" label="测速间隔（如 3m）" />
                  <Field name="切换容差（ms，可选）">
                    <Input
                      type="number"
                      min={0}
                      max={65535}
                      value={str(group.tolerance)}
                      onChange={(e) =>
                        setGroup({ ...group, tolerance: e.target.value === "" ? null : Number(e.target.value) })
                      }
                    />
                  </Field>
                  <TextField r={group} onChange={setGroup} k="idle_timeout" label="闲置超时（如 30m）" />
                </div>
              )}
            </div>
          ) : (
            <div className="py-8 text-center text-sm text-muted-foreground">
              从左侧选择或新建一个策略组以配置候选节点。
            </div>
          )}
        </Box>
      </div>

      <Box
        title="快捷分流覆写规则"
        description="优先于常规路由方案匹配，适合针对特定域名、网段或本地应用单独指定出口"
        extra={
          <Button
            size="xs"
            variant="outline"
            onClick={() =>
              setDraft({ ...clone(d), rules: [...list(d.rules), { kind: "domain_suffix", value: "", target: "proxy" }] })
            }
          >
            <Plus />
            新增覆写规则
          </Button>
        }
      >
        <div className="max-w-sm">
          <PickField
            r={d}
            onChange={setDraft}
            k="default_target"
            label="默认兜底出站"
            options={[
              { value: "", label: "沿用当前路由方案" },
              ...targets({ ...s, policy: d }).filter((t) => t.value === "proxy" || t.value.startsWith("group:")),
            ]}
          />
        </div>
        {list(d.rules).length > 0 ? (
          <div className="space-y-2 pt-1">
            {list(d.rules).map((r, i) => (
              <div className="flex flex-wrap items-center gap-2 rounded-md border bg-muted/15 p-2" key={i}>
                <div className="w-36">
                  <Choice
                    value={str(r.kind)}
                    options={[
                      { value: "domain", label: "完整域名" },
                      { value: "domain_suffix", label: "域名后缀" },
                      { value: "ip_cidr", label: "IP 网段" },
                      { value: "process_name", label: "进程名称" },
                      { value: "process_path", label: "进程路径" },
                    ]}
                    onChange={(v) =>
                      setDraft({
                        ...clone(d),
                        rules: list(d.rules).map((x, j) => (i === j ? { ...x, kind: v } : x)),
                      })
                    }
                  />
                </div>
                <div className="min-w-36 flex-1">
                  <Input
                    placeholder="输入匹配值，例如 google.com 或 chrome.exe"
                    value={str(r.value)}
                    onChange={(e) =>
                      setDraft({
                        ...clone(d),
                        rules: list(d.rules).map((x, j) => (i === j ? { ...x, value: e.target.value } : x)),
                      })
                    }
                  />
                </div>
                <div className="w-40">
                  <Choice
                    value={str(r.target)}
                    options={targets({ ...s, policy: d })}
                    onChange={(v) =>
                      setDraft({
                        ...clone(d),
                        rules: list(d.rules).map((x, j) => (i === j ? { ...x, target: v } : x)),
                      })
                    }
                  />
                </div>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  disabled={i === 0}
                  onClick={() => setDraft({ ...clone(d), rules: move(list(d.rules), i, -1) })}
                >
                  ↑
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  disabled={i === list(d.rules).length - 1}
                  onClick={() => setDraft({ ...clone(d), rules: move(list(d.rules), i, 1) })}
                >
                  ↓
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  onClick={() => setDraft({ ...clone(d), rules: list(d.rules).filter((_, j) => i !== j) })}
                >
                  <Trash2 className="size-3.5" />
                </Button>
              </div>
            ))}
          </div>
        ) : (
          <p className="text-xs text-muted-foreground">暂无自定义覆写规则（在「实时连接」页面也可一键添加应用或域名分流）。</p>
        )}
      </Box>
    </>
  )
}

function Connections({ snapshot, refresh }: Props) {
  const s = rec(snapshot)
  const status = rec(s.status)
  const a = useAction(refresh)
  const [query, setQuery] = useState("")
  const [group, setGroup] = useState(true)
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
    let disposed = false
    let timer = 0
    setLive(null)
    setLiveError("")
    if (!canRead) return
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
  }, [canRead, coreIdentity, readVersion])

  const rows = (canRead && live ? live : []).filter((c) =>
    [c.host, c.domain, c.destination_ip, c.process_name, c.process_path, c.outbound, c.rule]
      .join(" ")
      .toLowerCase()
      .includes(query.toLowerCase())
  )
  const app = (c: JSONRecord) => str(c.process_name || c.process_path || "其他流量")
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
                className="pl-9"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="搜索应用、域名、出站…"
              />
            </div>
            <Button variant="outline" size="sm" onClick={() => setGroup(!group)}>
              {group ? "按应用分组" : "平铺列表"}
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
              </div>
              <div className="font-semibold text-lg tabular-nums">{status.running ? rows.length : 0}</div>
            </Box>
          </div>

          <Box>
            {(group ? [...new Set(rows.map(app))] : ["全部"]).map((key) => (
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
                      {rows.filter((c) => app(c) === key).length}
                    </Badge>
                  </Button>
                )}
                {(!group || !closed.includes(key)) &&
                  rows
                    .filter((c) => !group || app(c) === key)
                    .map((c) => (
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
                          ? "正在读取实时连接…"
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

const routingFields = [
  { key: "domains", label: "完整域名", group: "域名", placeholder: "example.com" },
  { key: "domain_suffixes", label: "域名后缀", group: "域名", placeholder: "google.com" },
  { key: "domain_keywords", label: "域名关键词", group: "域名", placeholder: "openai" },
  { key: "domain_regexes", label: "域名正则", group: "域名", placeholder: "^.+\\.example\\.com$" },
  { key: "ip_cidrs", label: "IP 地址段（CIDR）", group: "地址", placeholder: "192.168.0.0/16" },
  { key: "rule_sets", label: "规则集", group: "地址", placeholder: "geoip-cn / geosite-cn" },
  { key: "ports", label: "目标端口", group: "应用与端口", placeholder: "443" },
  { key: "process_names", label: "应用进程名", group: "应用与端口", placeholder: "chrome.exe" },
  { key: "process_paths", label: "应用路径", group: "应用与端口", placeholder: "C:\\Program Files\\App\\app.exe" },
]

const targetName = (v: unknown) => ({ proxy: "代理", direct: "直连", block: "拦截" } as Record<string, string>)[str(v)] || str(v)

function routeSummary(v: unknown) {
  try {
    const c = rec(parseEditorJSON(str(v) || "{}"))
    return (
      routingFields
        .filter((f) => asList(c[f.key]).some((x) => x !== "" && x !== null))
        .map((f) => f.label + "：" + asList(c[f.key]).filter((x) => x !== "" && x !== null).join("、"))
        .join(" · ") || "无匹配条件"
    )
  } catch {
    return "条件格式无法读取"
  }
}

function Routing({ snapshot, refresh }: Props) {
  const confirmAction = useConfirm()
  const s = rec(snapshot)
  const a = useAction(refresh)
  const [draft, setDraft] = useState<JSONRecord | null>(null)
  const [conditions, setConditions] = useState<JSONRecord>({})
  const [selectedFields, setSelectedFields] = useState<string[]>([])
  const [nextField, setNextField] = useState("domains")
  const [test, setTest] = useState("")
  const [result, setResult] = useState<JSONRecord | null>(null)

  const id = num(rec(s.settings).active_routing_id)
  const create = () => {
    setDraft({
      id: 0,
      routing_profile_id: id,
      name: "",
      enabled: true,
      invert: false,
      sort_order: list(s.routing_rules).length,
      action: "proxy",
    })
    setConditions({})
    setSelectedFields([])
    setNextField("domains")
  }
  const available = routingFields.filter((f) => !selectedFields.includes(f.key))

  const submit = () =>
    draft &&
    void a.run(async () => {
      const next = { ...conditions }
      for (const f of routingFields) {
        if (!selectedFields.includes(f.key)) {
          delete next[f.key]
          continue
        }
        const rows = asList(next[f.key])
          .map((v) => String(v).trim())
          .filter(Boolean)
        if (f.key === "ports") {
          if (rows.some((v) => !/^\d+$/.test(v) || Number(v) < 1 || Number(v) > 65535))
            throw Error("端口必须是 1–65535 的整数")
          next[f.key] = rows.map(Number)
        } else {
          next[f.key] = rows
        }
      }
      await invoke("SaveRoutingRule", { ...draft, conditions_json: JSON.stringify(next) })
      setDraft(null)
    }, "路由规则已保存并应用")

  return (
    <>
      <Header
        title="路由规则"
        subtitle="按优先级顺序匹配域名、IP 网段与本地进程，修改后自动热重载运行核心"
        extra={
          <Button onClick={create} disabled={a.busy}>
            <Plus />
            新增规则
          </Button>
        }
      />
      <Notice a={a} />

      <div className="grid gap-3.5 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.25fr)]">
        <Box title="当前路由方案" description="切换路由预设方案与查看对应的分流规则列表">
          <Choice
            value={String(id)}
            options={list(s.routing_profiles).map((r) => ({ value: str(r.id), label: str(r.name) }))}
            onChange={(v) =>
              void a.run(async () => {
                await invoke("SelectRouting", Number(v))
                setDraft(null)
                setResult(null)
              }, "已切换路由方案")
            }
          />
        </Box>

        <Box title="规则命中测试" description="输入域名或 IP 地址，立即检验在当前方案下的流量出口">
          <div className="flex gap-2">
            <Input
              value={test}
              onChange={(e) => setTest(e.target.value)}
              placeholder="输入域名或 IP，例如 openai.com 或 192.168.1.1"
              onKeyDown={(e) => {
                if (e.key === "Enter" && test.trim() && !a.busy) {
                  void a.run(
                    async () => setResult(rec(await invoke<JSONValue>("TestRule", { routing_profile_id: id, target: test }))),
                    "",
                    false
                  )
                }
              }}
            />
            <Button
              disabled={a.busy || !test.trim()}
              onClick={() =>
                void a.run(
                  async () => setResult(rec(await invoke<JSONValue>("TestRule", { routing_profile_id: id, target: test }))),
                  "",
                  false
                )
              }
            >
              测试
            </Button>
          </div>
          {result && (
            <div className="flex flex-wrap items-center gap-2 rounded-md border bg-muted/30 px-3 py-2 text-xs">
              <span className="font-mono font-medium text-foreground">{str(result.target)}</span>
              <span className="text-muted-foreground">→</span>
              <Badge
                variant={
                  result.action === "block"
                    ? "destructive"
                    : result.action === "direct"
                      ? "outline"
                      : "default"
                }
              >
                {targetName(result.action)}
              </Badge>
              {str(result.matched_rule) && (
                <span className="text-muted-foreground">命中规则：{str(result.matched_rule)}</span>
              )}
              {str(result.reason) && <span className="text-muted-foreground">({str(result.reason)})</span>}
            </div>
          )}
        </Box>
      </div>

      <div className="surface overflow-hidden">
        <div className="grid grid-cols-[minmax(0,1fr)_5.5rem_5rem_5.5rem] gap-3 border-b bg-muted/40 px-4 py-2.5 text-xs font-semibold text-muted-foreground">
          <span>规则名称与匹配条件</span>
          <span>启用状态</span>
          <span>流量去向</span>
          <span className="text-right">操作</span>
        </div>
        {list(s.routing_rules).map((r) => (
          <div
            key={str(r.id)}
            className="grid grid-cols-[minmax(0,1fr)_5.5rem_5rem_5.5rem] gap-3 items-center border-b px-4 py-3 last:border-0 hover:bg-muted/25 transition-colors"
          >
            <div className="min-w-0">
              <div className="font-medium truncate flex items-center gap-2">
                <span>{str(r.name)}</span>
                {r.invert === true && <Badge variant="outline" className="text-[10px]">反向</Badge>}
              </div>
              <div className="text-xs text-muted-foreground truncate mt-0.5" title={routeSummary(r.conditions_json)}>
                {routeSummary(r.conditions_json)}
              </div>
            </div>
            <div>
              <Toggle
                disabled={a.busy}
                value={r.enabled === true}
                onChange={(next) =>
                  void a.run(
                    () => invoke("SaveRoutingRule", { ...r, enabled: next }),
                    next ? `已启用「${str(r.name)}」` : `已停用「${str(r.name)}」`
                  )
                }
              />
            </div>
            <div>
              <Badge
                variant={
                  r.action === "block" ? "destructive" : r.action === "direct" ? "outline" : "secondary"
                }
              >
                {targetName(r.action)}
              </Badge>
            </div>
            <div className="flex justify-end gap-1">
              <Button
                variant="ghost"
                size="icon-sm"
                title="编辑规则"
                aria-label={"编辑 " + str(r.name)}
                onClick={() => {
                  try {
                    const c = rec(parseEditorJSON(str(r.conditions_json) || "{}"))
                    setConditions(c)
                    setSelectedFields(
                      routingFields
                        .filter((f) => asList(c[f.key]).some((x) => x !== "" && x !== null))
                        .map((f) => f.key)
                    )
                    setDraft(clone(r))
                  } catch (e) {
                    a.setError(errorText(e))
                  }
                }}
              >
                <Pencil />
              </Button>
              <Button
                size="icon-sm"
                variant="ghost"
                title="删除规则"
                aria-label={"删除 " + str(r.name)}
                disabled={a.busy}
                onClick={async () => {
                  if (await confirmAction(`确定删除规则「${str(r.name)}」？`))
                    void a.run(() => invoke("DeleteRoutingRule", r.id), "规则已删除")
                }}
              >
                <Trash2 />
              </Button>
            </div>
          </div>
        ))}
        {!list(s.routing_rules).length && (
          <div className="text-sm text-muted-foreground py-12 text-center">
            当前路由方案暂无自定义规则（例如全局代理 / 直连预设会直接按方案默认出口转发）。
          </div>
        )}
      </div>

      <Dialog
        open={draft !== null}
        onOpenChange={(v) => {
          if (!v && !a.busy) setDraft(null)
        }}
      >
        <DialogContent className="sm:max-w-2xl max-h-[88vh] overflow-auto">
          <DialogHeader>
            <DialogTitle>{num(draft?.id) ? "编辑规则" : "新增规则"}</DialogTitle>
            <DialogDescription>配置规则优先级、流量出口及一项或多项匹配条件。</DialogDescription>
          </DialogHeader>
          {draft && (
            <div className="space-y-4">
              <div className="grid gap-3.5 sm:grid-cols-3">
                <div className="sm:col-span-1">
                  <TextField r={draft} onChange={setDraft} k="name" label="规则名称" placeholder="例如：局域网直连" />
                </div>
                <PickField
                  r={draft}
                  onChange={setDraft}
                  k="action"
                  label="流量去向"
                  options={targets(s)
                    .filter((t) => ["proxy", "direct", "block"].includes(t.value))
                    .map((t) => ({ ...t, label: targetName(t.value) }))}
                />
                <TextField r={draft} onChange={setDraft} k="sort_order" label="匹配优先级（越小越优先）" type="number" />
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <BoolField r={draft} onChange={setDraft} k="enabled" label="启用规则" />
                <BoolField r={draft} onChange={setDraft} k="invert" label="反向匹配（排除上述条件）" />
              </div>

              <div className="border-t pt-3.5 space-y-3">
                <div className="flex items-center justify-between">
                  <h3 className="text-sm font-semibold">匹配条件</h3>
                  <span className="text-xs text-muted-foreground">每行填写一条记录</span>
                </div>

                {["域名", "地址", "应用与端口"].map((grp) => {
                  const activeInGroup = routingFields.filter(
                    (f) => f.group === grp && selectedFields.includes(f.key)
                  )
                  if (!activeInGroup.length) return null
                  return (
                    <div key={grp} className="space-y-2.5">
                      {activeInGroup.map((f) => (
                        <div key={f.key} className="rounded-lg border bg-muted/20 p-3 space-y-2">
                          <div className="flex items-center justify-between">
                            <span className="text-xs font-semibold text-foreground">{f.label}</span>
                            <Button
                              variant="ghost"
                              size="icon-xs"
                              aria-label={"移除 " + f.label}
                              onClick={() => setSelectedFields((prev) => prev.filter((k) => k !== f.key))}
                            >
                              <Trash2 />
                            </Button>
                          </div>
                          <Textarea
                            aria-label={f.label}
                            className="font-mono text-xs"
                            rows={Math.min(4, Math.max(2, asList(conditions[f.key]).length))}
                            value={asList(conditions[f.key]).join("\n")}
                            onChange={(e) => setConditions({ ...conditions, [f.key]: e.target.value.split("\n") })}
                            placeholder={f.placeholder + "（每行一项）"}
                          />
                        </div>
                      ))}
                    </div>
                  )
                })}

                {available.length > 0 && (
                  <div className="flex gap-2 items-center">
                    <div className="relative flex-1 min-w-0">
                      <select
                        className="native-select appearance-none pr-8"
                        aria-label="新增条件类型"
                        value={available.some((f) => f.key === nextField) ? nextField : available[0].key}
                        onChange={(e) => setNextField(e.target.value)}
                      >
                        {available.map((f) => (
                          <option key={f.key} value={f.key}>
                            {f.group} · {f.label}
                          </option>
                        ))}
                      </select>
                      <ChevronDown className="pointer-events-none absolute right-2.5 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
                    </div>
                    <Button
                      variant="outline"
                      onClick={() => {
                        const key = available.some((f) => f.key === nextField) ? nextField : available[0].key
                        setSelectedFields((prev) => [...prev, key])
                      }}
                    >
                      <Plus />
                      添加条件
                    </Button>
                  </div>
                )}
              </div>
            </div>
          )}
          {a.error && (
            <div role="alert" className="text-sm text-destructive">
              {a.error}
            </div>
          )}
          <DialogFooter>
            <Button variant="outline" disabled={a.busy} onClick={() => setDraft(null)}>
              取消
            </Button>
            <Button
              disabled={a.busy || !str(draft?.name).trim() || !selectedFields.length}
              onClick={submit}
            >
              保存规则
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

function Logs({ snapshot, refresh }: Props) {
  const s = rec(snapshot)
  const a = useAction(refresh)
  const [q, setQ] = useState("")
  const [level, setLevel] = useState("")
  const logs = list(s.logs).filter(
    (l) => (!level || l.level === level) && [l.message, l.source].join(" ").toLowerCase().includes(q.toLowerCase())
  )
  return (
    <>
      <Header
        title="运行日志"
        subtitle="实时记录守护进程、连接校验、订阅同步与内核状态事件"
        extra={
          <div className="relative w-60">
            <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
            <Input className="pl-9" value={q} onChange={(e) => setQ(e.target.value)} placeholder="搜索日志关键字…" />
          </div>
        }
      />
      <div className="flex flex-wrap items-center gap-2">
        <div className="w-36">
          <Choice
            value={level}
            options={[
              { value: "", label: "全部级别" },
              { value: "info", label: "INFO 信息" },
              { value: "warn", label: "WARN 警告" },
              { value: "error", label: "ERROR 错误" },
              { value: "debug", label: "DEBUG 调试" },
            ]}
            onChange={setLevel}
          />
        </div>
        <Button variant="outline" size="sm" disabled={a.busy} onClick={() => void a.run(() => invoke("RefreshRecentLogs"))}>
          <RefreshCw />
          刷新
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={a.busy}
          onClick={() => void a.run(() => invoke("ClearLocalLogs"), "已清空当前日志显示")}
        >
          清空显示
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={a.busy}
          onClick={() =>
            void a.run(
              async () => {
                const r = await invoke<unknown>("ExportDiagnostics")
                a.setMessage(typeof r === "string" ? r : "已导出脱敏诊断报告：" + str(rec(r).path))
              },
              "",
              false
            )
          }
        >
          导出诊断报告
        </Button>
      </div>
      <Notice a={a} />
      <Box className="p-0 overflow-hidden">
        <div className="max-h-[62vh] overflow-auto divide-y font-mono text-xs">
          {logs.map((l, i) => (
            <div key={i} className="flex items-start gap-2.5 px-4 py-2 hover:bg-muted/25">
              <span className="shrink-0 text-muted-foreground tabular-nums">{time(l.timestamp)}</span>
              <Badge
                variant={l.level === "error" ? "destructive" : l.level === "warn" ? "secondary" : "outline"}
                className="uppercase text-[10px] px-1.5 py-0 shrink-0"
              >
                {str(l.level)}
              </Badge>
              <span className="shrink-0 text-primary font-medium">[{str(l.source)}]</span>
              <span className="break-all text-foreground">{str(l.message)}</span>
            </div>
          ))}
          {!logs.length && (
            <div className="py-12 text-center font-sans text-sm text-muted-foreground">暂无符合条件的运行日志</div>
          )}
        </div>
      </Box>
    </>
  )
}

function FontPicker({ settings, onChange }: { settings: JSONRecord; onChange: (v: JSONRecord) => void }) {
  const [families, setFamilies] = useState<string[]>([])
  const [query, setQuery] = useState("")
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState("")
  const load = () => {
    setLoading(true)
    setError("")
    void invoke<string[]>("FontFamilies")
      .then((values) =>
        setFamilies(
          [...new Set(values.filter((v) => typeof v === "string" && v.trim()))].sort((a, b) =>
            a.localeCompare(b, "zh-CN")
          )
        )
      )
      .catch((e) => setError(errorText(e)))
      .finally(() => setLoading(false))
  }
  useEffect(() => {
    load()
  }, [])
  const current = settings.ui_font_mode === "custom" ? str(settings.ui_font_family) : ""
  const visible = families.filter(
    (f) => !query.trim() || f.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase())
  )
  const installed = families.includes(current)
  const options = [
    { value: "", label: "跟随系统默认界面字体" },
    ...(current && installed && !visible.includes(current) ? [{ value: current, label: current }] : []),
    ...visible.slice(0, 150).map((f) => ({ value: f, label: f })),
  ]
  return (
    <div className="space-y-2.5 md:col-span-2">
      <Field name="全局字体">
        <div className="flex flex-wrap gap-2">
          <div className="min-w-40 flex-1">
            <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜索本机已安装字体" />
          </div>
          <Button variant="outline" size="sm" disabled={loading} onClick={load}>
            刷新字体
          </Button>
        </div>
        <Choice
          disabled={loading}
          value={current}
          options={options}
          onChange={(v) => {
            if (!v) onChange({ ...settings, ui_font_mode: "system", ui_font_family: "" })
            else if (families.includes(v)) onChange({ ...settings, ui_font_mode: "custom", ui_font_family: v })
          }}
        />
        {loading && <div className="text-xs text-muted-foreground">正在读取本机字体…</div>}
        {error && (
          <div role="alert" className="text-xs text-destructive">
            字体读取失败：{error}
          </div>
        )}
        {!loading && !error && (
          <div className="text-xs text-muted-foreground">
            本机 {families.length} 种字体 · 匹配 {visible.length}
            {visible.length > 150 ? "（仅展示前 150 项，请输入关键词筛选）" : ""}
          </div>
        )}
        {current && !loading && !installed && (
          <div className="text-xs text-destructive">已保存字体当前不可用，请选择系统默认或其他已安装字体。</div>
        )}
      </Field>
      <div
        className="rounded-lg border bg-muted/30 px-3.5 py-2.5"
        style={{
          fontFamily: current && installed ? JSON.stringify(current) + ", system-ui, sans-serif" : "system-ui, sans-serif",
          fontSize: Math.max(100, Math.min(150, num(settings.text_scale_percent) || 100)) / 100 + "rem",
        }}
      >
        字体排版预览 · Velora 代理工作台 Aa 0123 · <span className="font-semibold text-primary">连接延迟 38 ms</span>
      </div>
    </div>
  )
}

const accentChoices = [
  { id: "graphite", label: "石墨灰", color: "#303236" },
  { id: "cyan", label: "晴空蓝", color: "#0284c7" },
  { id: "emerald", label: "翡翠绿", color: "#059669" },
  { id: "blue", label: "深海蓝", color: "#2563eb" },
  { id: "amber", label: "琥珀金", color: "#d97706" },
  { id: "rose", label: "珊瑚红", color: "#e11d48" },
  { id: "violet", label: "暮光紫", color: "#6d28d9" },
]

function lanValidation(d: JSONRecord): string {
  const ip = str(d.lan_listen_addr).split(".")
  if (ip.length !== 4 || ip.some((x) => !/^(0|[1-9][0-9]{0,2})$/.test(x) || Number(x) > 255))
    return "请输入本机明确的 IPv4 私网地址。"
  const [a, b] = ip.map(Number)
  if (!(a === 10 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168)))
    return "仅允许 10/8、172.16/12、192.168/16 私网地址。"
  const port = num(d.lan_port)
  if (!Number.isInteger(port) || port < 1024 || port > 65535 || port === num(d.mixed_port))
    return "请输入 1024–65535 且不同于本地混合代理的端口。"
  if (!/^[A-Za-z0-9_-]{1,48}$/.test(str(d.lan_username)))
    return "用户名需为 1–48 位字母、数字、下划线或连字符。"
  if (!/^[A-Za-z0-9]{20,64}$/.test(str(d.lan_password)))
    return "密码需为 20–64 位字母或数字，可点击生成随机密码。"
  return ""
}

function randomLANPassword() {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
  let chars = ""
  while (chars.length < 32) {
    const bArr = crypto.getRandomValues(new Uint8Array(48))
    for (const b of bArr) {
      if (b < 248 && chars.length < 32) chars += alphabet[b % 62]
    }
  }
  return chars
}



type LocalOptions = { interfaces: string[]; suggested_port: number }

function WindowsNetwork({ draft, change, locked, access }: {
  draft: JSONRecord
  change: (r: JSONRecord) => void
  locked: boolean
  access: "admin" | "standard"
}) {
  const [options, setOptions] = useState<LocalOptions | null>(null)
  const [retry, setRetry] = useState(0)
  const [error, setError] = useState("")
  const name = str(draft.xray_interface)
  const host = str(draft.mixed_listen_addr)
  const port = num(draft.mixed_port)
  const lan = num(draft.lan_port)
  useEffect(() => {
    let active = true
    setOptions(null)
    setError("")
    if (locked) return
    const timer = window.setTimeout(() => {
      void invoke<LocalOptions>("LocalNetworkOptions", host, port, lan)
        .then((result) => { if (active) setOptions(result) })
        .catch((e) => { if (active) setError(errorText(e)) })
    }, 250)
    return () => { active = false; window.clearTimeout(timer) }
  }, [locked, host, port, lan, retry])
  const available = options?.interfaces ?? []
  return (
    <div className="md:col-span-2 grid gap-2.5 rounded-lg border p-3 text-xs">
      {!locked && options && options.suggested_port !== port && (
        <div role="status" className="flex items-center gap-3 flex-wrap">
          <strong className="text-destructive">端口 {port} 暂不可用</strong>
          {options.suggested_port ? (
            <Button type="button" size="sm" variant="outline"
              onClick={() => change({ ...draft, mixed_port: options.suggested_port })}>
              使用空闲端口 {options.suggested_port}
            </Button>
          ) : <span>请手动输入其他端口。</span>}
        </div>
      )}
      <div className="flex flex-wrap gap-2 items-center">
        <label htmlFor="node-egress" className="font-medium">节点出口网卡</label>
        <select id="node-egress" className="h-8 flex-1 min-w-32 rounded-md border bg-background px-2 text-sm"
          disabled={locked} value={name} onChange={(e) => change({ ...draft, xray_interface: e.target.value })}>
          <option value="">跟随系统</option>
          {name && !available.includes(name) && <option value={name} disabled>{name}{options && !locked ? "（不可用）" : ""}</option>}
          {available.map((nic) => <option key={nic} value={nic}>{nic}</option>)}
        </select>
        <Button type="button" size="sm" variant="outline" disabled={locked} onClick={() => setRetry((n) => n + 1)}>
          <RefreshCw />重新检测
        </Button>
      </div>
      {error && <div role="alert" className="text-destructive">{error}</div>}
      <p className="leading-relaxed text-muted-foreground">
        {locked && "断开连接后可修改。"}其他 VPN 开启时，如果节点验证失败，可选择正在上网的以太网或 Wi-Fi。
        选择后，VLESS XHTTP 和 TCP REALITY 节点的连接和 URL 测速使用 Xray，可能绕过其他 VPN。其他节点仍跟随系统。
      </p>
      <p className="leading-relaxed border-t pt-2">
        <strong>Windows TUN · {access === "admin" ? "已有管理员权限" : "需要管理员权限"}</strong>
        {" "}已内置 Wintun，无需另装服务。请先关闭其他软件的 TUN。
        {access === "standard" && "从托盘退出 Velora，再右键以管理员身份运行。"}
        使用 Xray 的节点需指定出口网卡，服务器地址需为固定 IP。
      </p>
    </div>
  )
}

function Settings({ snapshot, refresh, networkShortcut }: Props) {
  const s = rec(snapshot)
  const status = rec(s.status)
  const current = rec(s.settings)
  const a = useAction(refresh)
  const [draft, setDraft] = useState<JSONRecord | null>(null)
  const d = draft || current
  const confirmAction = useConfirm()
  const base = useRef<JSONRecord | null>(null)
  const [showLANPassword, setShowLANPassword] = useState(false)

  // Live-preview appearance edits directly on documentElement so theme/style/scale
  // changes give instant visual feedback, and restore committed settings on cancel/unmount.
  useEffect(() => {
    if (!draft) return
    const sysDark = window.matchMedia("(prefers-color-scheme: dark)").matches
    const dark = d.theme_mode === "dark" || (d.theme_mode === "system" && sysDark)
    const el = document.documentElement
    el.classList.toggle("dark", dark)
    const vs = str(d.visual_style)
    el.dataset.style = ["classic", "glass", "modern", "aurora"].includes(vs) ? vs : "modern"
    el.dataset.motion = d.reduce_motion === true ? "reduced" : "normal"
    el.style.fontSize = `${14 * Math.max(1, Math.min(1.5, (num(d.text_scale_percent) || 100) / 100))}px`
    applyAccent(el, str(d.accent_color), dark)
  }, [draft, d])

  useEffect(() => {
    return () => {
      // Restore persisted appearance if user leaves page without saving draft
      const sysDark = window.matchMedia("(prefers-color-scheme: dark)").matches
      const dark = current.theme_mode === "dark" || (current.theme_mode === "system" && sysDark)
      const el = document.documentElement
      el.classList.toggle("dark", dark)
      const vs = str(current.visual_style)
      el.dataset.style = ["classic", "glass", "modern", "aurora"].includes(vs) ? vs : "modern"
      el.dataset.motion = current.reduce_motion === true ? "reduced" : "normal"
      el.style.fontSize = `${14 * Math.max(1, Math.min(1.5, (num(current.text_scale_percent) || 100) / 100))}px`
      applyAccent(el, str(current.accent_color), dark)
    }
  }, [current])

  const set = (r: JSONRecord) => {
    if (!base.current) base.current = clone(current)
    setDraft(r)
  }
  const text = (k: string, label: string, type?: string) => (
    <TextField key={k} r={d} onChange={set} k={k} label={label} type={type} />
  )
  const bool = (k: string, label: string, hint?: string) => (
    <BoolField key={k} r={d} onChange={set} k={k} label={label} hint={hint} />
  )
  const pick = (k: string, label: string, values: string[]) => (
    <PickField r={d} onChange={set} k={k} label={label} options={opts(values)} />
  )

  const lanLocked =
    s.status_verified !== true ||
    !!status.running ||
    !!status.tun_enabled ||
    !!status.system_proxy ||
    (!!status.tun_state && status.tun_state !== "off")
  const lanError = lanValidation(d)
  const defaultTUNName = str(rec(s.capabilities).default_tun_name)
  const tunName = str(d.tun_interface_name)
  const invalidTUNName = !!defaultTUNName && !/^[A-Za-z][A-Za-z0-9_-]{0,14}$/.test(tunName)
  const tray = rec(s.capabilities).tray === true
  const networkKeys = [
    "mixed_listen_addr",
    "mixed_port",
    "xray_interface",
    "allow_lan",
    "lan_listen_addr",
    "lan_port",
    "lan_username",
    "lan_password",
    "tun_stack",
    "tun_interface_name",
    "ad_block_enabled",
    "ad_block_domains",
  ]

  async function save() {
    await a.run(async () => {
      const next = clone(current)
      for (const k of Object.keys(d))
        if (JSON.stringify(d[k]) !== JSON.stringify(base.current?.[k])) {
          if (JSON.stringify(current[k]) !== JSON.stringify(base.current?.[k]))
            throw Error("设置已在其他页面修改，请取消草稿后重新编辑：" + k)
          if (lanLocked && networkKeys.includes(k)) throw Error("请先停止核心并恢复系统路由")
          next[k] = d[k]
        }
      if (next.allow_lan === true) {
        const e = lanValidation(next)
        if (e) throw Error(e)
      }
      await invoke("UpdateSettings", next)
      setDraft(null)
      base.current = null
    }, "系统设置已保存")
  }

  const currentScale = num(d.text_scale_percent) || 100

  return (
    <>
      <Header
        title="常规与外观"
        subtitle="自定义主题材质、字体排版、本地监听端口与测速行为（外观调整支持实时预览）"
        extra={
          <>
            {draft && <Badge variant="secondary">有未保存的更改</Badge>}
            <Button
              variant="outline"
              disabled={!draft || a.busy}
              onClick={() => {
                setDraft(null)
                base.current = null
              }}
            >
              取消草稿
            </Button>
            <Button disabled={!draft || a.busy || invalidTUNName || (d.allow_lan === true && !!lanError)} onClick={() => void save()}>
              保存设置
            </Button>
          </>
        }
      />
      <Notice a={a} />
      <Tabs defaultValue={networkShortcut ? "network" : "appearance"}>
        <TabsList className="w-fit">
          <TabsTrigger value="appearance">界面外观</TabsTrigger>
          <TabsTrigger value="network">网络与代理</TabsTrigger>
          <TabsTrigger value="general">窗口与托盘</TabsTrigger>
          <TabsTrigger value="test">订阅与测速</TabsTrigger>
        </TabsList>

        <TabsContent value="appearance">
          <Box title="视觉与排版" description="选择适合桌面环境的深浅主题、窗口材质、强调色与全局缩放比例">
            <div className="grid gap-4 md:grid-cols-2">
              <PickField
                r={d}
                onChange={set}
                k="theme_mode"
                label="深浅模式"
                options={[
                  { value: "system", label: "跟随系统" },
                  { value: "light", label: "浅色模式" },
                  { value: "dark", label: "深色模式" },
                ]}
              />
              <Field name="全局字号比例">
                <div className="flex items-center gap-2.5 h-9">
                  <input
                    aria-label="全局字号比例"
                    className="min-w-24 flex-1 accent-primary"
                    type="range"
                    min={100}
                    max={150}
                    step={5}
                    value={currentScale}
                    onChange={(e) => set({ ...d, text_scale_percent: Number(e.target.value) })}
                  />
                  <span className="w-12 text-sm font-medium tabular-nums text-right">{currentScale}%</span>
                  <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    disabled={currentScale === 100}
                    onClick={() => set({ ...d, text_scale_percent: 100 })}
                    title="恢复 100% 标准比例"
                  >
                    <RotateCcw className="size-3" />
                    100%
                  </Button>
                </div>
              </Field>

              <div className="md:col-span-2">
                <Field name="界面材质风格">
                  <div className="material-picker">
                    {[
                      { value: "modern", label: "现代" },
                      { value: "classic", label: "经典" },
                      { value: "glass", label: "磨砂玻璃" },
                      { value: "aurora", label: "极光玻璃" },
                    ].map((p) => (
                      <button
                        key={p.value}
                        type="button"
                        className="material-option"
                        aria-pressed={d.visual_style === p.value}
                        aria-label={p.label}
                        onClick={() => set({ ...d, visual_style: p.value })}
                      >
                        <span
                          className="material-sample"
                          data-look={p.value}
                          data-mode={
                            d.theme_mode === "dark" ||
                            (d.theme_mode === "system" && window.matchMedia("(prefers-color-scheme: dark)").matches)
                              ? "dark"
                              : "light"
                          }
                          aria-hidden="true"
                        >
                          <i />
                          <i />
                        </span>
                        <span>
                          {p.label}
                          {d.visual_style === p.value && <span aria-hidden="true" className="text-primary font-bold">✓</span>}
                        </span>
                      </button>
                    ))}
                  </div>
                </Field>
              </div>

              <div className="md:col-span-2">
                <Field name="主题强调色">
                  <div className="flex flex-wrap gap-2">
                    {accentChoices.map((c) => (
                      <Button
                        key={c.id}
                        aria-pressed={d.accent_color === c.id}
                        variant={d.accent_color === c.id ? "secondary" : "outline"}
                        size="sm"
                        onClick={() => set({ ...d, accent_color: c.id })}
                      >
                        <span
                          className="size-3 rounded-full border border-black/15"
                          style={{ backgroundColor: c.color }}
                        />
                        {c.label}
                        {d.accent_color === c.id ? " ✓" : ""}
                      </Button>
                    ))}
                  </div>
                </Field>
              </div>

              <FontPicker settings={d} onChange={set} />
              {bool("reduce_motion", "减少界面动画", "关闭过渡动画以获得更快响应")}
              {bool("colorful_logo", "托盘连接提示", "连接时反转托盘图标的黑白配色")}
            </div>
          </Box>
        </TabsContent>

        <TabsContent value="network" className="space-y-3.5">
          <Box title="本地代理与 TUN">
            <fieldset disabled={lanLocked || a.busy} className="grid items-start gap-3.5 md:grid-cols-2">
              {text("mixed_listen_addr", "本地监听地址")}
              {text("mixed_port", "本地混合端口 (HTTP/SOCKS5)", "number")}
              {snapshot.status.windows_tun_access && (
                <WindowsNetwork draft={d} change={set} locked={lanLocked || a.busy} access={snapshot.status.windows_tun_access} />
              )}
              {pick("tun_stack", "TUN 网络栈", ["mixed", "gvisor", "system"])}
              <Field name="TUN 网卡名称">
                {defaultTUNName ? (
                  <>
                    <div className="flex items-center gap-2">
                      <Input
                        aria-label="TUN 网卡名称"
                        aria-describedby="tun-name-hint"
                        aria-invalid={invalidTUNName}
                        spellCheck={false}
                        value={tunName}
                        placeholder={defaultTUNName}
                        onChange={(e) => set({ ...d, tun_interface_name: e.target.value })}
                      />
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={tunName === defaultTUNName}
                        onClick={() => set({ ...d, tun_interface_name: defaultTUNName })}
                      >
                        恢复默认
                      </Button>
                    </div>
                    <p id="tun-name-hint" className={cn("text-xs", invalidTUNName ? "text-destructive" : "text-muted-foreground")}>
                      {invalidTUNName
                        ? "以英文字母开头，仅限英文字母、数字、下划线和短横线，最多 15 个字符。"
                        : "保存后，下次启用 TUN 时使用此名称。"}
                    </p>
                  </>
                ) : (
                  <Input aria-label="TUN 网卡名称" disabled value="由操作系统分配" />
                )}
              </Field>
            </fieldset>
            {lanLocked && (
              <p className="text-xs text-muted-foreground">
                请先停止内核并确认系统路由已恢复，再修改监听地址、端口或 TUN 设置。
              </p>
            )}
            {bool("auto_set_system_proxy", "连接节点时自动开启系统代理", "开启后点击连接即可自动接管浏览器与系统网络流量")}
            <Field name="系统代理绕过地址（每行一项）">
              <Textarea
                className="font-mono text-xs"
                rows={4}
                value={asList(d.system_proxy_bypass).join("\n")}
                onChange={(e) => set({ ...d, system_proxy_bypass: e.target.value.split("\n") })}
              />
            </Field>
          </Box>

          <Box
            title="局域网认证共享"
            extra={
              <Badge variant={status.allow_lan === true ? "default" : "outline"}>
                {status.allow_lan === true ? "正在共享" : current.allow_lan === true ? "已配置 · 核心停止" : "未开启"}
              </Badge>
            }
          >
            <div className="flex justify-between items-center gap-3">
              <div>
                <div className="text-sm font-medium">允许局域网内其他设备接入代理</div>
                <div className="text-xs text-muted-foreground">
                  绑定明确的私网网卡地址并强制开启账号密码认证（仅限可信局域网）。
                </div>
              </div>
              <Toggle
                value={d.allow_lan === true}
                disabled={lanLocked || a.busy || (!d.allow_lan && !!lanError)}
                onChange={async (v) => {
                  if (v) {
                    const err = lanValidation(d)
                    if (err) {
                      a.setError(err)
                      return
                    }
                    if (
                      !(await confirmAction(
                        "开启后，可信局域网内其他设备可通过账号密码使用此代理。HTTP Basic/SOCKS5 凭据本身不含传输层加密，确认启用并在保存后生效？"
                      ))
                    )
                      return
                  }
                  set({ ...d, allow_lan: v })
                }}
              />
            </div>
            <fieldset disabled={lanLocked || a.busy} className="grid items-start gap-3.5 md:grid-cols-2">
              {text("lan_listen_addr", "本机 IPv4 私网地址（如 192.168.1.10）")}
              {text("lan_port", "局域网共享端口", "number")}
              {text("lan_username", "认证用户名")}
              <Field name="认证密码">
                <div className="flex gap-2">
                  <Input
                    type={showLANPassword ? "text" : "password"}
                    autoComplete="new-password"
                    value={str(d.lan_password)}
                    onChange={(e) => set({ ...d, lan_password: e.target.value })}
                  />
                  <Button
                    variant="outline"
                    type="button"
                    size="sm"
                    disabled={lanLocked || a.busy}
                    onClick={() => set({ ...d, lan_password: randomLANPassword() })}
                  >
                    生成随机密码
                  </Button>
                  <Button
                    variant="ghost"
                    type="button"
                    size="sm"
                    onClick={() => setShowLANPassword(!showLANPassword)}
                  >
                    {showLANPassword ? "隐藏" : "显示"}
                  </Button>
                </div>
              </Field>
            </fieldset>
            <div className="flex items-center gap-3 flex-wrap">
              <Button
                size="sm"
                variant="outline"
                disabled={!d.lan_password || a.busy}
                onClick={() =>
                  void a.run(() => invoke("CopyText", str(d.lan_password)), "密码已复制到系统剪贴板", false)
                }
              >
                复制认证密码
              </Button>
              {lanLocked ? (
                <p className="text-xs text-muted-foreground">停止核心并恢复系统路由后可修改局域网共享配置。</p>
              ) : (
                lanError && (
                  <p
                    role={d.allow_lan ? "alert" : undefined}
                    className={d.allow_lan ? "text-xs text-destructive" : "text-xs text-muted-foreground"}
                  >
                    {lanError}
                  </p>
                )
              )}
            </div>
          </Box>

          <Box title="自定义域名拦截">
            <fieldset disabled={lanLocked} className="space-y-3">
              <BoolField r={d} onChange={set} k="ad_block_enabled" label="启用自定义域名拦截" />
              <Field name="拦截域名列表（每行一项）">
                <Textarea
                  disabled={lanLocked}
                  className="font-mono text-xs"
                  rows={4}
                  placeholder="ads.example.com"
                  value={asList(d.ad_block_domains).join("\n")}
                  onChange={(e) => set({ ...d, ad_block_domains: e.target.value.split("\n") })}
                />
              </Field>
            </fieldset>
          </Box>
        </TabsContent>

        <TabsContent value="general">
          <Box title="系统托盘与日志级别">
            <div className="grid gap-3.5 md:grid-cols-2">
              {pick("log_level", "守护进程日志级别", ["debug", "info", "warn", "error"])}
            </div>
            <div className="grid gap-3 md:grid-cols-2 pt-1">
              {[
                { key: "start_hidden", label: "启动后自动隐藏到系统托盘" },
                { key: "minimize_to_tray_on_close", label: "点击关闭按钮时最小化到托盘" },
                { key: "disable_tray", label: "禁用系统托盘常驻图标" },
              ].map((x) => (
                <div
                  className="flex justify-between items-center gap-2 rounded-md border bg-muted/20 px-3 py-2.5 text-sm"
                  key={x.key}
                >
                  <span>{x.label}</span>
                  <Toggle
                    disabled={!tray}
                    value={tray && d[x.key] === true}
                    onChange={(v) => set({ ...d, [x.key]: v })}
                  />
                </div>
              ))}
            </div>
            {!tray && <p className="text-xs text-muted-foreground">当前运行环境未检测到系统托盘支持。</p>}
          </Box>
        </TabsContent>

        <TabsContent value="test">
          <Box title="订阅拉取与节点测速策略">
            <div className="grid gap-3.5 md:grid-cols-2">
              {text("subscription_user_agent", "订阅请求 User-Agent")}
              {text("subscription_timeout_sec", "订阅拉取超时（秒）", "number")}
              <PickField
                r={d}
                onChange={set}
                k="test_mode"
                label="默认节点测速方式"
                options={[
                  { value: "url", label: "HTTP 204 真连接延迟测试（推荐）" },
                  { value: "tcp", label: "TCP 端口握手延迟测试" },
                ]}
              />
              {text("test_url", "真连接测速目标地址 (HTTPS)")}
              {text("test_concurrency", "最大并发测速数 (1–16)", "number")}
              {text("test_timeout_sec", "单节点测速超时（秒）", "number")}
            </div>
          </Box>
        </TabsContent>
      </Tabs>
    </>
  )
}

function Backups({ snapshot, refresh }: Props) {
  const s = rec(snapshot)
  const a = useAction(refresh)
  const [data, setData] = useState<JSONRecord>({})
  const [pass, setPass] = useState("")
  const [confirm, setConfirm] = useState("")
  const [selected, setSelected] = useState("")
  const [preview, setPreview] = useState<JSONRecord | null>(null)
  const [ack, setAck] = useState(false)
  const load = () => void a.run(async () => setData(rec(await invoke("ListBackups"))), "", false)
  useEffect(() => {
    load()
  }, [])
  return (
    <>
      <Header
        title="本地备份"
        subtitle="采用独立口令加密备份全部节点凭据、订阅与路由策略"
        extra={
          <Button variant="outline" size="sm" onClick={load}>
            <RefreshCw />
            刷新列表
          </Button>
        }
      />
      <Notice a={a} />
      <Box title="创建加密备份" description="请设置至少 12 个字符的独立加密口令并妥善保管">
        <div className="grid gap-3 md:grid-cols-2">
          <Input
            type="password"
            autoComplete="new-password"
            value={pass}
            onChange={(e) => {
              setPass(e.target.value)
              setPreview(null)
            }}
            placeholder="输入备份加密密码（至少 12 位）"
          />
          <Input
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            placeholder="再次确认备份密码"
          />
        </div>
        <div>
          <Button
            disabled={a.busy || pass.length < 12 || pass !== confirm}
            onClick={() =>
              void a.run(
                async () => {
                  await invoke("CreateBackup", pass)
                  setPass("")
                  setConfirm("")
                  setData(rec(await invoke("ListBackups")))
                },
                "本地加密备份已创建",
                false
              )
            }
          >
            <ShieldCheck />
            创建加密备份
          </Button>
        </div>
      </Box>

      <Box title="历史备份归档" description={str(data.directory) || "本地备份目录"}>
        {list(data.items).length > 0 ? (
          <div className="divide-y">
            {list(data.items).map((b) => (
              <div key={str(b.name)} className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0">
                <div className="flex-1 min-w-0 break-all text-sm font-medium">
                  {str(b.name)}
                  <div className="text-xs font-normal text-muted-foreground mt-0.5">
                    {time(b.modified)} · {bytes(num(b.size))}
                  </div>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setSelected(str(b.name))
                    setPreview(null)
                    setPass("")
                    setAck(false)
                  }}
                >
                  预览与恢复
                </Button>
              </div>
            ))}
          </div>
        ) : (
          <p className="text-sm text-muted-foreground py-4">暂无本地备份记录。</p>
        )}
      </Box>

      {selected && (
        <Box
          title={`恢复备份 · ${selected}`}
          extra={
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                setSelected("")
                setPass("")
                setPreview(null)
              }}
            >
              取消
            </Button>
          }
        >
          <div className="flex gap-2 max-w-md">
            <Input
              type="password"
              value={pass}
              autoComplete="off"
              placeholder="输入该备份的解密密码"
              onChange={(e) => {
                setPass(e.target.value)
                setPreview(null)
                setAck(false)
              }}
            />
            <Button
              disabled={a.busy || !pass}
              onClick={() =>
                void a.run(
                  async () => {
                    setPreview(rec(await invoke("PreviewBackup", { name: selected, passphrase: pass })))
                    setAck(false)
                  },
                  "",
                  false
                )
              }
            >
              解密预览
            </Button>
          </div>
          {preview && (
            <div className="space-y-3">
              <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                {["current", "backup"].map((k) => (
                  <Box key={k} title={k === "current" ? "当前本地状态" : "备份文件内容"}>
                    <JsonForm readonly value={rec(preview[k])} onChange={() => {}} />
                  </Box>
                ))}
              </div>
              {!preview.stopped ? (
                <Button
                  variant="outline"
                  disabled={a.busy}
                  onClick={() =>
                    void a.run(
                      async () => {
                        await invoke("StopCore")
                        setPreview(null)
                      },
                      "已停止核心，请重新点击解密预览后执行恢复"
                    )
                  }
                >
                  先停止代理核心
                </Button>
              ) : (
                <div className="flex gap-2.5 items-center text-sm">
                  <Toggle value={ack} onChange={setAck} />
                  <span>确认替换当前本地数据（系统将自动创建一份加密回滚备份）</span>
                </div>
              )}
              <Button
                disabled={a.busy || !ack || !preview.stopped || !!rec(s.status).running}
                onClick={() =>
                  void a.run(async () => {
                    const r = rec(
                      await invoke("RestoreBackup", {
                        name: selected,
                        passphrase: pass,
                        backup_digest: preview.backup_digest,
                        state_digest: preview.state_digest,
                      })
                    )
                    setSelected("")
                    setPreview(null)
                    setPass("")
                    a.setMessage("备份已恢复，自动回滚归档：" + str(r.rollback_name))
                  })
                }
              >
                执行恢复
              </Button>
            </div>
          )}
        </Box>
      )}
    </>
  )
}

function Cores({ snapshot, refresh }: Props) {
  const confirmAction = useConfirm()
  const a = useAction(refresh)
  const status = rec(rec(snapshot).status)
  const [kind, setKind] = useState(status.core_external ? str(status.core_type) || "mihomo" : "mihomo")
  const [catalog, setCatalog] = useState<JSONRecord>({})
  const [release, setRelease] = useState<JSONRecord>({})
  const [config, setConfig] = useState("")
  const [saved, setSaved] = useState("")
  const [revision, setRevision] = useState("")
  const [version, setVersion] = useState("")
  const [visual, setVisual] = useState<JSONValue>()
  const [script, setScript] = useState("function main(config) { return config; }")
  const [trusted, setTrusted] = useState(false)
  const [output, setOutput] = useState("")
  const [showJS, setShowJS] = useState(false)
  const [showGroups, setShowGroups] = useState(false)

  const load = (k: string) =>
    void a.run(
      async () => {
        const c = rec(await invoke("ManagedCoreCatalog"))
        const cfg = rec(await invoke("NativeCoreConfig", k))
        setCatalog(c)
        setConfig(str(cfg.config))
        setSaved(str(cfg.config))
        setRevision(str(cfg.revision))
        setVersion(str(list(c.versions).find((v) => v.kind === k)?.version))
        setScript("function main(config) { return config; }")
        setTrusted(false)
        setShowJS(false)
        setShowGroups(false)
        setVisual(undefined)
        setOutput("")
        setRelease({})
      },
      "",
      false
    )
  useEffect(() => {
    load(kind)
  }, [])
  const req = () => ({ kind, version, config, expected_revision: revision })
  const versions = list(catalog.versions).filter(v => v.kind === kind)
  const embedded = str(catalog.embedded_version) || (!status.core_external && str(status.core_version)) || "读取中…"
  const nodeRunning = !!status.running && !status.core_external
  const activeNative = !!status.running && !!status.core_external
  const label = (k: string) => k === "xray" ? "Xray" : k === "mihomo" ? "Mihomo" : "sing-box"

  return (
    <>
      <Header
        title="内核管理"
        subtitle="连接工作台会自动选择内核。需要使用自己的配置文件时，再启动独立内核。"
        extra={
          <Button
            variant="outline"
            size="sm"
            disabled={a.busy}
            onClick={async () => {
              if (config === saved || (await confirmAction("丢弃未保存的配置草稿？"))) load(kind)
            }}
          >
            <RefreshCw />
            重新读取
          </Button>
        }
      />
      <Notice a={a} />
      <Box title="节点模式" extra={<Badge variant={nodeRunning ? "default" : "secondary"}>
        {!snapshot.status_verified ? "状态待核实" : nodeRunning ? "运行中" : "未运行"}
      </Badge>}>
        <div className="flex flex-wrap items-center gap-2">
          <strong className="text-base">内置 sing-box</strong>
          <span className="font-mono text-sm">{embedded}</span>
          <span className="text-xs text-muted-foreground">随 Velora 更新</span>
        </div>
        <p className="text-sm text-muted-foreground">
          负责节点连接、分流和 TUN。{nodeRunning && status.transport_core === "xray"
            ? "当前还在使用 Xray 传输节点流量。"
            : "使用 XHTTP 时会调用已安装的 Xray。"}
        </p>
      </Box>
      <Box title="独立内核" extra={activeNative ?
        <Badge>{label(str(status.core_type))} {str(status.core_version)} · 运行中</Badge> : undefined}>
        <p className="text-sm text-muted-foreground">
          {kind === "mihomo" ? "适用于 Clash 配置和完整的内置覆写脚本。"
            : kind === "xray" ? "普通 XHTTP 节点只需安装 Xray，再回到连接工作台点击连接。"
            : "使用 sing-box 原生 JSON 配置。独立版本与内置版本分别管理。"}
          安装后不会自动切换正在使用的内核。
        </p>
        <div className="grid gap-3 md:grid-cols-2">
          <Field name="内核类型">
            <Choice
              label="内核类型"
              value={kind}
              options={[
                { value: "mihomo", label: "Mihomo (Clash Meta)" },
                { value: "xray", label: "Xray-core (支持 XHTTP)" },
                { value: "sing-box", label: "sing-box（独立版）" },
              ]}
              onChange={async (v) => {
                if (config === saved || (await confirmAction("丢弃未保存的配置草稿？"))) {
                  setKind(v)
                  load(v)
                }
              }}
              disabled={a.busy}
            />
          </Field>
          <Field name="已安装版本">
            <div className="flex gap-2">
              <div className="flex-1 min-w-0">
                <Choice
                  label="已安装版本"
                  value={version}
                  options={versions.length ? versions.map(v => ({ value: str(v.version), label: str(v.version) })) : [{ value: "", label: a.busy ? "读取中…" : "尚未安装" }]}
                  disabled={a.busy || !versions.length}
                  onChange={setVersion}
                />
              </div>
              <Button
                variant="outline"
                disabled={a.busy}
                onClick={() => void a.run(async () => setRelease(rec(await invoke("CheckCoreRelease", kind))), "", false)}
              >
                检查官方版本
              </Button>
            </div>
          </Field>
        </div>
        {!!release.version && (
          <div className="flex flex-wrap gap-3 items-center justify-between rounded-lg border bg-muted/30 px-3.5 py-2.5">
            <span className="text-sm font-medium">
              最新稳定版：{str(release.version)} · <span className="font-mono text-xs text-muted-foreground">{str(release.asset_name)}</span>
            </span>
            <Button
              size="sm"
              disabled={a.busy}
              onClick={() =>
                void a.run(
                  async () => {
                    const v = rec(await invoke("InstallCore", { kind, version: release.version }))
                    setVersion(str(v.version))
                    setCatalog(rec(await invoke("ManagedCoreCatalog")))
                  },
                  "官方内核已通过哈希校验并安装",
                  false
                )
              }
            >
              下载并安装
            </Button>
          </div>
        )}
      </Box>

      <Box
        title="独立内核原生配置"
        extra={
          <div className="flex gap-2">
            <Button
              size="xs"
              variant="outline"
              disabled={a.busy || !config.trim()}
              onClick={() =>
                void a.run(
                  async () => {
                    const raw = await invoke<string>("NativeJSON", kind, config)
                    setVisual(parseEditorJSON(raw))
                  },
                  "",
                  false
                )
              }
            >
              参数表单
            </Button>
            {kind === "mihomo" && (
              <Button size="xs" variant="outline" disabled={a.busy || visual !== undefined}
                onClick={() => void a.run(async () => {
                  const builtin = await invoke<string>("BuiltinMihomoScript")
                  if (script !== builtin && script !== "function main(config) { return config; }" &&
                      !(await confirmAction("替换当前编辑中的脚本？原生配置保持不变。"))) return
                  setScript(builtin)
                  setOutput("")
                  setTrusted(false)
                  setShowJS(true)
                  setShowGroups(false)
                }, "", false)}>
                内置覆写
              </Button>
            )}
            <Button size="xs" variant="outline" onClick={() => setShowJS(!showJS)}>
              JS 覆写脚本
            </Button>
          </div>
        }
      >
        {visual === undefined ? (
          <Textarea
            rows={12}
            className="font-mono text-xs"
            value={config}
            spellCheck={false}
            onChange={(e) => {
              setConfig(e.target.value)
              setOutput("")
              setTrusted(false)
            }}
          />
        ) : (
          <>
            <JsonForm value={visual} onChange={setVisual} />
            <div className="flex gap-2">
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  setConfig(JSON.stringify(visual, null, 2))
                  setOutput("")
                  setVisual(undefined)
                }}
              >
                写回草稿
              </Button>
              <Button size="sm" variant="ghost" onClick={() => setVisual(undefined)}>
                取消表单
              </Button>
            </div>
          </>
        )}
        {kind === "mihomo" && (
          <div>
            <Button
              size="sm"
              variant="outline"
              disabled={a.busy || visual !== undefined}
              onClick={() => setShowGroups(!showGroups)}
            >
              代理组可视化编辑
            </Button>
            {showGroups && (
              <div className="mt-3">
                <MihomoGroups
                  raw={config}
                  onClose={() => setShowGroups(false)}
                  onApply={(v) => {
                    setConfig(v)
                    setShowGroups(false)
                    setOutput("")
                  }}
                />
              </div>
            )}
          </div>
        )}
        {showJS && (
          <div className="space-y-2.5 border bg-muted/20 p-3 rounded-lg">
            {kind === "mihomo" && (
              <>
                <p className="text-xs text-muted-foreground leading-relaxed">
                  内置 Loyalsoldier 脚本会替换 DNS、14 个代理组和 21 条规则，切换为规则模式。
                  校验和启动会联网获取地理数据。13 个规则集使用系统网络从 jsDelivr 直连下载。预览包含节点凭据，请勿分享。
                  预览后写回草稿，校验并保存后使用。订阅变化后可手动重新套用。
                </p>
                {!config.trim() && (
                  <div className="flex flex-wrap items-center gap-2">
                    <Button size="sm" variant="outline" disabled={a.busy || visual !== undefined}
                      onClick={async () => {
                        if (!(await confirmAction("只读取本机兼容的 VLESS TCP REALITY 节点，不含 XHTTP。草稿会显示节点凭据，请勿分享。继续生成？"))) return
                        void a.run(async () => {
                          const result = await invoke<{config: string; included: number; skipped: number}>("MihomoProfileDraft")
                          setConfig(result.config)
                          setOutput("")
                          setTrusted(false)
                          a.setMessage(`已生成 ${result.included} 个节点的本地草稿，跳过 ${result.skipped} 个不兼容节点。请继续预览覆写。`)
                        }, "", false)
                      }}>从本机节点生成草稿</Button>
                    <p className="text-xs">也可以粘贴包含 proxies 的 Mihomo YAML 或 JSON 配置。</p>
                  </div>
                )}
              </>
            )}
            <Textarea
              aria-label="覆写脚本内容"
              rows={7}
              className="font-mono text-xs"
              value={script}
              onChange={(e) => {
                setScript(e.target.value)
                setTrusted(false)
                setOutput("")
              }}
            />
            <div className="flex items-center gap-2 text-sm">
              <Toggle value={trusted} onChange={setTrusted} />
              <span>确认仅执行自己编写或审计过的可信覆写脚本</span>
            </div>
            <Button
              size="sm"
              variant="outline"
              disabled={!trusted || !script.trim() || !config.trim() || a.busy || visual !== undefined}
              onClick={() =>
                void a.run(async () => setOutput(await invoke<string>("PreviewJS", kind, config, script, trusted)), "", false)
              }
            >
              执行预览
            </Button>
            {output && (
              <>
                <Textarea readOnly className="font-mono text-xs" value={output} rows={6} />
                <Button
                  size="sm"
                  onClick={() => {
                    setConfig(output)
                    setOutput("")
                    setVisual(undefined)
                  }}
                >
                  写回待校验配置
                </Button>
              </>
            )}
          </div>
        )}
        {nodeRunning && <p className="text-xs text-muted-foreground">如需启动独立内核，请先在连接工作台断开当前节点。</p>}
        <div className="flex flex-wrap gap-2">
          <Button
            disabled={a.busy || !version || !config.trim() || visual !== undefined || config === saved}
            onClick={() =>
              void a.run(async () => {
                await invoke("SaveNativeCoreConfig", req())
                const c = rec(await invoke("NativeCoreConfig", kind))
                setSaved(str(c.config))
                setConfig(str(c.config))
                setRevision(str(c.revision))
              }, "原生配置已校验并保存")
            }
          >
            校验并保存
          </Button>
          <Button
            variant="outline"
            disabled={a.busy || nodeRunning || !version || !saved || config !== saved || visual !== undefined}
            onClick={() => void a.run(() => invoke("StartNativeCore", { kind, version, expected_revision: revision }), "独立内核启动成功")}
          >
            启动此独立内核
          </Button>
          <Button
            variant="outline"
            disabled={a.busy || !activeNative}
            onClick={() => void a.run(() => invoke("StopCore"), "内核已停止")}
          >
            停止内核
          </Button>
        </div>
      </Box>
    </>
  )
}

function Updates({ refresh }: Props) {
  const a = useAction(refresh)
  const [channel, setChannel] = useState("stable")
  const [status, setStatus] = useState<JSONRecord>({})
  const [download, setDownload] = useState<JSONRecord>({})
  const [progress, setProgress] = useState<JSONRecord>({})
  useEffect(() => subscribe("veyra:update-progress", (v) => setProgress(rec(v))), [])
  const latest = rec(status.latest)
  return (
    <>
      <Header title="客户端更新" subtitle="从官方 GitHub Releases 检查经过哈希校验的桌面端安装包" />
      <Notice a={a} />
      <Box title="更新通道检查">
        <div className="flex flex-wrap items-center gap-2.5 max-w-md">
          <div className="flex-1 min-w-40">
            <Choice
              value={channel}
              options={[
                { value: "stable", label: "稳定版通道 (Stable)" },
                { value: "test", label: "测试预览通道 (Pre-release)" },
              ]}
              onChange={(v) => {
                setChannel(v)
                setStatus({})
                setDownload({})
                setProgress({})
              }}
            />
          </div>
          <Button
            disabled={a.busy}
            onClick={() => void a.run(async () => setStatus(rec(await invoke("CheckAppUpdate", channel))), "", false)}
          >
            检查更新
          </Button>
        </div>
        {!!status.current_version && (
          <div className="flex flex-wrap items-center gap-2 rounded-lg border bg-muted/25 px-3.5 py-2.5 text-sm">
            <span className="text-muted-foreground">当前版本：</span>
            <Badge variant="outline">{str(status.current_version)}</Badge>
            <span>{str(status.reason)}</span>
            {!!str(latest.version) && <Badge variant="secondary">最新：{str(latest.version)}</Badge>}
          </div>
        )}
        {a.busy && !!progress.phase && (
          <div className="space-y-1 text-xs text-muted-foreground">
            <progress max={100} value={num(progress.percent)} className="w-full" />
            <div>
              {str(progress.phase)} · {str(progress.percent)}%
            </div>
          </div>
        )}
        {!!status.update_available && (
          <div>
            <Button
              disabled={a.busy}
              onClick={() =>
                void a.run(
                  async () => setDownload(rec(await invoke("DownloadAppUpdate", channel, latest.version))),
                  "安装包下载并校验完成，请手动安装替换",
                  false
                )
              }
            >
              下载更新安装包
            </Button>
          </div>
        )}
      </Box>
      {!!download.path && (
        <Box title="安装包已就绪">
          <p className="break-all font-mono text-xs bg-muted/30 p-2.5 rounded-md">{str(download.path)}</p>
          <p className="text-sm text-muted-foreground">{str(download.install_instructions)}</p>
          <Button
            variant="outline"
            size="sm"
            disabled={a.busy}
            onClick={() =>
              void a.run(
                async () => {
                  const d = rec(await invoke("ResolveAppUpdate", rec(download.release).version))
                  a.setMessage(str(d.path))
                },
                "",
                false
              )
            }
          >
            核实安装包路径
          </Button>
        </Box>
      )}
    </>
  )
}

function Tools({ snapshot, refresh }: Props) {
  const s = rec(snapshot)
  const a = useAction(refresh)
  return (
    <>
      <Header title="诊断工具" subtitle="通过当前生效的代理链路测试主流国际服务可达性与 Cloudflare WARP 端点延迟" />
      <Notice a={a} />
      <Box
        title="常用服务连通性探测"
        description="检验当前节点访问海外开发、AI 及流媒体服务的实际响应状态"
        extra={
          <Button size="sm" disabled={a.busy} onClick={() => void a.run(() => invoke("CheckServices"), "服务可达性检测完成")}>
            开始检测
          </Button>
        }
      >
        {list(s.service_results).length > 0 ? (
          <div className="divide-y">
            {list(s.service_results).map((r) => (
              <div className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0" key={str(r.name)}>
                <div className="flex-1 min-w-0">
                  <div className="text-sm font-medium">{str(r.name)}</div>
                  <div className="text-xs text-muted-foreground break-all">{str(r.detail)}</div>
                </div>
                <Badge
                  variant={
                    r.status === "ok" ? "secondary" : r.status === "blocked" ? "destructive" : "outline"
                  }
                >
                  {r.status === "ok" ? "正常可达" : r.status === "blocked" ? "受限 / 拦截" : str(r.status)}
                </Badge>
                <span className="text-xs font-medium tabular-nums w-16 text-right">
                  {num(r.latency_ms) > 0 ? str(r.latency_ms) + " ms" : "—"}
                </span>
              </div>
            ))}
          </div>
        ) : (
          <p className="text-sm text-muted-foreground py-4">点击右上角「开始检测」探测当前链路可达性。</p>
        )}
      </Box>

      <Box
        title="Cloudflare WARP 优选端点扫描"
        description="测试本机直连各 WARP Anycast 端点的 UDP 握手延迟"
        extra={
          <Button size="sm" variant="outline" disabled={a.busy} onClick={() => void a.run(() => invoke("ScanWARP"), "端点扫描完成")}>
            开始扫描
          </Button>
        }
      >
        {list(s.warp_results).length > 0 ? (
          <div className="divide-y">
            {list(s.warp_results).map((r) => (
              <div className="flex gap-3 items-center py-2.5 first:pt-0 last:pb-0" key={str(r.endpoint)}>
                <div className="flex-1 font-mono text-xs break-all">
                  {str(r.endpoint)}
                  {str(r.error) && <div className="font-sans text-xs text-destructive mt-0.5">{str(r.error)}</div>}
                </div>
                <Badge variant={r.reachable ? "secondary" : "outline"}>{r.reachable ? "可达" : "不可达"}</Badge>
                <span className="text-xs font-medium tabular-nums w-16 text-right">
                  {num(r.latency_ms) > 0 ? str(r.latency_ms) + " ms" : "—"}
                </span>
              </div>
            ))}
          </div>
        ) : (
          <p className="text-sm text-muted-foreground py-4">暂无扫描结果。</p>
        )}
      </Box>
    </>
  )
}

export function ManagementPage(props: ManagementPageProps) {
  const { page, ...p } = props
  let node: ReactNode
  switch (page) {
    case "subscriptions":
      node = <Subscriptions {...p} />
      break
    case "groups":
    case "overrides":
      node = <PolicyPage {...p} />
      break
    case "connections":
      node = <Connections {...p} />
      break
    case "rules":
      node = <Routing {...p} />
      break
    case "logs":
      node = <Logs {...p} />
      break
    case "settings":
      node = <Settings {...p} />
      break
    case "backups":
      node = <Backups {...p} />
      break
    case "cores":
      node = <Cores {...p} />
      break
    case "updates":
      node = <Updates {...p} />
      break
    case "tools":
      node = <Tools {...p} />
      break
    default:
      node = <Box>未识别页面：{page}</Box>
  }
  return (
    <div className="mx-auto min-w-0 max-w-[92rem] space-y-3.5" key={page}>
      <ConfirmProvider>{node}</ConfirmProvider>
    </div>
  )
}

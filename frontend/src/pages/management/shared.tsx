import { useRef, useState } from "react"
import type { ReactNode } from "react"
import { Check } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { invoke, type Snapshot } from "@/bridge"
import { bytes } from "@/lib/format"
import { cn } from "@/lib/utils"
import {
  type JSONRecord, asRecord, asString, asList, asNumber,
  Choice, Field, Toggle,
} from "../management-form"

export interface ManagementPageProps {
  page: string
  snapshot: Snapshot
  refresh: () => Promise<void>
  onOpenGroup?: (id: number) => void
  networkShortcut?: boolean
}
export type PageProps = Omit<ManagementPageProps, "page">

export const list = (v: unknown): JSONRecord[] => asList(v).map(asRecord)
export const str = asString
export const num = asNumber
export const rec = asRecord
export const clone = (r: JSONRecord): JSONRecord => JSON.parse(JSON.stringify(r))
export const opts = (arr: string[]) => arr.map((value) => ({ value, label: value }))
export const fmt = (n: unknown) =>
  new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 2 }).format(num(n))
export const time = (n: unknown) =>
  num(n) ? new Date(num(n) < 1e12 ? num(n) * 1000 : num(n)).toLocaleString("zh-CN") : "尚未更新"
export const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e))

export function safeHost(rawURL: unknown): string {
  try {
    const u = new URL(str(rawURL))
    return u.host
  } catch {
    return ""
  }
}

export function useAction(refresh: () => Promise<void>) {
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
export type Act = ReturnType<typeof useAction>

export function Notice({ a }: { a: Act }) {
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

export function Header({ title, subtitle, extra }: { title: string; subtitle?: string; extra?: ReactNode }) {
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

export function Box({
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

export function TextField({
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

export function BoolField({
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

export function PickField({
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

export function Download({ raw, name }: { raw: string; name: string }) {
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

export function FileJSON({ onChange }: { onChange: (v: string) => void }) {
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

export function targets(s: JSONRecord) {
  return [
    { value: "proxy", label: "代理" },
    { value: "direct", label: "直连" },
    { value: "block", label: "拦截" },
    ...list(rec(s.policy).groups).map((g) => ({ value: "group:" + str(g.id), label: "分组 · " + str(g.name) })),
    ...list(s.profiles).map((p) => ({ value: "profile:" + str(p.id), label: "节点 · " + str(p.name) })),
  ]
}

export function subscriptionInfo(raw: unknown) {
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

export function formatSubSyncMsg(prefix: string, r: JSONRecord): string {
  const count = str(r.imported)
  const errs = asList(r.errors).map(str).filter(Boolean)
  if (errs.length > 0) {
    return `${prefix}，共同步 ${count} 个可用节点（已自动跳过 ${errs.length} 项不兼容条目）`
  }
  return `${prefix}，共同步 ${count} 个节点`
}


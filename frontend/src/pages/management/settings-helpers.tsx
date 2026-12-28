import { useEffect, useState } from "react"
import { RefreshCw } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { invoke } from "@/bridge"
import { applyAccent } from "@/lib/accent"
import { type JSONRecord, Choice, Field } from "../management-form"
import { str, num, errorText } from "./shared"

export function FontPicker({ settings, onChange }: { settings: JSONRecord; onChange: (v: JSONRecord) => void }) {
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

export const accentChoices = [
  { id: "graphite", label: "石墨灰", color: "#303236" },
  { id: "cyan", label: "晴空蓝", color: "#0284c7" },
  { id: "emerald", label: "翡翠绿", color: "#059669" },
  { id: "blue", label: "深海蓝", color: "#2563eb" },
  { id: "amber", label: "琥珀金", color: "#d97706" },
  { id: "rose", label: "珊瑚红", color: "#e11d48" },
  { id: "violet", label: "暮光紫", color: "#6d28d9" },
]

export function lanValidation(d: JSONRecord): string {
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

export function randomLANPassword() {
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



export type LocalOptions = { interfaces: string[]; suggested_port: number }

export function WindowsNetwork({ draft, change, locked, access }: {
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


export function applyAppearanceSettings(src: JSONRecord) {
  const sysDark = window.matchMedia("(prefers-color-scheme: dark)").matches
  const dark = src.theme_mode === "dark" || ((!src.theme_mode || src.theme_mode === "system") && sysDark)
  const el = document.documentElement
  el.classList.toggle("dark", dark)
  const vs = str(src.visual_style)
  el.dataset.style = ["classic", "glass", "modern", "aurora"].includes(vs) ? vs : "modern"
  el.dataset.motion = src.reduce_motion === true ? "reduced" : "normal"
  el.style.fontSize = `${14 * Math.max(1, Math.min(1.5, (num(src.text_scale_percent) || 100) / 100))}px`
  applyAccent(el, str(src.accent_color), dark)
  const family = str(src.ui_font_family).trim()
  if (
    src.ui_font_mode === "custom" &&
    family &&
    family.length <= 160 &&
    !/[\u0000-\u001f\u007f]/.test(family)
  ) {
    const quoted = '"' + family.replaceAll("\\", "\\\\").replaceAll('"', '\\"') + '"'
    el.style.setProperty("--interface-font", quoted + ", system-ui, sans-serif")
  } else {
    el.style.removeProperty("--interface-font")
  }
}

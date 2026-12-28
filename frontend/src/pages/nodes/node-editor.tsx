import { useState } from "react"
import { ChevronDown } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { Choice } from "@/pages/management-form"
import { invoke, type Profile, type Snapshot } from "@/bridge"
import type { RunAction } from "./node-traffic"

type Field = {
  key: string
  label: string
  kind?: "secret" | "number" | "bool" | "array" | "json"
  protocols?: string[]
  placeholder?: string
}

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
  { key: "tls", label: "TLS", kind: "bool", protocols: ["vless", "vmess", "trojan", "hy2", "hysteria2", "tuic", "http", "https"] },
  { key: "sni", label: "SNI", protocols: ["vless", "vmess", "trojan", "hy2", "hysteria2", "tuic", "http", "https"] },
  { key: "alpn", label: "ALPN（逗号分隔）", kind: "array", placeholder: "h3", protocols: ["vless", "vmess", "trojan", "hy2", "hysteria2", "tuic", "http", "https"] },
  { key: "fingerprint", label: "uTLS 指纹", protocols: ["vless", "vmess", "trojan", "http", "https"] },
  { key: "tls_record_fragment", label: "TLS 记录分片", kind: "bool", protocols: ["vless", "vmess", "trojan", "http", "https"] },
  { key: "reality", label: "Reality", kind: "bool", protocols: ["vless"] },
  { key: "reality_public_key", label: "Reality 公钥", protocols: ["vless"] },
  { key: "reality_short_id", label: "Reality Short ID", protocols: ["vless"] },
  { key: "server_ports", label: "端口跳跃（逗号分隔）", kind: "array", placeholder: "20000:30000", protocols: ["hy2", "hysteria2"] },
  { key: "hop_interval", label: "跳跃间隔", placeholder: "30s", protocols: ["hy2", "hysteria2"] },
  { key: "hop_interval_max", label: "跳跃间隔上限", placeholder: "60s", protocols: ["hy2", "hysteria2"] },
  { key: "obfs", label: "混淆方式", placeholder: "salamander", protocols: ["hy2", "hysteria2"] },
  { key: "obfs_password", label: "混淆密码", kind: "secret", protocols: ["hy2", "hysteria2"] },
  { key: "up_mbps", label: "上行 Mbps", kind: "number", placeholder: "留空使用 BBR", protocols: ["hy2", "hysteria2"] },
  { key: "down_mbps", label: "下行 Mbps", kind: "number", placeholder: "留空使用 BBR", protocols: ["hy2", "hysteria2"] },
  { key: "bbr_profile", label: "BBR 模式", placeholder: "standard / conservative / aggressive", protocols: ["hy2", "hysteria2"] },
  { key: "disable_path_mtu_discovery", label: "禁用路径 MTU 发现", kind: "bool", protocols: ["hy2", "hysteria2"] },
  { key: "congestion_control", label: "拥塞控制", protocols: ["tuic"] },
  { key: "udp_relay_mode", label: "UDP 转发", protocols: ["tuic"] },
  { key: "zero_rtt", label: "0-RTT 握手", kind: "bool", protocols: ["tuic"] },
]

export function parseConfig(raw: string): Record<string, unknown> {
  const parsed: unknown = JSON.parse(raw || "{}")
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error("高级参数必须为 JSON 对象")
  return parsed as Record<string, unknown>
}

export function emptyProfile(groupID: number): Profile {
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

export function NodeEditor({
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
                    <div key={`${f.key}:${draft.protocol}:${profile.id}`} className="grid gap-1.5">
                      <Label>{f.label}</Label>
                      <Input
                        placeholder={f.placeholder}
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
                      placeholder={f.placeholder}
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

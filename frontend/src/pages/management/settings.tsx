import { useErrorToast } from "@/components/ui/toast"
import { useLayoutEffect, useRef, useState } from "react"
import { RotateCcw } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { invoke } from "@/bridge"
import { useConfirm } from "../management-confirm"
import { WindowsLoopback } from "./windows-loopback"
import { type JSONRecord, asList, Field, Toggle } from "../management-form"
import {
  type PageProps, str, num, rec, clone, opts, useAction, Header, Box, TextField, BoolField, PickField,
} from "./shared"
import {
  FontPicker, accentChoices, lanValidation, randomLANPassword, WindowsNetwork, applyAppearanceSettings,
} from "./settings-helpers"

export default function Settings({ snapshot, refresh, networkShortcut }: PageProps) {
  const s = rec(snapshot)
  const status = rec(s.status)
  const current = rec(s.settings)
  const a = useAction(refresh)
  const [draft, setDraft] = useState<JSONRecord | null>(null)
  const d = draft || current
  const confirmAction = useConfirm()
  const base = useRef<JSONRecord | null>(null)
  const [showLANPassword, setShowLANPassword] = useState(false)

  const currentRef = useRef(current)
  currentRef.current = current

  // Live-preview appearance edits directly on documentElement so theme/style/scale/font
  // changes give instant visual feedback, and restore committed settings only on unmount
  // or explicit draft cancel (avoiding flicker when background snapshot polls refresh `current`).
  useLayoutEffect(() => {
    if (!draft) {
      applyAppearanceSettings(currentRef.current)
      return
    }
    applyAppearanceSettings(d)
  }, [draft, d])

  useLayoutEffect(() => {
    return () => {
      applyAppearanceSettings(currentRef.current)
    }
  }, [])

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
  useErrorToast(!lanLocked && d.allow_lan ? lanError : "")
  const dnsLocked = s.status_verified !== true || !!status.tun_enabled || (!!status.tun_state && status.tun_state !== "off")
  const fakeIP = d.tun_fake_ip === true
  const tuning = [
    ["tun_split_dns", "国内 DNS 分流", "按路由顺序匹配域名。直连使用国内加密 DNS。代理在开启 Fake-IP 时使用虚拟地址。"],
    ["tun_parallel_dns", "DNS 并发择优", "并发查询同组的两个加密 DNS，采用先返回的有效地址。国内组使用阿里和腾讯。"],
    ["tun_auto_mtu", "自动调整 MTU", "根据启动前的出口网卡估算数据包大小。无法判断时使用默认值 1400。"],
  ] as const
  const defaultTUNName = str(rec(s.capabilities).default_tun_name)
  const tunName = str(d.tun_interface_name)
  const invalidTUNName = !!defaultTUNName && !/^[A-Za-z][A-Za-z0-9_-]{0,14}$/.test(tunName)
  useErrorToast(invalidTUNName ? "网卡名称须以英文字母开头，只能包含英文字母、数字、下划线和短横线，最多 15 个字符。" : "")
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
          if (dnsLocked && (k === "tun_fake_ip" || k === "tun_fake_ip_exclude" || tuning.some(([key]) => key === k)))
            throw Error("请先关闭 TUN 并确认路由已恢复，再修改 DNS 或 MTU 设置")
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
          <Box title="TUN 域名解析与性能">
            <div className="flex items-center justify-between gap-4">
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  <label htmlFor="tun-fake-ip" className="text-sm font-medium">启用 Fake-IP</label>
                  <Badge variant="secondary">{fakeIP ? "Fake-IP" : "真实 IP"}</Badge>
                </div>
                <p id="tun-dns-hint" className="text-xs text-muted-foreground">
                  {fakeIP
                    ? "局域网名称、本机 hosts 和本地 DNS 后缀使用真实地址。开启国内 DNS 分流后，确定直连的域名也使用真实地址。"
                    : "开启后，内置 TUN 会为普通域名分配虚拟地址。启用国内 DNS 分流时，确定直连的域名仍返回真实地址。"}
                </p>
              </div>
              <Switch
                id="tun-fake-ip"
                aria-describedby="tun-dns-hint tun-dns-state"
                checked={fakeIP}
                disabled={dnsLocked || a.busy}
                onCheckedChange={(v) => set({ ...d, tun_fake_ip: v })}
              />
            </div>
            {tuning.map(([key, label, hint]) => (
              <div key={key} className="flex items-center justify-between gap-4 border-t pt-3">
                <div className="space-y-1">
                  <label htmlFor={key} className="text-sm font-medium">{label}</label>
                  <p id={key + "-hint"} className="text-xs text-muted-foreground">
                    {hint}
                    {key === "tun_parallel_dns" && fakeIP && " Fake-IP 在本机分配地址，不发送并发请求。"}
                  </p>
                </div>
                <Switch
                  id={key}
                  aria-describedby={key + "-hint"}
                  checked={d[key] === true}
                  disabled={dnsLocked || a.busy}
                  onCheckedChange={(v) => set({ ...d, [key]: v })}
                />
              </div>
            ))}
            {(fakeIP || d.tun_split_dns === true || d.tun_parallel_dns === true) && (
              <div className="space-y-1.5">
                <label htmlFor="tun-local-domains" className="text-sm font-medium">补充内网域名（可选）</label>
                <Textarea
                  id="tun-local-domains"
                  aria-describedby="tun-domains-hint"
                  rows={2}
                  spellCheck={false}
                  className="min-h-14 font-mono text-xs"
                  disabled={dnsLocked || a.busy}
                  value={asList(d.tun_fake_ip_exclude).join("\n")}
                  placeholder="office.example.com"
                  onChange={(e) => set({ ...d, tun_fake_ip_exclude: e.target.value.split("\n") })}
                />
                <p id="tun-domains-hint" className="text-xs text-muted-foreground">
                  每行一个域名，包含其子域名。hosts 记录优先，局域网和系统内网后缀使用本地 DNS。此处不改变代理分流规则。
                </p>
              </div>
            )}
            <p id="tun-dns-state" className="text-xs text-muted-foreground">
              {dnsLocked ? "请先关闭 TUN 并确认路由已恢复，再更改 DNS 或 MTU 设置。" : "保存后下次开启 TUN 生效。仅使用系统代理或独立内核时不生效。"}
            </p>
          </Box>
          <Box title="本地代理与 TUN">
            <fieldset disabled={lanLocked || a.busy} className="grid items-start gap-3.5 md:grid-cols-2">
              {text("mixed_listen_addr", "本地监听地址")}
              {text("mixed_port", "本地混合端口 (HTTP/SOCKS5)", "number")}
              {snapshot.status.windows_tun_access && (
                <WindowsNetwork draft={d} change={set} locked={lanLocked || a.busy} access={snapshot.status.windows_tun_access} />
              )}
              <div className="space-y-1.5">
                {pick("tun_stack", "TUN 网络栈", ["mixed", "gvisor", "system"])}
                <p className="text-xs text-muted-foreground">默认 mixed 使用系统 TCP 和 gVisor UDP。切换后建议在相同线路下对比。</p>
              </div>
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
                    <p id="tun-name-hint" className="text-xs text-muted-foreground">保存后，下次启用 TUN 时使用此名称。</p>
                  </>
                ) : (
                  <Input aria-label="TUN 网卡名称" disabled value="由操作系统分配" />
                )}
              </Field>
            </fieldset>
            {lanLocked && (
              <p className="text-xs text-muted-foreground">
                请先停止内核并确认系统路由已恢复，再修改监听地址、端口、TUN 网络栈或网卡名称。
              </p>
            )}
            {bool("auto_set_system_proxy", "连接节点时自动开启系统代理", status.windows_tun_access
              ? "使用 TUN 时暂停自动开启，以兼容微软商店等应用。关闭 TUN 后会先验证连接再恢复代理。"
              : "开启后点击连接即可自动接管浏览器与系统网络流量")}
            <Field name="系统代理绕过地址（每行一项）">
              <Textarea
                className="font-mono text-xs"
                rows={4}
                value={asList(d.system_proxy_bypass).join("\n")}
                onChange={(e) => set({ ...d, system_proxy_bypass: e.target.value.split("\n") })}
              />
            </Field>
          </Box>

          {snapshot.status.windows_tun_access && <WindowsLoopback action={a} />}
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
                disabled={lanLocked || a.busy}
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
                    onFocus={(e) => { if (d.lan_password === "••••••••") e.target.select() }}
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
                    onClick={() => {
                      if (d.lan_password !== "••••••••") return setShowLANPassword(!showLANPassword)
                      void a.run(async () => {
                        const value = await invoke<string>("RevealLANPassword")
                        set({ ...d, lan_password: value })
                        setShowLANPassword(true)
                      }, "", false)
                    }}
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
                  void a.run(() => d.lan_password === "••••••••" ? invoke("CopyLANPassword") : invoke("CopyText", str(d.lan_password)), "密码已复制到系统剪贴板", false)
                }
              >
                复制认证密码
              </Button>
              {lanLocked && <p className="text-xs text-muted-foreground">停止核心并恢复系统路由后可修改局域网共享配置。</p>}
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

import { useEffect, useState } from "react"
import { FolderOpen, RefreshCw } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { invoke } from "@/bridge"
import { MihomoGroups } from "../mihomo-groups"
import { useConfirm } from "../management-confirm"
import {
  type JSONValue, type JSONRecord, Choice, Field, Toggle, JsonForm, parseEditorJSON,
} from "../management-form"
import {
  type PageProps, list, str, rec, useAction, Header, Box,
} from "./shared"

export default function Cores({ snapshot, refresh }: PageProps) {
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
  const installedPath = str(versions.find(v => v.version === version)?.path)
  const embedded = str(catalog.embedded_version) || (!status.core_external && str(status.core_version)) || "读取中…"
  const nodeRunning = !!status.running && !status.core_external
  const activeNative = !!status.running && !!status.core_external
  const label = (k: string) => k === "xray" ? "Xray" : k === "mihomo" ? "Mihomo" : "sing-box"

  return (
    <>
      <Header
        title="内核管理"
        subtitle="首页仪表盘会自动选择内核。需要使用自己的配置文件时，再启动独立内核。"
        extra={
          <>
            {config !== saved && <Badge variant="secondary">有未保存的更改</Badge>}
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
          </>
        }
      />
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
            : kind === "xray" ? "普通 XHTTP 节点只需安装 Xray，再回到首页仪表盘点击连接。"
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
        {installedPath && (
          <div className="flex min-w-0 items-start gap-2 text-xs text-muted-foreground">
            <FolderOpen className="size-4 shrink-0" aria-hidden="true" />
            <span className="shrink-0">内核位置</span>
            <code className="min-w-0 select-text break-all">{installedPath}</code>
          </div>
        )}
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
                  校验和启动会联网获取地理数据。11 个白名单规则集使用系统网络从 jsDelivr 直连下载。预览包含节点凭据，请勿分享。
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
        {nodeRunning && <p className="text-xs text-muted-foreground">如需启动独立内核，请先在首页仪表盘断开当前节点。</p>}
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

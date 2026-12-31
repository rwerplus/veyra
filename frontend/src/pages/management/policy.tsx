import { useToast } from "@/components/ui/toast"
import { useEffect, useState } from "react"
import { Plus, Trash2, X } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { invoke } from "@/bridge"
import { cn } from "@/lib/utils"
import { builtinPolicy } from "../builtin-policy"
import { SteamRouting } from "./steam-routing"
import { useConfirm } from "../management-confirm"
import {
  type JSONValue, type JSONRecord, asList,
  Choice, Field, JsonForm, move, parseEditorJSON,
} from "../management-form"
import {
  type PageProps, list, str, rec, clone, errorText,
  useAction, Header, Box, TextField, BoolField, PickField, Download, FileJSON, targets,
} from "./shared"

export default function PolicyPage({ snapshot, refresh }: PageProps) {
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
  const { show } = useToast()
  useEffect(() => {
    if (!stale) return
    show({kind: "warning", body: "策略已更新，当前草稿无法直接覆盖。", persistent: true,
      action: {label: "丢弃并重载", run: () => setDraft(null)}})
    return () => show()
  }, [stale, show])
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
            {dirty && <Badge variant="secondary">有未保存的更改</Badge>}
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
      {!!snapshot.steam_groups?.length && (
        <SteamRouting groups={snapshot.steam_groups} choices={rec(d.steam)} disabled={a.busy || stale}
          onChange={(id, value) => setDraft({ ...clone(d), steam: { ...rec(d.steam), [id]: value } })} />
      )}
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
          「绕过中国大陆」会自动加载应用目录中的本地规则集，可在「路由规则」中查看。载入后添加服务分组和 5 条优先匹配的域名覆写。
          {snapshot.profiles.length > 8
            ? "节点超过 8 个，请自行勾选组成员。"
            : snapshot.profiles.length > 1
              ? "包含现有节点及延迟选优组，保存后可能启动额外的 Xray 进程并定时测速。"
              : "默认使用当前连接的节点。"}
          自定义 DNS、故障转移和负载均衡请用「内核管理 → Mihomo → 内置覆写」。
        </p>
      </Box>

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
        <p className="text-xs text-muted-foreground">全局代理固定走当前节点。白名单未命中时只使用代理出口，兜底组无法保证代理时回到当前节点。</p>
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

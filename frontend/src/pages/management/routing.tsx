import { useMemo, useState } from "react"
import { Plus, Pencil, Trash2, Search, ArrowDown, ArrowUp, X } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { invoke } from "@/bridge"
import { cn } from "@/lib/utils"
import { RuleLibrary } from "./rule-library"
import { useConfirm } from "../management-confirm"
import {
  type JSONValue, type JSONRecord, asList, Choice, Toggle, parseEditorJSON,
} from "../management-form"
import {
  type PageProps, list, str, num, rec, clone, errorText,
  useAction, Header, Box, TextField, BoolField, PickField, targets,
} from "./shared"

const routingFields = [
  { key: "domains", label: "完整域名", group: "域名", placeholder: "example.com" },
  { key: "domain_suffixes", label: "域名后缀", group: "域名", placeholder: "google.com" },
  { key: "domain_keywords", label: "域名关键词", group: "域名", placeholder: "openai" },
  { key: "domain_regexes", label: "域名正则", group: "域名", placeholder: "^.+\\.example\\.com$" },
  { key: "ip_cidrs", label: "IP 地址段（CIDR）", group: "地址", placeholder: "192.168.0.0/16" },
  { key: "rule_sets", label: "规则集", group: "地址", placeholder: "direct / cncidr" },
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

export default function Routing({ snapshot, refresh }: PageProps) {
  const confirmAction = useConfirm()
  const s = rec(snapshot)
  const a = useAction(refresh)
  const [draft, setDraft] = useState<JSONRecord | null>(null)
  const [conditions, setConditions] = useState<JSONRecord>({})
  const [selectedFields, setSelectedFields] = useState<string[]>([])
  const [nextField, setNextField] = useState("domains")
  const [ruleQuery, setRuleQuery] = useState("")
  const [test, setTest] = useState("")
  const [destinationIP, setIP] = useState("")
  const [process, setProcess] = useState("")
  const [result, setResult] = useState<JSONRecord | null>(null)

  const id = num(rec(s.settings).active_routing_id)
  const canEdit = !["全局代理", "直连模式"].includes(str(list(s.routing_profiles).find(r => num(r.id) === id)?.name))
  const preview = async () => {
    setResult(null)
    const path = process.trim()
    const processName = path.split(/[\\/]/).pop() || ""
    setResult(rec(await invoke<JSONValue>("TestRule", {
      routing_profile_id: id, target: test, destination_ip: destinationIP.trim(),
      process_name: processName, process_path: path === processName ? "" : path,
    })))
  }
  const allRules = list(s.routing_rules)
  const rq = ruleQuery.trim().toLowerCase()
  const filteredRules = useMemo(() => {
    if (!rq) return allRules
    return allRules.filter((r) =>
      [r.name, routeSummary(r.conditions_json), targetName(r.action)]
        .join(" ")
        .toLowerCase()
        .includes(rq)
    )
  }, [allRules, rq])

  const swapRuleOrder = (idx: number, delta: number) => {
    if (rq) return
    const targetIdx = idx + delta
    if (targetIdx < 0 || targetIdx >= allRules.length) return
    const ids = allRules.map((r) => num(r.id))
    ids.splice(targetIdx, 0, ...ids.splice(idx, 1))
    void a.run(async () => {
      await invoke("ReorderRoutingRules", id, ids)
      setResult(null)
    }, "已调整规则优先级")
  }
  const create = () => {
    setDraft({
      id: 0,
      routing_profile_id: id,
      name: "",
      enabled: true,
      invert: false,
      sort_order: allRules.length,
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
        if (!rows.length) throw Error("请填写或移除「" + f.label + "」条件")
        if (f.key === "ports") {
          if (rows.some((v) => !/^\d+$/.test(v) || Number(v) < 1 || Number(v) > 65535))
            throw Error("端口必须是 1–65535 的整数")
          next[f.key] = rows.map(Number)
        } else {
          next[f.key] = rows
        }
      }
      await invoke("SaveRoutingRule", { ...draft, conditions_json: JSON.stringify(next) })
      setResult(null)
      setDraft(null)
    }, "路由规则已保存")

  return (
    <>
      <Header
        title="路由规则"
        subtitle="依次匹配代理组覆写、自定义规则、Steam 分流和通用规则集，未命中走代理。可在「代理组与覆写」切换 Steam 出口。"
        extra={
          <>
            {allRules.length > 0 && (
              <div className="relative w-52">
                <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
                <Input
                  className={cn("pl-9", ruleQuery && "pr-8")}
                  value={ruleQuery}
                  onChange={(e) => setRuleQuery(e.target.value)}
                  placeholder="筛选规则名称或条件…"
                  aria-label="筛选规则"
                />
                {ruleQuery && (
                  <button
                    type="button"
                    aria-label="清除筛选"
                    onClick={() => setRuleQuery("")}
                    className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                  >
                    <X className="size-3.5" />
                  </button>
                )}
              </div>
            )}
            <Button onClick={create} disabled={a.busy || !canEdit}>
              <Plus />
              新增规则
            </Button>
          </>
        }
      />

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

        <Box title="规则命中测试" description="按已填条件预览。缺少解析 IP、端口或进程时，实际出口可能不同。">
          <div className="flex gap-2">
            <Input
              value={test}
              onChange={(e) => { setTest(e.target.value); setResult(null) }}
              placeholder="输入域名或 IP，例如 openai.com 或 192.168.1.1"
              onKeyDown={(e) => {
                if (e.key === "Enter" && test.trim() && !a.busy) {
                  void a.run(
                    preview,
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
                  preview,
                  "",
                  false
                )
              }
            >
              测试
            </Button>
          </div>
          <details className="text-xs text-muted-foreground">
            <summary className="cursor-pointer">补充目标 IP、进程（可选）</summary>
            <div className="mt-2 flex gap-2">
              <Input value={destinationIP} aria-label="解析后的 IP" placeholder="解析后的 IP" onChange={(e) => { setIP(e.target.value); setResult(null) }} />
              <Input value={process} aria-label="进程名或路径" placeholder="进程名或路径" onChange={(e) => { setProcess(e.target.value); setResult(null) }} />
            </div>
          </details>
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
                {targets(s).find((t) => t.value === result.action)?.label || targetName(result.action)}
              </Badge>
              {str(result.matched_rule) && (
                <span className="text-muted-foreground">命中规则：{str(result.matched_rule)}</span>
              )}
              {str(result.reason) && <span className="text-muted-foreground">({str(result.reason)})</span>}
            </div>
          )}
        </Box>
      </div>

      <RuleLibrary snapshot={snapshot} refresh={refresh} />
      <div className="surface overflow-hidden">
        <div className="grid grid-cols-[minmax(0,1fr)_5.5rem_5rem_8.5rem] gap-3 border-b bg-muted/40 px-4 py-2.5 text-xs font-semibold text-muted-foreground">
          <span>自定义规则与匹配条件</span>
          <span>启用状态</span>
          <span>流量去向</span>
          <span className="text-right">操作</span>
        </div>
        {filteredRules.map((r, i) => (
          <div
            key={str(r.id)}
            className="grid grid-cols-[minmax(0,1fr)_5.5rem_5rem_8.5rem] gap-3 items-center border-b px-4 py-3 last:border-0 hover:bg-muted/25 transition-colors"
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
            <div className="flex justify-end gap-0.5">
              <Button
                variant="ghost"
                size="icon-sm"
                title="上移优先级"
                aria-label={"上移 " + str(r.name)}
                disabled={a.busy || !!rq || i === 0}
                onClick={() => swapRuleOrder(i, -1)}
              >
                <ArrowUp />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                title="下移优先级"
                aria-label={"下移 " + str(r.name)}
                disabled={a.busy || !!rq || i === filteredRules.length - 1}
                onClick={() => swapRuleOrder(i, 1)}
              >
                <ArrowDown />
              </Button>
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
        {!filteredRules.length && (
          <div className="text-sm text-muted-foreground py-12 text-center">
            {rq
              ? "没有符合筛选条件的路由规则。"
              : "当前路由方案暂无自定义规则（例如全局代理 / 直连预设会直接按方案默认出口转发）。"}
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
                  <span className="text-xs text-muted-foreground">域名和网段任一命中即可，端口、进程和规则集须同时满足</span>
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
                          {f.key === "rule_sets" ? (
                            <div className="flex flex-wrap gap-1.5">
                              {(snapshot.status.rule_sets?.lists ?? []).map((item) => {
                                const tags = asList(conditions.rule_sets)
                                const selected = tags.includes(item.tag)
                                return <Button key={item.tag} size="sm" disabled={!item.count} aria-pressed={selected}
                                  variant={selected ? "default" : "outline"}
                                  onClick={() => setConditions({...conditions, rule_sets: selected ? tags.filter((t) => t !== item.tag) : [...tags, item.tag]})}>
                                  {item.label} · {item.tag}
                                </Button>
                              })}
                            </div>
                          ) : <Textarea
                            aria-label={f.label}
                            className="font-mono text-xs"
                            rows={Math.min(4, Math.max(2, asList(conditions[f.key]).length))}
                            value={asList(conditions[f.key]).join("\n")}
                            onChange={(e) => setConditions({ ...conditions, [f.key]: e.target.value.split("\n") })}
                            placeholder={f.placeholder + "（每行一项）"}
                          />}
                        </div>
                      ))}
                    </div>
                  )
                })}

                {available.length > 0 && (
                  <div className="flex gap-2 items-center">
                    <div className="flex-1 min-w-0">
                      <Choice
                        label="新增条件类型"
                        value={available.some((f) => f.key === nextField) ? nextField : available[0].key}
                        onChange={setNextField}
                        options={available.map((f) => ({ value: f.key, label: f.group + " · " + f.label }))}
                      />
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

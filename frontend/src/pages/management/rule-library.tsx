import { useEffect, useState } from "react"
import { ChevronLeft, ChevronRight, FolderOpen, RefreshCw } from "lucide-react"
import { invoke, type Snapshot, type RuleList } from "@/bridge"
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from "@/components/ui/dialog"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useToast } from "@/components/ui/toast"
import { Box, time, errorText, type PageProps } from "./shared"

function RuleEntries({ list }: {list: RuleList}) {
  const [filter, setFilter] = useState("")
  const [offset, setOffset] = useState(0)
  const [page, setPage] = useState<{ entries: string[]; total: number }>()
  const { setError } = useToast()
  useEffect(() => {
    let current = true
    const timer = window.setTimeout(() => {
      void invoke<{entries:string[];total:number}>("SearchRuleSet", list.tag, filter, offset)
        .then((result) => { if (current) setPage(result) })
        .catch((e) => { if (current) { setPage(undefined); setError(errorText(e)) } })
    }, filter ? 180 : 0)
    return () => { current = false; window.clearTimeout(timer) }
  }, [list.tag, filter, offset, setError])
  return <>
    <DialogHeader>
      <DialogTitle>{list.label} · {list.tag}</DialogTitle>
      <DialogDescription>本地规则文件共 {list.count.toLocaleString()} 条。每页 50 条。</DialogDescription>
    </DialogHeader>
    <Input value={filter} aria-label="搜索规则集内容" maxLength={120} placeholder="搜索域名、地址段或进程名…" onChange={(e) => { setFilter(e.target.value); setOffset(0) }} />
    <div key={offset + filter} className="h-[min(42vh,24rem)] overflow-auto rounded-md border bg-muted/30 p-2 font-mono text-xs">
      {page?.entries.map((entry, i) => <div key={i} className="break-all px-2 py-1.5 even:bg-muted">{entry}</div>)}
      {page && !page.total && <p className="p-4 text-center text-muted-foreground">暂无匹配条目</p>}
    </div>
    <div className="flex items-center gap-2 text-xs text-muted-foreground">
      <span className="mr-auto">{page && page.total > 0 && (offset + 1) + "–" + (offset + page.entries.length) + " / " + page.total.toLocaleString()}</span>
      <Button size="sm" variant="outline" disabled={!offset} onClick={() => setOffset(offset - 50)}><ChevronLeft />上一页</Button>
      <Button size="sm" variant="outline" disabled={!page || offset + 50 >= page.total} onClick={() => setOffset(offset + 50)}>下一页<ChevronRight /></Button>
    </div>
  </>
}

export function listTarget(snapshot: Snapshot, item: RuleList) {
  const group = item.group && snapshot.policy.groups.find((g) => g.id === "velora-" + item.group)
  return group ? group.name : item.action === "block" ? "拦截" : item.action === "direct" ? "直连" : "代理"
}

export function RuleLibrary({ snapshot, refresh }: PageProps) {
  const [selected, setSelected] = useState<RuleList>()
  const [sending, setSending] = useState(false)
  const { setError } = useToast()
  const lib = snapshot.status.rule_sets
  if (!lib) return null
  const ruleMode = snapshot.routing_profiles.some((p) => p.id === snapshot.settings.active_routing_id && p.is_preset && p.name === "绕过中国大陆")
  const live = snapshot.status.running && ruleMode && !snapshot.status.core_external
  const total = lib.lists.reduce((n, f) => n + f.count, 0)
  const updating = sending || lib.updating
  const state = !snapshot.status_verified ? "状态待核实" : !total ? "尚未就绪" : !ruleMode || snapshot.status.core_external ?
    "当前模式未启用" : !live ? "连接时加载" : lib.applied ? "已加载" : "待重新连接"
  return (
    <Box title={"本地规则集 · " + lib.lists.filter((f) => f.count > 0).length + " / " + lib.lists.length + "  ·  " + total.toLocaleString() + " 条"}
      description={"Loyalsoldier 白名单 · " + (lib.bundled ? "内置离线版" : "每天自动更新") + " · " + time(lib.updated) + " · " + state}
      extra={<Button variant="outline" size="sm" disabled={updating || !snapshot.status_verified} onClick={async () => {
        setSending(true)
        try {
          await invoke("UpdateRuleSets")
          await refresh()
        } catch (e) { setError(errorText(e)) } finally { setSending(false) }
      }}><RefreshCw className={updating ? "animate-spin" : ""}/>{updating ? "正在更新" : live ? "更新并应用" : "立即更新"}</Button>}>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,15rem),1fr))] gap-2">
        {lib.lists.map((item) => (
          <button key={item.tag} disabled={!item.count} onClick={() => setSelected(item)}
            className="flex min-w-0 items-center justify-between gap-2 rounded-lg border bg-muted/25 px-3 py-2 text-left hover:bg-accent">
            <span className="grid min-w-0">
              <span className="truncate text-sm font-medium">{item.label}</span>
              <span className="truncate text-xs text-muted-foreground">{item.tag} · {listTarget(snapshot, item)}</span>
            </span>
            <span className="text-sm tabular-nums">{item.count.toLocaleString()}</span>
          </button>
        ))}
      </div>
      <div className="flex items-center gap-1.5 text-xs text-muted-foreground" title={lib.directory}>
        <FolderOpen className="size-4 shrink-0"/><span className="truncate select-text">{lib.directory}</span>
      </div>
      <Dialog open={!!selected} onOpenChange={(open) => { if (!open) setSelected(undefined) }}>
        <DialogContent className="sm:max-w-xl">{selected && <RuleEntries list={selected} />}</DialogContent>
      </Dialog>
    </Box>
  )
}

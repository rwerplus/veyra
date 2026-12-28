import { useEffect, useMemo, useState } from "react"
import {
  ArrowUpDown, Check, ChevronDown, ClipboardPaste, FolderOpen,
  Gauge, ListFilter, Plus, Search, Server, Upload, X,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Progress } from "@/components/ui/progress"
import { invoke, type Profile, type Snapshot } from "@/bridge"
import { bytes, rate } from "@/lib/format"
import { cn } from "@/lib/utils"
import { NodeBatchBar } from "./nodes/node-batch-bar"
import { emptyProfile, NodeEditor } from "./nodes/node-editor"
import { NodeImportDialog } from "./nodes/node-import-dialog"
import { NodeTable } from "./nodes/node-table"
import { TrafficChart, useNodeTests, type RunAction } from "./nodes/node-traffic"

export { bytes, rate, useNodeTests, type RunAction }

export function NodesPage({
  snapshot,
  run,
  tests,
  pending,
  onNavigate,
  selectedId,
  setSelectedId,
  initialGroup = 0,
}: {
  snapshot: Snapshot
  run: RunAction
  tests: ReturnType<typeof useNodeTests>
  pending: boolean
  onNavigate: (page: string) => void
  selectedId: number
  setSelectedId: (id: number) => void
  initialGroup?: number
}) {
  const [search, setSearch] = useState("")
  const [group, setGroup] = useState(initialGroup)
  useEffect(() => {
    setGroup(initialGroup)
  }, [initialGroup])
  const [protocolFilter, setProtocolFilter] = useState("all")
  const [sort, setSort] = useState(false)
  const [batchMode, setBatchMode] = useState(false)
  const [batchIds, setBatchIds] = useState<number[]>([])
  const [editing, setEditing] = useState<Profile | null>(null)
  const [deleting, setDeleting] = useState<Profile | null>(null)
  const [importOpen, setImportOpen] = useState(false)
  const [result, setResult] = useState("")
  const [importWarnings, setImportWarnings] = useState<string[]>([])
  const [showImportWarnings, setShowImportWarnings] = useState(false)
  const { checks, checking, testProgress, testNodes } = tests

  const groupProfiles = useMemo(
    () => snapshot.profiles.filter((p) => !group || p.group_id === group),
    [snapshot.profiles, group]
  )
  const protocols = useMemo(
    () => Array.from(new Set(groupProfiles.map((p) => p.protocol.toLowerCase()))).sort(),
    [groupProfiles]
  )
  useEffect(() => {
    if (protocolFilter !== "all" && !protocols.includes(protocolFilter)) setProtocolFilter("all")
  }, [protocolFilter, protocols])

  useEffect(() => {
    const valid = new Set(snapshot.profiles.map((p) => p.id))
    setBatchIds((prev) => {
      const next = prev.filter((id) => valid.has(id))
      return next.length === prev.length ? prev : next
    })
  }, [snapshot.profiles])

  const shown = useMemo(() => {
    const q = search.trim().toLowerCase()
    const list = groupProfiles.filter(
      (p) =>
        (protocolFilter === "all" || p.protocol.toLowerCase() === protocolFilter) &&
        (!q || `${p.name} ${p.protocol} ${p.address} ${p.country_code}`.toLowerCase().includes(q))
    )
    if (sort) {
      list.sort((a, b) => {
        const la = checks[a.id]?.latency_ms ?? a.latency_ms
        const lb = checks[b.id]?.latency_ms ?? b.latency_ms
        return (la > 0 ? la : Infinity) - (lb > 0 ? lb : Infinity)
      })
    }
    return list
  }, [groupProfiles, protocolFilter, search, sort, checks])

  const s = snapshot.status
  const activeRunningId = s.running ? s.active_profile_id : 0

  const setNotice = (message: string, warnings: string[] = []) => {
    setResult(message)
    setImportWarnings(warnings)
    setShowImportWarnings(false)
  }

  const applyImportNotice = (prefix: string, count: number, errors: string[]) => {
    const firstErr = errors[0]
    setNotice(
      `${prefix} ${count} 个节点${errors.length ? `（跳过 ${errors.length} 项${firstErr ? `：${firstErr}` : ""}）` : ""}`,
      errors
    )
  }

  const installXray = () =>
    void run("安装官方 Xray", async () => {
      const release = await invoke<{ version: string }>("CheckCoreRelease", "xray")
      if (!release.version) throw Error("未找到官方 Xray 稳定版本")
      await invoke("InstallCore", { kind: "xray", version: release.version })
      setNotice("官方 Xray 已安装，可重新测试 XHTTP 节点")
    })

  const openImport = () => setImportOpen(true)

  const quickClipboardImport = async () => {
    const targetGroup = group || snapshot.groups[0]?.id || 0
    if (!targetGroup) {
      openImport()
      return
    }
    try {
      const clip = (await invoke<string>("ClipboardText")).trim()
      if (!clip) {
        openImport()
        return
      }
      let response: { imported?: Profile[]; errors?: string[] } | undefined
      const ok = await run("剪贴板导入节点", async () => {
        response = await invoke("ImportContent", targetGroup, clip)
      })
      if (ok) {
        applyImportNotice("已从剪贴板导入", response?.imported?.length ?? 0, response?.errors ?? [])
      }
    } catch {
      openImport()
    }
  }

  const connectOrSwitch = (p: Profile) => {
    if (pending || !snapshot.status_verified) return
    const active = s.running && s.active_profile_id === p.id
    if (s.core_external && !active) return
    setSelectedId(p.id)
    void run(active ? "断开连接" : s.running ? "切换节点" : "连接节点", () =>
      active ? invoke("StopCore") : invoke("StartProfile", p.id)
    )
  }

  const toggleBatchId = (id: number) => {
    setBatchIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }

  const deleteBatch = async (ids: number[]) => {
    let deleted = 0
    const failures: string[] = []
    await run("批量删除节点", async () => {
      for (const id of ids) {
        try {
          await invoke("DeleteProfile", id)
          deleted++
        } catch (e) {
          failures.push(e instanceof Error ? e.message : String(e))
        }
      }
    })
    setBatchIds((prev) => prev.filter((id) => !ids.includes(id)))
    if (deleted || failures.length) {
      setNotice(
        `已删除 ${deleted} 个节点${failures.length ? `（失败 ${failures.length} 项）` : ""}`,
        failures
      )
    }
  }

  const isPinging = checking.length > 0
  const percent = testProgress ? Math.floor((100 * testProgress.done) / testProgress.total) : 0

  return (
    <div className="nodes-page">
      <div className="page-heading">
        <div>
          <h1>代理节点</h1>
          <p className="page-subtitle">
            共 {snapshot.profiles.length} 个节点 · {snapshot.groups.length} 个分组
          </p>
        </div>
        <div className="flex gap-2 flex-wrap justify-end">
          <Button variant="outline" disabled={pending} onClick={() => void quickClipboardImport()}>
            <ClipboardPaste />
            剪贴板导入
          </Button>
          <Button variant="outline" disabled={pending} onClick={() => onNavigate("subscriptions")}>
            <FolderOpen />
            订阅管理
          </Button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button disabled={pending}>
                <Plus /> 添加节点
                <ChevronDown />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={openImport}>
                <ClipboardPaste /> 导入链接 / Clash 配置
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => setEditing(emptyProfile(group || snapshot.groups[0]?.id || 0))}>
                <Plus /> 手动新建节点
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>

      <TrafficChart snapshot={snapshot} />

      {result && (
        <div className={cn("notice", importWarnings.length > 0 && "flex-col items-stretch gap-1.5")}>
          <div className="flex items-center gap-2 min-w-0 w-full">
            <Check className="size-4 shrink-0" />
            <span className="flex-1 min-w-0">{result}</span>
            {importWarnings.length > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="xs"
                className="shrink-0"
                onClick={() => setShowImportWarnings((v) => !v)}
              >
                {showImportWarnings ? "收起失败详情" : `查看全部 ${importWarnings.length} 条失败详情`}
              </Button>
            )}
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="size-6 shrink-0"
              aria-label="关闭提示"
              onClick={() => setNotice("")}
            >
              <X className="size-3.5" />
            </Button>
          </div>
          {showImportWarnings && importWarnings.length > 0 && (
            <ul className="mt-1 max-h-40 overflow-y-auto space-y-1 border-t border-border/60 pt-2 text-xs text-muted-foreground font-mono">
              {importWarnings.map((warn, idx) => (
                <li key={idx} className="break-words">{warn}</li>
              ))}
            </ul>
          )}
        </div>
      )}

      <section className="node-table surface">
        <div className="node-toolbar">
          <div className="group-tabs">
            <button className={cn("group-tab", group === 0 && "active")} onClick={() => setGroup(0)}>
              全部 <span>{snapshot.profiles.length}</span>
            </button>
            {snapshot.groups.map((g) => (
              <button
                key={g.id}
                className={cn("group-tab", group === g.id && "active")}
                onClick={() => setGroup(g.id)}
              >
                {g.name}
                <span>{snapshot.profiles.filter((p) => p.group_id === g.id).length}</span>
              </button>
            ))}
          </div>
          <div className="node-search-row">
            <div className="relative min-w-0 flex-1 sm:max-w-xs">
              <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
              <Input
                className={cn("pl-9", search && "pr-8")}
                placeholder="搜索节点名称、服务器或协议…"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                aria-label="搜索节点"
              />
              {search && (
                <button
                  type="button"
                  aria-label="清除搜索"
                  onClick={() => setSearch("")}
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                >
                  <X className="size-3.5" />
                </button>
              )}
            </div>
            {protocols.length > 1 && (
              <select
                aria-label="按协议筛选"
                className="h-8 rounded-md border border-input bg-background px-2 text-xs"
                value={protocolFilter}
                onChange={(e) => setProtocolFilter(e.target.value)}
              >
                <option value="all">全部协议</option>
                {protocols.map((proto) => (
                  <option key={proto} value={proto}>
                    {proto.toUpperCase()}
                  </option>
                ))}
              </select>
            )}
            <Button
              variant="outline"
              size="sm"
              disabled={!shown.length || isPinging}
              onClick={() => testNodes(shown.map((p) => p.id))}
            >
              <Gauge />
              {isPinging ? "测速中…" : "测速"}
            </Button>
            <Button variant={sort ? "secondary" : "outline"} size="sm" aria-pressed={sort} onClick={() => setSort(!sort)}>
              <ArrowUpDown /> 延迟排序
            </Button>
            <Button
              variant={batchMode ? "secondary" : "outline"}
              size="sm"
              aria-pressed={batchMode}
              disabled={!snapshot.profiles.length}
              onClick={() => {
                setBatchMode((v) => !v)
                setBatchIds([])
              }}
            >
              {batchMode ? "退出批量" : "批量管理"}
            </Button>
            <Badge variant="outline" className="ml-auto">
              {shown.length} 项
            </Badge>
          </div>
        </div>

        {batchMode && (
          <NodeBatchBar
            shown={shown}
            selectedIds={batchIds}
            onChangeSelected={setBatchIds}
            activeRunningId={activeRunningId}
            checks={checks}
            isPinging={isPinging}
            pending={pending}
            onTestSelected={testNodes}
            onDeleteSelected={deleteBatch}
            onExit={() => {
              setBatchMode(false)
              setBatchIds([])
            }}
          />
        )}

        {testProgress && (
          <div className="test-progress">
            <div className="test-progress-info">
              <span className="test-progress-title">
                {isPinging ? <Gauge aria-hidden /> : <Check aria-hidden />}
                {testProgress.mode === "tcp" ? "TCP 握手" : "URL 测速"}{!isPinging && "完成"}
                <strong>{testProgress.done}/{testProgress.total}</strong>
              </span>
              <span className="text-success">{testProgress.passed} 通过</span>
              <span className={testProgress.done > testProgress.passed ? "text-destructive" : undefined}>
                {testProgress.done - testProgress.passed} 失败
              </span>
              <strong className="test-percent">{percent}%</strong>
            </div>
            <Progress
              aria-label="节点测速进度"
              aria-valuetext={`已完成 ${testProgress.done} 项，共 ${testProgress.total} 项`}
              value={percent}
            />
          </div>
        )}

        {!shown.length ? (
          <div className="empty-node">
            <div className="empty-icon">
              <Server />
            </div>
            <h2>{snapshot.profiles.length ? "没有匹配的节点" : "还没有代理节点"}</h2>
            <p>
              {snapshot.profiles.length
                ? "尝试调整搜索关键词或切换到其他分组。"
                : "支持粘贴分享链接、Base64 订阅内容、Clash YAML 或添加远程机场订阅。"}
            </p>
            <div className="flex gap-2 justify-center flex-wrap">
              {snapshot.profiles.length ? (
                <Button
                  variant="outline"
                  onClick={() => {
                    setSearch("")
                    setGroup(0)
                    setProtocolFilter("all")
                  }}
                >
                  <ListFilter />
                  清除筛选
                </Button>
              ) : (
                <>
                  <Button onClick={openImport}>
                    <Upload /> 导入节点
                  </Button>
                  <Button variant="outline" onClick={() => onNavigate("subscriptions")}>
                    添加订阅
                  </Button>
                </>
              )}
            </div>
          </div>
        ) : (
          <NodeTable
            shown={shown}
            groups={snapshot.groups}
            status={s}
            statusVerified={snapshot.status_verified}
            selectedId={selectedId}
            onSelectId={setSelectedId}
            batchMode={batchMode}
            batchIds={batchIds}
            onToggleBatchId={toggleBatchId}
            onChangeBatchIds={setBatchIds}
            checks={checks}
            checking={checking}
            pending={pending}
            onConnectOrSwitch={connectOrSwitch}
            onTestNodes={testNodes}
            onEdit={setEditing}
            onDelete={setDeleting}
            onInstallXray={installXray}
            onCopyShareURI={(p, uri) =>
              void invoke("CopyText", uri).then(() => setNotice(`已复制「${p.name}」分享链接`))
            }
          />
        )}

        <footer className="table-footer">
          <span>
            显示 {shown.length} / {snapshot.profiles.length} 个节点 · 双击任意节点可直接连接或切换
          </span>
          <span className="flex items-center gap-1.5">
            <span className={cn("status-dot", s.running && "online")} />
            {s.running ? `当前连接：${s.active_name}` : "本地节点库就绪"}
          </span>
        </footer>
      </section>

      {editing && (
        <NodeEditor
          key={editing.id}
          profile={editing}
          groups={snapshot.groups}
          pending={pending}
          run={run}
          onClose={() => setEditing(null)}
        />
      )}

      <NodeImportDialog
        open={importOpen}
        onOpenChange={setImportOpen}
        groups={snapshot.groups}
        defaultGroupId={group || snapshot.groups[0]?.id || 0}
        pending={pending}
        run={run}
        onImported={({ count, errors }) => applyImportNotice("已导入", count, errors)}
      />

      <Dialog
        open={!!deleting}
        onOpenChange={(v) => {
          if (!v && !pending) setDeleting(null)
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>删除节点</DialogTitle>
            <DialogDescription>确定从本地配置中永久移除「{deleting?.name}」？</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" disabled={pending} onClick={() => setDeleting(null)}>
              取消
            </Button>
            <Button
              variant="destructive"
              disabled={pending}
              onClick={async () => {
                if (!deleting) return
                const ok = await run("删除节点", () => invoke("DeleteProfile", deleting.id))
                if (ok) setDeleting(null)
              }}
            >
              确认删除
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

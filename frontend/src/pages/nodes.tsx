import { useToast } from "@/components/ui/toast"
import { useTUNRestart } from "@/components/tun-restart"
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react"
import {
  ArrowUpDown, ChevronDown, ClipboardPaste, FolderOpen,
  Gauge, ListFilter, LocateFixed, Plus, Search, Server, Upload, X,
} from "lucide-react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { invoke, type Profile, type Snapshot } from "@/bridge"
import { cn } from "@/lib/utils"
import { Choice } from "./management-form"
import { NodeBatchBar } from "./nodes/node-batch-bar"
import { emptyProfile, NodeEditor } from "./nodes/node-editor"
import { NodeImportDialog } from "./nodes/node-import-dialog"
import { HomeNodes } from "./nodes/home-nodes"
import { NodeTable } from "./nodes/node-table"
import { isSummary, useNodeTests, type RunAction } from "./nodes/node-tests"

export { useNodeTests, type RunAction }

export function NodesPage({
  home,
  snapshot,
  run,
  tests,
  pending: actionPending,
  onNavigate,
  selectedId,
  setSelectedId,
  initialGroup = 0,
}: {
  home: boolean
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
  const pending = actionPending || !!snapshot.capabilities.resuming_tun_profile
  const restart = useTUNRestart(snapshot, run, pending)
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
  const { show, setError } = useToast()
  const { checks, checking, testNodes } = tests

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

  const table = useRef<HTMLElement>(null)
  const [locating, setLocating] = useState(false)
  const locateActive = () => {
    if (!shown.some((p) => p.id === activeRunningId)) {
      setGroup(0)
      setSearch("")
      setProtocolFilter("all")
    }
    setSelectedId(activeRunningId)
    setLocating(true)
  }

  useLayoutEffect(() => {
    if (!locating) return
    const row = table.current?.querySelector(".active-node")
    row?.scrollIntoView({ block: "nearest" })
    row?.querySelector<HTMLButtonElement>(".row-radio")?.focus({ preventScroll: true })
    setLocating(false)
  }, [locating])

  const setNotice = (message: string, warnings: string[] = []) => {
    show({
      kind: warnings.length ? "warning" : "success",
      body: warnings.length ? <ImportDetails message={message} warnings={warnings} /> : message,
      persistent: warnings.length > 0,
    })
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
    if (restart.beforeConnect(p.id)) return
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

  return (
    <div className="nodes-page">
      {restart.dialog}
      {home ? (
        <HomeNodes snapshot={snapshot} pending={pending} tests={tests} run={run}
          selectedId={selectedId} onSelect={setSelectedId} onConnect={connectOrSwitch}
          onImport={openImport} onPaste={quickClipboardImport} onSubscribe={() => onNavigate("subscriptions")}
          onCreate={() => setEditing(emptyProfile(snapshot.groups[0]?.id || 0))} />
      ) : <>
      <div className="node-library-heading">
        <h1>代理节点</h1>
        <div className="group-tabs" role="group" aria-label="节点分组">
          <button className={cn("group-tab", group === 0 && "active")} aria-pressed={group === 0} onClick={() => setGroup(0)}>
            全部 <span>{snapshot.profiles.length}</span>
          </button>
          {snapshot.groups.map((g) => (
            <button
              key={g.id}
              className={cn("group-tab", group === g.id && "active")}
              aria-pressed={group === g.id}
              onClick={() => setGroup(g.id)}
            >
              {g.name}
              <span>{snapshot.profiles.filter((p) => p.group_id === g.id).length}</span>
            </button>
          ))}
        </div>
        <div className="node-import-actions">
          <Button variant="ghost" disabled={pending} onClick={() => void quickClipboardImport()}>
            <ClipboardPaste />
            剪贴板导入
          </Button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button disabled={pending}>
                <Plus /> 添加节点
                <ChevronDown />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => onNavigate("subscriptions")}>
                <FolderOpen /> 订阅管理
              </DropdownMenuItem>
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

      <section className="node-table surface" ref={table} aria-label="节点列表">
        <div className="node-toolbar">
          <div className="node-search-row">
            <div className="node-search">
              <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
              <Input
                className={cn("pl-9", search && "pr-8")}
                placeholder="搜索节点、服务器或协议"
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
              <div className="w-32">
                <Choice size="sm" label="按协议筛选" value={protocolFilter} onChange={setProtocolFilter}
                  options={[{value: "all", label: "全部协议"}, ...protocols.map((proto) => ({value: proto, label: proto.toUpperCase()}))]} />
              </div>
            )}
            <div className="node-tools">
              {!batchMode && snapshot.status_verified && activeRunningId > 0 &&
                snapshot.profiles.some((p) => p.id === activeRunningId) && (
                <Button variant="ghost" size="sm" onClick={locateActive} aria-label="定位当前节点" title="定位当前节点">
                  <LocateFixed /> <span>定位当前</span>
                </Button>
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
              <Button title="延迟排序" aria-label="延迟排序" variant={sort ? "secondary" : "outline"} size="sm" aria-pressed={sort} onClick={() => setSort(!sort)}>
                <ArrowUpDown /> <span>延迟排序</span>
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
            </div>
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
            onEdit={(p) => {
              if (!isSummary(p)) return setEditing(p)
              void invoke<Profile>("ProfileForEdit", p.id).then(setEditing).catch(() => setError("节点读取失败，请刷新重试。"))
            }}
            onDelete={setDeleting}
            onInstallXray={installXray}
            onCopyShareURI={(p, uri) =>
              void (isSummary(p) ? invoke("CopyProfileLink", p.id) : invoke("CopyText", uri)).then(() => setNotice(`已复制「${p.name}」分享链接`)).catch(() => setError("复制失败，请检查剪贴板。"))
            }
          />
        )}

        <footer className="table-footer">
          <span>显示 {shown.length} / {snapshot.profiles.length} 个节点</span>
          {!batchMode && !!shown.length && <span>双击节点即可连接或切换</span>}
        </footer>
      </section>
      </>}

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

function ImportDetails({message, warnings}: {message: string; warnings: string[]}) {
  const [expanded, setExpanded] = useState(false)
  return <>
    <div>{message}</div>
    <Button variant="link" size="xs" className="px-0" onClick={() => setExpanded(!expanded)}>
      {expanded ? "收起失败详情" : "查看全部 " + warnings.length + " 条失败详情"}
    </Button>
    {expanded && <ul className="mt-1 space-y-1 border-t pt-2 text-xs text-muted-foreground">
      {warnings.map((warn, index) => <li key={index}>{warn}</li>)}
    </ul>}
  </>
}

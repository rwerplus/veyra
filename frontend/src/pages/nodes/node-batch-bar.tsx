import { useMemo, useState } from "react"
import { Gauge, Trash2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import type { PingResult, Profile } from "@/bridge"

/**
 * Returns duplicate profile IDs keyed by protocol|address|port while leaving
 * one keeper unselected per group (prefer active node, then lowest positive latency, else first).
 */
export function findDuplicateIds(profiles: Profile[], activeProfileId: number): number[] {
  const buckets = new Map<string, Profile[]>()
  for (const p of profiles) {
    const addr = p.address.trim().toLowerCase()
    if (!addr) continue
    const key = `${p.protocol.toLowerCase()}|${addr}|${p.port}`
    const arr = buckets.get(key)
    if (arr) arr.push(p)
    else buckets.set(key, [p])
  }
  const dupes: number[] = []
  for (const group of buckets.values()) {
    if (group.length < 2) continue
    const keeper =
      group.find((p) => p.id === activeProfileId) ??
      [...group]
        .filter((p) => p.latency_ms > 0)
        .sort((a, b) => a.latency_ms - b.latency_ms)[0] ??
      group[0]
    for (const p of group) {
      if (p.id !== keeper.id && p.id !== activeProfileId) dupes.push(p.id)
    }
  }
  return dupes
}

export function NodeBatchBar({
  shown,
  selectedIds,
  onChangeSelected,
  activeRunningId,
  checks,
  isPinging,
  pending,
  onTestSelected,
  onDeleteSelected,
  onExit,
}: {
  shown: Profile[]
  selectedIds: number[]
  onChangeSelected: (ids: number[]) => void
  activeRunningId: number
  checks: Record<number, PingResult | undefined>
  isPinging: boolean
  pending: boolean
  onTestSelected: (ids: number[]) => void
  onDeleteSelected: (ids: number[]) => Promise<void>
  onExit: () => void
}) {
  const [confirmOpen, setConfirmOpen] = useState(false)

  const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds])
  const shownIds = useMemo(() => shown.map((p) => p.id), [shown])
  const allShownSelected = shown.length > 0 && shownIds.every((id) => selectedSet.has(id))

  const failedIds = useMemo(
    () =>
      shown
        .filter((p) => {
          const checked = checks[p.id]
          const value = checked ? checked.latency_ms : p.latency_ms
          return value === 0 || !!checked?.error
        })
        .map((p) => p.id),
    [shown, checks]
  )

  const duplicateIds = useMemo(() => findDuplicateIds(shown, activeRunningId), [shown, activeRunningId])
  const deletableIds = useMemo(
    () => selectedIds.filter((id) => id !== activeRunningId),
    [selectedIds, activeRunningId]
  )
  const skippedActive = activeRunningId > 0 && selectedIds.includes(activeRunningId)

  return (
    <>
      <div className="border-b px-4 py-2.5 flex flex-wrap items-center gap-2 bg-muted/40 text-xs">
        <span className="font-medium tabular-nums mr-1">已选 {selectedIds.length} 项</span>
        <Button
          type="button"
          variant="outline"
          size="xs"
          disabled={!shown.length}
          onClick={() => onChangeSelected(allShownSelected ? [] : shownIds)}
        >
          {allShownSelected ? "取消全选" : "全选当前"}
        </Button>
        <Button
          type="button"
          variant="outline"
          size="xs"
          disabled={!failedIds.length}
          onClick={() => onChangeSelected(failedIds)}
        >
          选中失败 ({failedIds.length})
        </Button>
        <Button
          type="button"
          variant="outline"
          size="xs"
          disabled={!duplicateIds.length}
          onClick={() => onChangeSelected(duplicateIds)}
        >
          选中重复 ({duplicateIds.length})
        </Button>
        <div className="ml-auto flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="xs"
            disabled={!selectedIds.length || isPinging}
            onClick={() => onTestSelected(selectedIds)}
          >
            <Gauge /> 批量测速
          </Button>
          <Button
            type="button"
            variant="destructive"
            size="xs"
            disabled={!deletableIds.length || pending}
            onClick={() => setConfirmOpen(true)}
          >
            <Trash2 /> 批量删除
          </Button>
          <Button type="button" variant="ghost" size="xs" onClick={onExit}>
            完成
          </Button>
        </div>
      </div>

      <Dialog
        open={confirmOpen}
        onOpenChange={(v) => {
          if (!pending) setConfirmOpen(v)
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>批量删除节点</DialogTitle>
            <DialogDescription>
              确定从本地配置中永久移除已选中的 {deletableIds.length} 个节点？
              {skippedActive ? "（已自动跳过当前连接节点）" : ""}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button type="button" variant="outline" disabled={pending} onClick={() => setConfirmOpen(false)}>
              取消
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={pending || !deletableIds.length}
              onClick={async () => {
                await onDeleteSelected(deletableIds)
                setConfirmOpen(false)
              }}
            >
              确认批量删除
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

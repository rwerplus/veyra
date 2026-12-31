import { useMemo } from "react"
import { Copy, Ellipsis, Gauge, Pencil, Power, Server, Trash2 } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import type { PingResult, Profile, Snapshot } from "@/bridge"
import { latency } from "@/lib/format"
import { cn } from "@/lib/utils"
import { isSummary, needsXray, rawURIOf, serverPortsOf } from "./node-tests"

export function NodeTable({
  shown,
  groups,
  status,
  statusVerified,
  selectedId,
  onSelectId,
  batchMode,
  batchIds,
  onToggleBatchId,
  onChangeBatchIds,
  checks,
  checking,
  pending,
  onConnectOrSwitch,
  onTestNodes,
  onEdit,
  onDelete,
  onInstallXray,
  onCopyShareURI,
}: {
  shown: Profile[]
  groups: Snapshot["groups"]
  status: Snapshot["status"]
  statusVerified: boolean
  selectedId: number
  onSelectId: (id: number) => void
  batchMode: boolean
  batchIds: number[]
  onToggleBatchId: (id: number) => void
  onChangeBatchIds: (ids: number[]) => void
  checks: Record<number, PingResult | undefined>
  checking: number[]
  pending: boolean
  onConnectOrSwitch: (p: Profile) => void
  onTestNodes: (ids: number[]) => void
  onEdit: (p: Profile) => void
  onDelete: (p: Profile) => void
  onInstallXray: () => void
  onCopyShareURI: (profile: Profile, uri: string) => void
}) {
  const batchSet = useMemo(() => new Set(batchIds), [batchIds])
  const allShownSelected = shown.length > 0 && shown.every((p) => batchSet.has(p.id))
  const isPinging = checking.length > 0

  return (
    <Table className="node-grid">
      <TableHeader>
        <TableRow>
          <TableHead className="w-11">
            {batchMode && (
              <Checkbox
                aria-label="全选当前节点"
                checked={allShownSelected}
                onCheckedChange={(checked) => onChangeBatchIds(checked === true ? shown.map((p) => p.id) : [])}
              />
            )}
          </TableHead>
          <TableHead>节点名称</TableHead>
          <TableHead>协议</TableHead>
          <TableHead className="server-address">服务器</TableHead>
          <TableHead>延迟</TableHead>
          <TableHead className="text-right">操作</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {shown.map((p) => {
          const active = status.running && status.active_profile_id === p.id
          const selected = batchMode ? batchSet.has(p.id) : p.id === selectedId
          const checked = checks[p.id]
          const busy = checking.includes(p.id)
          const value = checked ? checked.latency_ms : p.latency_ms
          const requiresXray = needsXray(p)
          const hopPorts = serverPortsOf(p)
          const fail = !!checked?.error
          const shareURI = rawURIOf(p)
          const groupName = groups.find((g) => g.id === p.group_id)?.name || "默认分组"
          const pillClass = busy
            ? "latency-idle"
            : fail || value === 0
              ? "latency-fail"
              : value > 0 && value < 120
                ? "latency-fast"
                : value >= 120 && value < 260
                  ? "latency-medium"
                  : value >= 260
                    ? "latency-slow"
                    : "latency-idle"

          return (
            <TableRow
              key={p.id}
              data-state={selected ? "selected" : undefined}
              onClick={() => (batchMode ? onToggleBatchId(p.id) : onSelectId(p.id))}
              onDoubleClick={() => {
                if (!batchMode && !active) onConnectOrSwitch(p)
              }}
              className={cn("cursor-pointer select-none", active && statusVerified && "active-node")}
            >
              <TableCell>
                {batchMode ? (
                  <Checkbox
                    aria-label={`勾选 ${p.name}`}
                    checked={batchSet.has(p.id)}
                    onClick={(e) => e.stopPropagation()}
                    onCheckedChange={() => onToggleBatchId(p.id)}
                  />
                ) : (
                  <button
                    type="button"
                    aria-label={`选择 ${p.name}`}
                    aria-pressed={selected}
                    onClick={(e) => {
                      e.stopPropagation()
                      onSelectId(p.id)
                    }}
                    className={cn("row-radio", selected && "checked")}
                  >
                    {selected && <span />}
                  </button>
                )}
              </TableCell>
              <TableCell>
                <div className="flex items-center gap-2.5">
                  <div className="node-icon">
                    <Server className="size-4" />
                  </div>
                  <div className="min-w-0">
                    <div className="node-name font-medium truncate" title={`${p.name}\n${p.address}:${p.port}`}>
                      {p.name}
                    </div>
                    <small className="compact-address truncate font-mono text-xs text-muted-foreground">
                      {p.address}:{p.port}
                    </small>
                    <small className="node-meta text-muted-foreground text-xs">
                      {p.country_code ? `${p.country_code} · ${groupName}` : groupName}
                      {active && statusVerified && <span className="active-note"> · 使用中</span>}
                    </small>
                  </div>
                </div>
              </TableCell>
              <TableCell>
                <Badge variant="secondary" className="font-medium">
                  {p.protocol.toUpperCase()}
                  {requiresXray ? " · XHTTP" : hopPorts.length > 0 ? " · 跳端口" : ""}
                </Badge>
              </TableCell>
              <TableCell
                className="server-address max-w-44 truncate font-mono text-xs text-muted-foreground"
                title={
                  hopPorts.length > 0
                    ? `${p.address}:${p.port}（跳跃端口：${hopPorts.join(", ")}）`
                    : `${p.address}:${p.port}`
                }
              >
                {p.address}:{p.port}
              </TableCell>
              <TableCell>
                <div className="min-w-0">
                  <span title={checked?.error} className={cn("latency-pill tabular-nums", pillClass)}>
                    {busy ? "测试中…" : fail ? (checked?.error?.includes("超时") ? "超时" : "失败") : latency(value)}
                  </span>
                  {fail && (
                    <div title={checked?.error} className="max-w-48 truncate text-xs text-destructive mt-0.5">
                      {checked?.error}
                    </div>
                  )}
                  {requiresXray && !busy && checked?.error?.includes("安装官方 Xray") && (
                    <Button
                      variant="link"
                      size="sm"
                      className="h-auto p-0 text-xs"
                      disabled={pending}
                      onClick={(e) => {
                        e.stopPropagation()
                        onInstallXray()
                      }}
                    >
                      安装 Xray
                    </Button>
                  )}
                </div>
              </TableCell>
              <TableCell className="text-right">
                <div className="flex gap-1 justify-end items-center">
                  <Button
                    size="xs"
                    variant={active ? "secondary" : "outline"}
                    title={active ? "断开此节点" : status.running ? "切换到此节点" : "连接此节点"}
                    disabled={pending || !statusVerified || (status.core_external && !active)}
                    onClick={(e) => {
                      e.stopPropagation()
                      onConnectOrSwitch(p)
                    }}
                  >
                    <Power />
                    {active ? "断开" : status.running ? "切换" : "连接"}
                  </Button>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    title="单独测速"
                    aria-label={`测速 ${p.name}`}
                    disabled={isPinging}
                    onClick={(e) => {
                      e.stopPropagation()
                      onTestNodes([p.id])
                    }}
                  >
                    <Gauge />
                  </Button>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild onClick={(e) => e.stopPropagation()}>
                      <Button size="icon-sm" variant="ghost" title="更多操作">
                        <Ellipsis />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem disabled={pending} onSelect={() => onEdit(p)}>
                        <Pencil /> 编辑参数
                      </DropdownMenuItem>
                      <DropdownMenuItem disabled={isPinging} onSelect={() => onTestNodes([p.id])}>
                        <Gauge /> 延迟测速
                      </DropdownMenuItem>
                      {(shareURI || isSummary(p, "has_raw_uri")) && (
                        <DropdownMenuItem onSelect={() => onCopyShareURI(p, shareURI)}>
                          <Copy /> 复制分享链接
                        </DropdownMenuItem>
                      )}
                      <DropdownMenuItem
                        disabled={pending || active}
                        variant="destructive"
                        onSelect={() => onDelete(p)}
                      >
                        <Trash2 /> 删除节点
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </div>
              </TableCell>
            </TableRow>
          )
        })}
      </TableBody>
    </Table>
  )
}

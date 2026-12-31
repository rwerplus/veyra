import { useState } from "react"
import { ShieldCheck } from "lucide-react"
import { invoke, type Snapshot } from "@/bridge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import type { RunAction } from "@/pages/nodes/node-tests"

type Request = { action: "enable" | "preselect" | "connect"; id: number }

export function useTUNRestart(snapshot: Snapshot, run: RunAction, pending: boolean) {
  const [request, ask] = useState<Request | null>(null)
  const s = snapshot.status
  const preselect = request?.action === "preselect"
  const live = request?.action === "enable"
  const target = snapshot.profiles.find(p => p.id === request?.id)
  const available = snapshot.status_verified && s.windows_tun_access === "standard" &&
    !s.core_external && !s.tun_enabled && (!s.tun_state || s.tun_state === "off") &&
    !snapshot.settings.allow_lan && !s.allow_lan
  const valid = available && (live
    ? s.running && s.active_profile_id === request?.id && !s.xray_tun_block
    : !s.running && (preselect ? !s.tun_on_connect : s.tun_on_connect && !!target))

  const beforeConnect = (id: number) => {
    if (!available || s.running || !s.tun_on_connect || !id) return false
    ask({ action: "connect", id })
    return true
  }
  const dialog = request && (
    <Dialog open onOpenChange={open => { if (!open) ask(null) }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>以管理员身份重启 Velora 后台？</DialogTitle>
          <DialogDescription>
            仅网络后台申请管理员权限，窗口保持普通权限。
            {preselect ? "重启后只预选 TUN，连接节点时生效。也可以先保存选择，连接时再授权。"
              : live ? <>重启会短暂中断网络，随后将重连「{s.active_name}」并启用 TUN。</>
              : <>重启后将连接「{target?.name}」并启用已预选的 TUN。</>}
            TUN 会接管系统路由和 DNS。请先关闭其他软件的 TUN。
          </DialogDescription>
        </DialogHeader>
        <p className="text-sm text-muted-foreground" role="status">
          {valid ? "Windows 将请求授权。取消授权会保留当前连接和设置。" : "连接状态已变化，请关闭弹窗后重试。"}
        </p>
        <DialogFooter>
          <Button variant="outline" onClick={() => ask(null)}>取消</Button>
          {preselect && <Button variant="secondary" disabled={pending || !valid} onClick={() => {
            ask(null)
            void run("预选 TUN", () => invoke("SetProxyMode", { tun_on_connect: true }))
          }}>仅预选</Button>}
          <Button disabled={pending || !valid} onClick={() => {
            ask(null)
            void run("正在请求管理员权限", () => invoke("RestartForTUN", request.action, request.id))
          }}><ShieldCheck />以管理员身份重启</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
  return { ask, beforeConnect, dialog }
}

import { useState } from "react"
import { invoke } from "@/bridge"
import { Button } from "@/components/ui/button"
import { Switch } from "@/components/ui/switch"
import { useConfirm } from "../management-confirm"
import { Box, type Act } from "./shared"

type App = { name: string; family: string; allowed: boolean }
type Status = { admin: boolean; can_prompt?: boolean; apps: App[] }

export function WindowsLoopback({ action }: { action: Act }) {
  const [status, setStatus] = useState<Status>()
  const confirm = useConfirm()
  const refresh = async () => {
    const current = await action.run(() => invoke<Status>("WindowsLoopbackStatus"), "", false)
    setStatus(current)
  }
  const change = async (app: App, allow: boolean) => {
    const message = allow
      ? `允许「${app.name}」访问本机网络服务？此 Windows 权限也适用于其他本机服务，退出 Velora 后仍生效。可以在这里撤销。`
      : `撤销「${app.name}」的本机回环权限？这可能影响它使用其他本机代理或服务。`
    if (!(await confirm(message))) return
    const result = await action.run(
      () => invoke<Status>("SetWindowsLoopback", app.family, allow),
      `已${allow ? "允许" : "撤销"}「${app.name}」的回环访问，请重新打开该应用`,
      false,
    )
    setStatus(result)
  }

  return (
    <Box title="微软应用回环访问" extra={
      <Button variant="outline" size="sm" disabled={action.busy} onClick={refresh}>
        {status ? "刷新权限" : "查看应用"}
      </Button>
    }>
      <p className="text-xs leading-relaxed text-muted-foreground">
        微软商店等应用无法联网时，建议只开启 TUN。使用系统代理时，如果应用无法连接本机代理，可单独允许它访问本机服务。
      </p>
      {status && <>
        {!status.admin && <p className="text-xs">修改单个应用时，Windows 会请求授权。请核对系统工具 CheckNetIsolation。</p>}
        {status.apps.length === 0 && <p className="text-xs">当前用户没有已注册的受支持应用。</p>}
        <div className="grid gap-x-5 md:grid-cols-2">
          {status.apps.map(app => (
            <div key={app.family} className="flex items-center justify-between gap-3 border-t py-2">
              <span className="min-w-0 text-sm" title={app.family}>{app.name}</span>
              <Switch aria-label={`允许${app.name}访问本机服务`} checked={app.allowed}
                disabled={action.busy || (!status.admin && !status.can_prompt)} onCheckedChange={allow => void change(app, allow)} />
            </div>
          ))}
        </div>
      </>}
    </Box>
  )
}

import { useEffect, useState } from "react"
import { RefreshCw, ShieldCheck } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { invoke } from "@/bridge"
import { bytes } from "@/lib/format"
import { type JSONRecord, Toggle, JsonForm } from "../management-form"
import {
  type PageProps, list, str, num, rec, time, useAction, Notice, Header, Box,
} from "./shared"

export default function Backups({ snapshot, refresh }: PageProps) {
  const s = rec(snapshot)
  const a = useAction(refresh)
  const [data, setData] = useState<JSONRecord>({})
  const [createPass, setCreatePass] = useState("")
  const [confirm, setConfirm] = useState("")
  const [restorePass, setRestorePass] = useState("")
  const [selected, setSelected] = useState("")
  const [preview, setPreview] = useState<JSONRecord | null>(null)
  const [ack, setAck] = useState(false)
  const load = () => void a.run(async () => setData(rec(await invoke("ListBackups"))), "", false)
  useEffect(() => {
    load()
  }, [])
  return (
    <>
      <Header
        title="本地备份"
        subtitle="采用独立口令加密备份全部节点凭据、订阅与路由策略"
        extra={
          <Button variant="outline" size="sm" onClick={load}>
            <RefreshCw />
            刷新列表
          </Button>
        }
      />
      <Notice a={a} />
      <Box title="创建加密备份" description="请设置至少 12 个字符的独立加密口令并妥善保管">
        <div className="grid gap-3 md:grid-cols-2">
          <Input
            type="password"
            autoComplete="new-password"
            value={createPass}
            onChange={(e) => setCreatePass(e.target.value)}
            placeholder="输入备份加密密码（至少 12 位）"
          />
          <Input
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            placeholder="再次确认备份密码"
          />
        </div>
        {createPass.length > 0 && createPass.length < 12 && (
          <p className="text-xs text-destructive">密码至少需要 12 个字符</p>
        )}
        {confirm.length > 0 && createPass !== confirm && (
          <p className="text-xs text-destructive">两次输入的密码不一致</p>
        )}
        <div>
          <Button
            disabled={a.busy || createPass.length < 12 || createPass !== confirm}
            onClick={() =>
              void a.run(
                async () => {
                  await invoke("CreateBackup", createPass)
                  setCreatePass("")
                  setConfirm("")
                  setData(rec(await invoke("ListBackups")))
                },
                "本地加密备份已创建",
                false
              )
            }
          >
            <ShieldCheck />
            创建加密备份
          </Button>
        </div>
      </Box>

      <Box title="历史备份归档" description={str(data.directory) || "本地备份目录"}>
        {list(data.items).length > 0 ? (
          <div className="divide-y">
            {list(data.items).map((b) => (
              <div key={str(b.name)} className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0">
                <div className="flex-1 min-w-0 break-all text-sm font-medium">
                  {str(b.name)}
                  <div className="text-xs font-normal text-muted-foreground mt-0.5">
                    {time(b.modified)} · {bytes(num(b.size))}
                  </div>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setSelected(str(b.name))
                    setPreview(null)
                    setRestorePass("")
                    setAck(false)
                  }}
                >
                  预览与恢复
                </Button>
              </div>
            ))}
          </div>
        ) : (
          <p className="text-sm text-muted-foreground py-4">暂无本地备份记录。</p>
        )}
      </Box>

      {selected && (
        <Box
          title={`恢复备份 · ${selected}`}
          extra={
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                setSelected("")
                setRestorePass("")
                setPreview(null)
              }}
            >
              取消
            </Button>
          }
        >
          <div className="flex gap-2 max-w-md">
            <Input
              type="password"
              value={restorePass}
              autoComplete="off"
              placeholder="输入该备份的解密密码"
              onChange={(e) => {
                setRestorePass(e.target.value)
                setPreview(null)
                setAck(false)
              }}
            />
            <Button
              disabled={a.busy || !restorePass}
              onClick={() =>
                void a.run(
                  async () => {
                    setPreview(rec(await invoke("PreviewBackup", { name: selected, passphrase: restorePass })))
                    setAck(false)
                  },
                  "",
                  false
                )
              }
            >
              解密预览
            </Button>
          </div>
          {preview && (
            <div className="space-y-3">
              <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                {["current", "backup"].map((k) => (
                  <Box key={k} title={k === "current" ? "当前本地状态" : "备份文件内容"}>
                    <JsonForm readonly value={rec(preview[k])} onChange={() => {}} />
                  </Box>
                ))}
              </div>
              {!preview.stopped ? (
                <Button
                  variant="outline"
                  disabled={a.busy}
                  onClick={() =>
                    void a.run(
                      async () => {
                        await invoke("StopCore")
                        setPreview(null)
                      },
                      "已停止核心，请重新点击解密预览后执行恢复"
                    )
                  }
                >
                  先停止代理核心
                </Button>
              ) : (
                <div className="flex gap-2.5 items-center text-sm">
                  <Toggle value={ack} onChange={setAck} />
                  <span>确认替换当前本地数据（系统将自动创建一份加密回滚备份）</span>
                </div>
              )}
              <Button
                disabled={a.busy || !ack || !preview.stopped || !!rec(s.status).running}
                onClick={() =>
                  void a.run(async () => {
                    const r = rec(
                      await invoke("RestoreBackup", {
                        name: selected,
                        passphrase: restorePass,
                        backup_digest: preview.backup_digest,
                        state_digest: preview.state_digest,
                      })
                    )
                    setSelected("")
                    setPreview(null)
                    setRestorePass("")
                    a.setMessage("备份已恢复，自动回滚归档：" + str(r.rollback_name))
                  })
                }
              >
                执行恢复
              </Button>
            </div>
          )}
        </Box>
      )}
    </>
  )
}


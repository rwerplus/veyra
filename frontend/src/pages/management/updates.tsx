import { useEffect, useState } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { invoke, subscribe } from "@/bridge"
import { type JSONRecord, Choice } from "../management-form"
import {
  type PageProps, str, num, rec, useAction, Notice, Header, Box,
} from "./shared"

export default function Updates({ snapshot, refresh }: PageProps) {
  const a = useAction(refresh)
  const [channel, setChannel] = useState("stable")
  const [status, setStatus] = useState<JSONRecord>({})
  const [download, setDownload] = useState<JSONRecord>({})
  const [progress, setProgress] = useState<JSONRecord>({})
  useEffect(() => subscribe("veyra:update-progress", (v) => setProgress(rec(v))), [])
  const latest = rec(status.latest)
  const currentVersion = str(status.current_version) || str(snapshot.app_version)
  return (
    <>
      <Header
        title="客户端更新"
        subtitle="从官方 GitHub Releases 检查经过哈希校验的桌面端安装包"
        extra={
          currentVersion ? (
            <Badge variant="outline">当前版本：{currentVersion}</Badge>
          ) : undefined
        }
      />
      <Notice a={a} />
      <Box title="更新通道检查">
        <div className="flex flex-wrap items-center gap-2.5 max-w-md">
          <div className="flex-1 min-w-40">
            <Choice
              value={channel}
              options={[
                { value: "stable", label: "稳定版通道 (Stable)" },
                { value: "test", label: "测试预览通道 (Pre-release)" },
              ]}
              onChange={(v) => {
                setChannel(v)
                setStatus({})
                setDownload({})
                setProgress({})
              }}
            />
          </div>
          <Button
            disabled={a.busy}
            onClick={() => void a.run(async () => setStatus(rec(await invoke("CheckAppUpdate", channel))), "", false)}
          >
            检查更新
          </Button>
        </div>
        {(!!currentVersion || !!status.current_version) && (
          <div className="flex flex-wrap items-center gap-2 rounded-lg border bg-muted/25 px-3.5 py-2.5 text-sm">
            <span className="text-muted-foreground">当前版本：</span>
            <Badge variant="outline">{currentVersion}</Badge>
            <span>{str(status.reason) || "尚未检查远程更新"}</span>
            {!!str(latest.version) && <Badge variant="secondary">最新：{str(latest.version)}</Badge>}
          </div>
        )}
        {a.busy && !!progress.phase && (
          <div className="space-y-1 text-xs text-muted-foreground">
            <progress max={100} value={num(progress.percent)} className="w-full" />
            <div>
              {str(progress.phase)} · {str(progress.percent)}%
            </div>
          </div>
        )}
        {!!status.update_available && (
          <div>
            <Button
              disabled={a.busy}
              onClick={() =>
                void a.run(
                  async () => setDownload(rec(await invoke("DownloadAppUpdate", channel, latest.version))),
                  "安装包下载并校验完成，请手动安装替换",
                  false
                )
              }
            >
              下载更新安装包
            </Button>
          </div>
        )}
      </Box>
      {!!download.path && (
        <Box title="安装包已就绪">
          <p className="break-all font-mono text-xs bg-muted/30 p-2.5 rounded-md">{str(download.path)}</p>
          <p className="text-sm text-muted-foreground">{str(download.install_instructions)}</p>
          <Button
            variant="outline"
            size="sm"
            disabled={a.busy}
            onClick={() =>
              void a.run(
                async () => {
                  const d = rec(await invoke("ResolveAppUpdate", rec(download.release).version))
                  a.setMessage(str(d.path))
                },
                "",
                false
              )
            }
          >
            核实安装包路径
          </Button>
        </Box>
      )}
    </>
  )
}


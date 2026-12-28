import { useMemo, useState } from "react"
import { RefreshCw, Search, ArrowDown, ArrowUp, X, Copy } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { invoke } from "@/bridge"
import { cn } from "@/lib/utils"
import { Choice } from "../management-form"
import {
  type PageProps, list, str, rec, time, useAction, Notice, Header, Box,
} from "./shared"

export default function Logs({ snapshot, refresh }: PageProps) {
  const s = rec(snapshot)
  const a = useAction(refresh)
  const [q, setQ] = useState("")
  const [level, setLevel] = useState("")
  const [newestFirst, setNewestFirst] = useState(true)
  const allLogs = list(s.logs)
  const errorCount = useMemo(() => allLogs.filter((l) => l.level === "error").length, [allLogs])
  const warnCount = useMemo(() => allLogs.filter((l) => l.level === "warn").length, [allLogs])
  const logs = useMemo(() => {
    const kw = q.trim().toLowerCase()
    const filtered = allLogs.filter(
      (l) => (!level || l.level === level) && (!kw || [l.message, l.source].join(" ").toLowerCase().includes(kw))
    )
    return newestFirst ? [...filtered].reverse() : filtered
  }, [allLogs, level, q, newestFirst])

  const copyLogs = () => {
    if (!logs.length) return
    const text = logs
      .map((l) => `${time(l.timestamp)} [${str(l.level).toUpperCase()}] [${str(l.source)}] ${str(l.message)}`)
      .join("\n")
    void a.run(() => invoke("CopyText", text), `已复制 ${logs.length} 条日志`, false)
  }

  return (
    <>
      <Header
        title="运行日志"
        subtitle="实时记录守护进程、连接校验、订阅同步与内核状态事件"
        extra={
          <div className="relative w-60">
            <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
            <Input
              className={cn("pl-9", q && "pr-8")}
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder="搜索日志关键字…"
            />
            {q && (
              <button
                type="button"
                aria-label="清除搜索"
                onClick={() => setQ("")}
                className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
              >
                <X className="size-3.5" />
              </button>
            )}
          </div>
        }
      />
      <div className="flex flex-wrap items-center gap-2">
        <div className="w-36">
          <Choice
            value={level}
            options={[
              { value: "", label: "全部级别" },
              { value: "info", label: "INFO 信息" },
              { value: "warn", label: "WARN 警告" },
              { value: "error", label: "ERROR 错误" },
              { value: "debug", label: "DEBUG 调试" },
            ]}
            onChange={setLevel}
          />
        </div>
        {errorCount > 0 && (
          <button
            type="button"
            onClick={() => setLevel(level === "error" ? "" : "error")}
            className="focus-visible:outline-2 focus-visible:outline-offset-2 rounded-full"
          >
            <Badge variant={level === "error" ? "destructive" : "outline"} className="text-destructive border-destructive/40">
              错误 {errorCount}
            </Badge>
          </button>
        )}
        {warnCount > 0 && (
          <button
            type="button"
            onClick={() => setLevel(level === "warn" ? "" : "warn")}
            className="focus-visible:outline-2 focus-visible:outline-offset-2 rounded-full"
          >
            <Badge variant={level === "warn" ? "secondary" : "outline"}>
              警告 {warnCount}
            </Badge>
          </button>
        )}
        <Button
          variant="outline"
          size="sm"
          aria-pressed={newestFirst}
          onClick={() => setNewestFirst((v) => !v)}
        >
          {newestFirst ? <ArrowDown /> : <ArrowUp />}
          {newestFirst ? "最新在前" : "时间正序"}
        </Button>
        <Button variant="outline" size="sm" disabled={!logs.length || a.busy} onClick={copyLogs}>
          <Copy />
          复制日志
        </Button>
        <Button variant="outline" size="sm" disabled={a.busy} onClick={() => void a.run(() => invoke("RefreshRecentLogs"))}>
          <RefreshCw />
          刷新
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={a.busy}
          onClick={() => void a.run(() => invoke("ClearLocalLogs"), "已清空当前日志显示")}
        >
          清空显示
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={a.busy}
          onClick={() =>
            void a.run(
              async () => {
                const r = await invoke<unknown>("ExportDiagnostics")
                a.setMessage(typeof r === "string" ? r : "已导出脱敏诊断报告：" + str(rec(r).path))
              },
              "",
              false
            )
          }
        >
          导出诊断报告
        </Button>
      </div>
      <Notice a={a} />
      <Box className="p-0 overflow-hidden">
        <div className="max-h-[62vh] overflow-auto divide-y font-mono text-xs">
          {logs.map((l, i) => (
            <div key={`${l.timestamp}-${l.source}-${i}`} className="flex items-start gap-2.5 px-4 py-2 hover:bg-muted/25">
              <span className="shrink-0 text-muted-foreground tabular-nums">{time(l.timestamp)}</span>
              <Badge
                variant={l.level === "error" ? "destructive" : l.level === "warn" ? "secondary" : "outline"}
                className="uppercase text-[10px] px-1.5 py-0 shrink-0"
              >
                {str(l.level)}
              </Badge>
              <span className="shrink-0 text-primary font-medium">[{str(l.source)}]</span>
              <span className="break-all text-foreground">{str(l.message)}</span>
            </div>
          ))}
          {!logs.length && (
            <div className="py-12 text-center font-sans text-sm text-muted-foreground">暂无符合条件的运行日志</div>
          )}
        </div>
      </Box>
    </>
  )
}


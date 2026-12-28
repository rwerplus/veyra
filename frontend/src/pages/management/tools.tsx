import { useState } from "react"
import { Copy, FileDown } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { invoke } from "@/bridge"
import { ClientBenchmark } from "./client-benchmark"
import {
  type PageProps, list, str, num, rec, errorText, useAction, Notice, Header, Box,
} from "./shared"

export default function Tools({ snapshot, refresh }: PageProps) {
  const s = rec(snapshot)
  const status = rec(s.status)
  const running = snapshot.status_verified === true && status.running === true
  const a = useAction(refresh)
  const [comparing, setComparing] = useState(false)
  const serviceRows = list(s.service_results)
  const warpRows = list(s.warp_results)

  const okServices = serviceRows.filter((r) => r.status === "ok")
  const serviceAvgMs = okServices.length
    ? Math.round(okServices.reduce((sum, r) => sum + Math.max(0, num(r.latency_ms)), 0) / okServices.length)
    : 0
  const reachableWarp = warpRows.filter((r) => r.reachable === true)
  const fastestWarp = reachableWarp
    .filter((r) => num(r.latency_ms) > 0)
    .sort((x, y) => num(x.latency_ms) - num(y.latency_ms))[0]

  const runAll = () =>
    void a.run(async () => {
      const done: string[] = []
      const errs: string[] = []
      try {
        await invoke("ScanWARP")
        done.push("WARP 端点扫描")
      } catch (e) {
        errs.push("WARP 扫描失败：" + errorText(e))
      }
      if (running) {
        try {
          await invoke("CheckServices")
          done.push("服务连通性检测")
        } catch (e) {
          errs.push("服务检测失败：" + errorText(e))
        }
      }
      if (!done.length && errs.length) throw Error(errs.join("；"))
      const suffix = !running ? "（代理核心未运行，已跳过服务连通性检测）" : ""
      a.setMessage(`已完成：${done.join("、")}${suffix}${errs.length ? `；${errs.join("；")}` : ""}`)
    })

  return (
    <>
      <Header
        title="诊断工具"
        subtitle="通过当前生效的代理链路测试主流国际服务可达性与 Cloudflare WARP 端点延迟"
        extra={
          <>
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
              <FileDown />
              导出诊断报告
            </Button>
            <Button size="sm" disabled={a.busy || comparing} onClick={runAll}>
              一键综合体检
            </Button>
          </>
        }
      />
      <Notice a={a} />
      <ClientBenchmark snapshot={snapshot} busy={a.busy} onRunning={setComparing} />
      <div className="grid grid-cols-1 xl:grid-cols-2 gap-3.5 items-start">
        <Box
          title="常用服务连通性探测"
          description="检验当前节点访问海外开发、AI 及流媒体服务的实际响应状态"
          extra={
            <Button
              size="sm"
              disabled={!running || a.busy || comparing}
              onClick={() => void a.run(() => invoke("CheckServices"), "服务可达性检测完成")}
            >
              开始检测
            </Button>
          }
        >
          {!running && (
            <p className="rounded-md border bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
              代理核心未运行，请先在「连接工作台」连接节点后再执行代理链路检测。
            </p>
          )}
          {serviceRows.length > 0 && (
            <div className="flex flex-wrap items-center gap-2 rounded-md bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
              <span>
                可达 <strong className="text-foreground tabular-nums">{okServices.length} / {serviceRows.length}</strong>
              </span>
              {serviceAvgMs > 0 && (
                <>
                  <span>·</span>
                  <span>
                    平均延迟 <strong className="text-foreground tabular-nums">{serviceAvgMs} ms</strong>
                  </span>
                </>
              )}
            </div>
          )}
          {serviceRows.length > 0 ? (
            <div className="divide-y">
              {serviceRows.map((r) => (
                <div className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0" key={str(r.name)}>
                  <div className="flex-1 min-w-0">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="text-sm font-medium">{str(r.name)}</span>
                      {str(r.category) && (
                        <Badge variant="outline" className="text-[10px] px-1.5 py-0 font-normal">
                          {str(r.category)}
                        </Badge>
                      )}
                    </div>
                    <div className="text-xs text-muted-foreground break-all mt-0.5">{str(r.detail)}</div>
                  </div>
                  <Badge
                    variant={
                      r.status === "ok" ? "secondary" : r.status === "blocked" ? "destructive" : "outline"
                    }
                  >
                    {r.status === "ok" ? "正常可达" : r.status === "blocked" ? "受限 / 拦截" : "连接失败"}
                  </Badge>
                  <span className="text-xs font-medium tabular-nums w-16 text-right">
                    {num(r.latency_ms) > 0 ? str(r.latency_ms) + " ms" : "—"}
                  </span>
                </div>
              ))}
            </div>
          ) : (
            <p className="text-sm text-muted-foreground py-4">
              {running ? "点击右上角「开始检测」探测当前链路可达性。" : "连接节点后即可开始探测。"}
            </p>
          )}
        </Box>

        <Box
          title="Cloudflare WARP 优选端点扫描"
          description="测试本机直连各 WARP Anycast 端点的 TCP 端口连通延迟"
          extra={
            <Button
              size="sm"
              variant="outline"
              disabled={a.busy || comparing}
              onClick={() => void a.run(() => invoke("ScanWARP"), "端点扫描完成")}
            >
              开始扫描
            </Button>
          }
        >
          {warpRows.length > 0 && (
            <div className="flex flex-wrap items-center gap-2 rounded-md bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
              <span>
                可达 <strong className="text-foreground tabular-nums">{reachableWarp.length} / {warpRows.length}</strong>
              </span>
              {fastestWarp && (
                <>
                  <span>·</span>
                  <span>
                    最快端点 <strong className="text-foreground font-mono">{str(fastestWarp.endpoint)}</strong>{" "}
                    ({num(fastestWarp.latency_ms)} ms)
                  </span>
                </>
              )}
            </div>
          )}
          {warpRows.length > 0 ? (
            <div className="divide-y">
              {warpRows.map((r) => (
                <div className="flex gap-2.5 items-center py-2.5 first:pt-0 last:pb-0" key={str(r.endpoint)}>
                  <div className="flex-1 font-mono text-xs break-all">
                    {str(r.endpoint)}
                    {str(r.error) && <div className="font-sans text-xs text-destructive mt-0.5">{str(r.error)}</div>}
                  </div>
                  <Badge variant={r.reachable ? "secondary" : "outline"}>{r.reachable ? "可达" : "不可达"}</Badge>
                  <span className="text-xs font-medium tabular-nums w-14 text-right">
                    {num(r.latency_ms) > 0 ? str(r.latency_ms) + " ms" : "—"}
                  </span>
                  {r.reachable && (
                    <Button
                      size="xs"
                      variant="ghost"
                      disabled={a.busy}
                      aria-label={`复制端点 ${str(r.endpoint)}`}
                      onClick={() =>
                        void a.run(
                          () => invoke("CopyText", str(r.endpoint)),
                          `已复制端点 ${str(r.endpoint)}`,
                          false
                        )
                      }
                    >
                      <Copy className="size-3" />
                      复制
                    </Button>
                  )}
                </div>
              ))}
            </div>
          ) : (
            <p className="text-sm text-muted-foreground py-4">暂无扫描结果。</p>
          )}
        </Box>
      </div>
    </>
  )
}


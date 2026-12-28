import { useEffect, useRef, useState } from "react"
import { BarChart3, LoaderCircle } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { invoke, subscribe, type Snapshot } from "@/bridge"
import { Box, errorText } from "./shared"

type Row = { name: string; success: number; first_ms: number; p95_ms: number; mbps: number }

export function ClientBenchmark({ snapshot, busy, onRunning }: { snapshot: Snapshot; busy: boolean; onRunning: (v: boolean) => void }) {
  const s = snapshot.status
  const [ports, setPorts] = useState(["", ""])
  const [rows, setRows] = useState<Row[]>([])
  const [error, setError] = useState("")
  const [percent, setPercent] = useState<number | null>(null)
  const ownsTest = useRef(false)
  const running = percent !== null
  const entries = ports.map((p) => p.trim())
  const values = entries.map(Number)
  const filled = values.filter((v) => v !== 0)
  const reason = !snapshot.status_verified || !s.running || s.core_external || !s.active_profile_id
    ? "请先用内置内核连接节点。"
    : s.tun_enabled || (s.tun_state && s.tun_state !== "off")
      ? "请先关闭 TUN，避免多个客户端互相接管流量。"
      : entries.some((v) => v && (!/^\d{1,5}$/.test(v) || Number(v) < 1 || Number(v) > 65535))
        ? "端口应为 1 至 65535 的整数。"
        : !filled.length ? "至少填写一个对比端口，留空的客户端不参与。"
          : new Set([s.mixed_port, ...filled]).size !== filled.length + 1 ? "客户端端口不能重复。" : ""

  useEffect(() => {
    const off = subscribe("veyra:benchmark", (n) => {
      if (ownsTest.current && typeof n === "number") setPercent(n)
    })
    return () => {
      off()
      if (ownsTest.current) void invoke("CancelComparison").catch(() => {})
    }
  }, [])
  useEffect(() => { setRows([]); setError("") }, [ports, s.active_profile_id, s.active_routing_id, s.started_at, s.tun_enabled, s.mixed_port, s.running])

  const run = async () => {
    if (busy || reason || ownsTest.current) return
    ownsTest.current = true
    onRunning(true)
    setError("")
    setRows([])
    setPercent(0)
    try {
      setRows(await invoke<Row[]>("CompareClients", ...values))
    } catch (e) {
      setError(errorText(e))
    } finally {
      ownsTest.current = false
      onRunning(false)
      setPercent(null)
    }
  }
  return (
    <Box
      title="客户端性能对比"
      description="各客户端选择同一节点和分流模式，关闭所有 TUN，然后填写本机 HTTP 或混合端口。"
      extra={running
        ? <Button variant="outline" size="sm" onClick={() => void invoke("CancelComparison").catch((e) => setError(errorText(e)))}>停止对比</Button>
        : <Button size="sm" disabled={!!reason || busy} onClick={() => void run()}><BarChart3 />开始对比</Button>}
    >
      <div className="grid grid-cols-3 gap-3">
        <label className="space-y-1 text-xs font-medium">Velora<Input aria-label="Velora 端口" value={s.mixed_port || ""} disabled /></label>
        {["Throne", "Clash Verge Rev"].map((name, i) =>
          <label key={name} className="space-y-1 text-xs font-medium">{name}
            <Input disabled={running} inputMode="numeric" aria-label={name + " 端口"} value={ports[i]}
              placeholder="可选" maxLength={5}
              onChange={(e) => setPorts(ports.map((v,j) => j === i ? e.target.value : v))} />
          </label>
        )}
      </div>
      <p className="text-xs text-muted-foreground">
        通过 Cloudflare 核对出口和机房，轮流下载 5 轮，每个客户端约 5 MiB。离开此页会停止测试。
        {reason}
      </p>
      {running && <div role="status" className="flex items-center gap-2 text-xs">
        <LoaderCircle className="size-4 animate-spin" />
        <progress className="h-2 flex-1 accent-foreground" value={percent} max={100} />
        <span>{percent}%</span>
      </div>}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {!!rows.length && <>
        <div className="overflow-x-auto">
          <table className="w-full text-xs tabular-nums text-right">
            <thead className="text-muted-foreground">
              <tr><th className="text-left">客户端</th><th>成功次数</th><th>首字节中位数</th><th>首字节 P95</th><th>下载中位数</th></tr>
            </thead>
            <tbody>{rows.map((r) => <tr className="border-t" key={r.name}>
              <td className="py-2 text-left font-medium">{r.name}</td><td>{r.success}/5</td>
              <td>{r.success ? r.first_ms + " ms" : "—"}</td>
              <td>{r.success ? r.p95_ms + " ms" : "—"}</td>
              <td>{r.success ? r.mbps + " Mbps" : "—"}</td>
            </tr>)}</tbody>
          </table>
        </div>
        <p className="text-xs text-muted-foreground">仅统计成功样本。首字节越短越好，下载速度包含连接耗时。短文件结果不代表带宽上限。</p>
      </>}
    </Box>
  )
}

import { useRef, useState } from "react"
import { ArrowDown, ArrowUp, Globe2 } from "lucide-react"
import { invoke, type PingResult, type Profile, type Snapshot } from "@/bridge"
import { bytes, rate } from "@/lib/format"

export type RunAction = (name: string, task: () => Promise<unknown>) => Promise<boolean>

export const rawURIOf = (p: Profile) => {
  try {
    const uri = JSON.parse(p.config_json || "{}").raw_uri
    return typeof uri === "string" && uri.trim() ? uri.trim() : ""
  } catch {
    return ""
  }
}

export const serverPortsOf = (p: Profile): string[] => {
  if (!["hy2", "hysteria2"].includes(p.protocol.toLowerCase())) return []
  try {
    const sp = JSON.parse(p.config_json || "{}").server_ports
    return Array.isArray(sp) ? sp.filter((v): v is string => typeof v === "string" && !!v.trim()) : []
  } catch {
    return []
  }
}

export const needsXray = (p: Profile) => {
  try {
    return ["xhttp", "splithttp"].includes(String(JSON.parse(p.config_json || "{}").network || "").toLowerCase())
  } catch {
    return false
  }
}

export function TrafficChart({ snapshot }: { snapshot: Snapshot }) {
  const s = snapshot.status
  const dl = snapshot.download_series
  const ul = snapshot.upload_series
  const max = Math.max(1, ...dl, ...ul)
  const line = (values: number[]) =>
    values.map((v, i) => `${i * (420 / Math.max(1, values.length - 1))},${66 - (Math.max(0, v) / max) * 56}`).join(" ")
  return (
    <section className="traffic-strip surface">
      <div className="traffic-metric">
        <span className="metric-label">
          <ArrowDown /> 下行速率
        </span>
        <strong>{s.core_stats_available ? rate(s.download_rate_bps) : "—"}</strong>
        <small>{s.core_stats_available ? `累计 ${bytes(s.download_bytes)}` : "统计不可用"}</small>
      </div>
      <div className="traffic-metric">
        <span className="metric-label upload">
          <ArrowUp /> 上行速率
        </span>
        <strong>{s.core_stats_available ? rate(s.upload_rate_bps) : "—"}</strong>
        <small>{s.core_stats_available ? `累计 ${bytes(s.upload_bytes)}` : "统计不可用"}</small>
      </div>
      <div className="traffic-metric">
        <span className="metric-label">
          <Globe2 /> 活跃连接
        </span>
        <strong>{s.running && s.core_connection_available ? s.active_conns : 0}</strong>
        <small>本地混合端口 {s.mixed_port || snapshot.settings.mixed_port}</small>
      </div>
      <div className="spark">
        <div className="flex justify-between gap-2 items-center text-xs text-muted-foreground">
          <span>实时吞吐趋势</span>
          <span>{s.running ? "实时采样" : "待机"}</span>
        </div>
        <svg role="img" aria-label="实际实时上传与下载流量" viewBox="0 0 420 72" preserveAspectRatio="none">
          <path d="M0 18H420 M0 42H420 M0 66H420" stroke="var(--border)" strokeDasharray="2 5" fill="none" />
          {s.core_stats_available && dl.length > 0 && (
            <>
              <polygon points={`0,66 ${line(dl)} 420,66`} fill="var(--brand)" opacity=".1" />
              <polyline
                points={line(dl)}
                stroke="var(--brand)"
                strokeWidth="1.75"
                vectorEffect="non-scaling-stroke"
                fill="none"
              />
              <polyline
                points={line(ul)}
                stroke="var(--upload)"
                strokeWidth="1.5"
                vectorEffect="non-scaling-stroke"
                fill="none"
              />
            </>
          )}
        </svg>
      </div>
    </section>
  )
}

// Keep one live batch and its results while the user navigates between pages.
export function useNodeTests(snapshot: Snapshot | null, refresh: () => Promise<void>) {
  const [checks, setChecks] = useState<Record<number, PingResult | undefined>>({})
  const [checking, setChecking] = useState<number[]>([])
  const [testProgress, setTestProgress] = useState<{ done: number; total: number; passed: number; mode: string } | null>(null)
  const pingInFlight = useRef(false)

  // Latency testing runs concurrently in the background without locking
  // connection switching, system proxy, or navigation!
  const testNodes = (ids: number[]) => {
    if (!snapshot || pingInFlight.current || !ids.length) return
    pingInFlight.current = true
    void (async () => {
      try {
        const unique = [...new Set(ids)]
        const mode = snapshot.settings.test_mode
        setChecking(unique)
        setTestProgress({ done: 0, total: unique.length, passed: 0, mode })
        setChecks((prev) => {
          const next = { ...prev }
          for (const id of unique) delete next[id]
          return next
        })
        const concurrency = Math.max(1, Math.min(16, snapshot.settings.test_concurrency || 8))
        let done = 0
        let passed = 0
        const pool = async (items: number[], limit: number) => {
          let cursor = 0
          const worker = async () => {
            while (cursor < items.length) {
              const id = items[cursor++]
              let checked: PingResult
              try {
                checked = await invoke<PingResult>("PingOne", id)
                if (checked.profile_id !== id) throw Error("测速返回了其他节点")
              } catch (e) {
                checked = { profile_id: id, latency_ms: -1, error: e instanceof Error ? e.message : String(e) }
              }
              if (checked.latency_ms > 0 && !checked.error) passed++
              done++
              setChecks((prev) => ({ ...prev, [id]: checked }))
              setChecking((prev) => prev.filter((p) => p !== id))
              setTestProgress({ done, total: unique.length, passed, mode })
            }
          }
          await Promise.all(Array.from({ length: Math.min(limit, items.length) }, worker))
        }
        const native = unique.filter((id) => snapshot.profiles.some((p) => p.id === id && needsXray(p)))
        const standard = unique.filter((id) => !native.includes(id))
        if (concurrency === 1) {
          await pool(standard, 1)
          await pool(native, 1)
        } else {
          const nativeSlots = native.length ? Math.min(2, standard.length ? concurrency - 1 : concurrency) : 0
          await Promise.all([pool(standard, concurrency - nativeSlots), pool(native, nativeSlots)])
        }
        try {
          await invoke("RefreshAll")
          await refresh()
        } catch {
          /* individual checks are already displayed */
        }
      } finally {
        pingInFlight.current = false
        setChecking([])
      }
    })()
  }

  return { checks, checking, testProgress, testNodes }
}

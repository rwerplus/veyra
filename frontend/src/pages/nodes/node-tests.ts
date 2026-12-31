import { useRef, useState } from "react"
import { invoke, type PingResult, type Profile, type Snapshot } from "@/bridge"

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

export function protocolLabel(p: Profile) {
  const protocol = p.protocol.toUpperCase()
  return needsXray(p) ? protocol + " · XHTTP" : protocol === "HY2" ? "Hysteria 2" : protocol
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

export function isSummary(p: Profile, key = "summary_only") {
  try { return JSON.parse(p.config_json || "{}")[key] === true } catch { return false }
}

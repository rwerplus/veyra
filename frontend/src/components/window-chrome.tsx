import { useCallback, useEffect, useState } from "react"
import { Copy, Minus, Square, X } from "lucide-react"
import { invoke, type RuntimeStatus } from "@/bridge"
import { cleanIPCError } from "@/lib/format"
import { usePageVisible } from "@/lib/page-visible"

export function WindowChrome({ currentLabel, status, onError }: { currentLabel: string; status?: RuntimeStatus; onError: (s: string) => void }) {
  const [maximized, setMaximized] = useState(false)
  const visible = usePageVisible()
  const sync = useCallback(async () => {
    try {
      if (window.runtime?.WindowIsMaximised) setMaximized(await window.runtime.WindowIsMaximised())
    } catch {
      /* A failed read must not invent a maximized state. */
    }
  }, [])
  useEffect(() => {
    if (!visible) return
    void sync()
    const timer = window.setInterval(() => void sync(), 1500)
    window.addEventListener("resize", sync)
    window.addEventListener("focus", sync)
    return () => {
      window.clearInterval(timer)
      window.removeEventListener("resize", sync)
      window.removeEventListener("focus", sync)
    }
  }, [sync, visible])
  const minimize = () => {
    if (window.runtime?.WindowMinimise) window.runtime.WindowMinimise()
    else onError("桌面窗口控制尚未就绪")
  }
  const maximize = () => {
    if (window.runtime?.WindowToggleMaximise) {
      window.runtime.WindowToggleMaximise()
      window.setTimeout(() => void sync(), 140)
    } else onError("桌面窗口控制尚未就绪")
  }
  return (
    <header className="workspace-top window-chrome">
      <div className="chrome-drag" onDoubleClick={maximize} data-testid="window-drag">
        <strong className="chrome-product">Velora</strong>
        {currentLabel && (
          <>
            <span className="chrome-divider">/</span>
            <span className="chrome-page">{currentLabel}</span>
          </>
        )}
        {status && <span className="chrome-status" data-state={status.running ? status.connectivity_state || "running" : "idle"}>
          {!status.running ? "未连接 · Disconnected" : status.connectivity_state === "verified" ? "已连接 · Connected" :
            status.connectivity_state === "failed" ? "检测失败" : "内核运行中"}
        </span>}
      </div>
      <div className="window-controls" aria-label="窗口控制">
        <button type="button" title="最小化" aria-label="最小化" onClick={minimize}>
          <Minus />
        </button>
        <button
          type="button"
          title={maximized ? "还原窗口" : "最大化"}
          aria-label={maximized ? "还原窗口" : "最大化"}
          onClick={maximize}
        >
          {maximized ? <Copy /> : <Square />}
        </button>
        <button
          type="button"
          className="window-close"
          title="关闭窗口"
          aria-label="关闭窗口"
          onClick={() => void invoke("CloseWindow").catch((e) => onError(cleanIPCError(e)))}
        >
          <X />
        </button>
      </div>
    </header>
  )
}

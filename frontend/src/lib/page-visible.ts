import { useSyncExternalStore } from "react"

function subscribe(notify: () => void) {
  document.addEventListener("visibilitychange", notify)
  return () => document.removeEventListener("visibilitychange", notify)
}

// WebView2 emits visibilitychange when the host hides its controller, even
// when the runtime declines suspension. Keep the mounted page and its inputs.
const visible = () => !document.hidden
export const usePageVisible = () => useSyncExternalStore(subscribe, visible)

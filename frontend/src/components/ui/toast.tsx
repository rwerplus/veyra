import { createContext, useCallback, useContext, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { CircleAlert, CircleCheck, LoaderCircle, TriangleAlert, X } from "lucide-react"
import { Button } from "./button"

type Message = {
  kind: "success" | "error" | "warning" | "pending"
  body: ReactNode
  action?: { label: string; run: () => void }
  persistent?: boolean
}
type Entry = Message & { id: string }
type Notify = (id: string, message?: Message) => void
const Notifications = createContext<Notify | null>(null)
const Mount = createContext<(host: HTMLElement) => () => void>(() => () => {})

export function ToastProvider({ children }: { children: ReactNode }) {
  const [queue, update] = useState<Entry[]>([])
  const [hosts, setHosts] = useState<HTMLElement[]>([])
  const mount = useCallback((host: HTMLElement) => {
    setHosts((items) => [...items, host])
    return () => setHosts((items) => items.filter((el) => el !== host))
  }, [])
  const notify = useCallback<Notify>((id, message) => {
    update((entries) => {
      const filtered = entries.filter((item) => item.id !== id && !(message &&
        typeof message.body === "string" && item.kind === message.kind && item.body === message.body))
      if (!message) return filtered.length === entries.length ? entries : filtered
      return [...filtered, { id, ...message }].slice(-4)
    })
  }, [])
  return (
    <Notifications.Provider value={notify}>
      <Mount.Provider value={mount}>{children}</Mount.Provider>
      {queue.length > 0 && createPortal(
        <div className="toast-stack" aria-label="操作提示">
          {queue.map((item) => <ToastCard key={item.id} item={item} notify={notify} />)}
        </div>,
        hosts.at(-1) ?? document.body,
      )}
    </Notifications.Provider>
  )
}

// Keep dialog messages inside the active focus scope, including nested dialogs.
export function DialogToastHost() {
  const mount = useContext(Mount)
  const ref = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => mount(ref.current!), [mount])
  return <div ref={ref} className="contents" />
}

function ToastCard({ item, notify }: { item: Entry; notify: Notify }) {
  const [hovered, setHovered] = useState(false)
  const [focused, setFocused] = useState(false)
  const Icon = { success: CircleCheck, error: CircleAlert, warning: TriangleAlert, pending: LoaderCircle }[item.kind]
  const alert = item.kind === "error" || item.kind === "warning"
  useEffect(() => {
    if (item.persistent || hovered || focused) return
    const timer = window.setTimeout(() => notify(item.id), alert || item.action ? 9000 : 3600)
    return () => window.clearTimeout(timer)
  }, [item, notify, hovered, focused, alert])
  return (
    <div className="toast-card" data-kind={item.kind} role={alert ? "alert" : "status"}
      onMouseEnter={() => setHovered(true)} onMouseLeave={() => setHovered(false)}
      onFocus={() => setFocused(true)} onBlur={(e) => { if (!e.currentTarget.contains(e.relatedTarget)) setFocused(false) }}>
      <Icon aria-hidden className={item.kind === "pending" ? "animate-spin" : ""} />
      <div className="min-w-0">
        {item.body}
        {item.action && (
          <div className="mt-2">
            <Button size="sm" variant="outline" onClick={() => { notify(item.id); item.action?.run() }}>
              {item.action.label}
            </Button>
          </div>
        )}
      </div>
      <Button variant="ghost" size="icon-sm" aria-label="关闭提示" onClick={() => notify(item.id)}><X /></Button>
    </div>
  )
}

export function useToast() {
  const notify = useContext(Notifications)!
  const id = useId()
  return useMemo(() => ({
    show: (message?: Message) => notify(id, message),
    setError: (body: string) => notify(id, body ? {kind: "error", body} : undefined),
    setMessage: (body: string) => notify(id, body ? {kind: "success", body} : undefined),
  }), [notify, id])
}

export function usePendingToast(text: string) {
  const { show } = useToast()
  useEffect(() => {
    if (!text) return
    const timer = window.setTimeout(() => show({kind: "pending", body: text, persistent: true}), 400)
    return () => { window.clearTimeout(timer); show() }
  }, [show, text])
}

export function useErrorToast(text: string) {
  const { setError } = useToast()
  useEffect(() => {
    if (!text) return
    setError(text)
    return () => setError("")
  }, [text, setError])
}

import { useEffect, useState } from "react"
import { ClipboardPaste } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Label } from "@/components/ui/label"
import { Textarea } from "@/components/ui/textarea"
import { Choice } from "@/pages/management-form"
import { invoke, type Profile, type Snapshot } from "@/bridge"
import { cleanIPCError } from "@/lib/format"
import type { RunAction } from "./node-traffic"

export function NodeImportDialog({
  open,
  onOpenChange,
  groups,
  defaultGroupId,
  pending,
  run,
  onImported,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  groups: Snapshot["groups"]
  defaultGroupId: number
  pending: boolean
  run: RunAction
  onImported: (result: { count: number; errors: string[] }) => void
}) {
  const [importGroup, setImportGroup] = useState(defaultGroupId)
  const [content, setContent] = useState("")
  const [importError, setImportError] = useState("")
  const [clipboardBusy, setClipboardBusy] = useState(false)

  useEffect(() => {
    if (open) {
      setImportGroup(defaultGroupId)
      setContent("")
      setImportError("")
    }
  }, [open, defaultGroupId])

  const paste = async () => {
    setClipboardBusy(true)
    try {
      setContent(await invoke<string>("ClipboardText"))
      setImportError("")
    } catch {
      setImportError("无法读取剪贴板，请手动粘贴。")
    } finally {
      setClipboardBusy(false)
    }
  }

  const importNodes = async () => {
    if (!content.trim() || !importGroup) return
    setImportError("")
    let response: { imported?: Profile[]; errors?: string[] } | undefined
    let failedErr = ""
    const ok = await run("导入节点", async () => {
      try {
        response = await invoke("ImportContent", importGroup, content)
      } catch (e) {
        failedErr = cleanIPCError(e, "导入失败")
      }
    })
    if (failedErr) {
      setImportError(failedErr)
      return
    }
    if (ok) {
      onImported({
        count: response?.imported?.length ?? 0,
        errors: response?.errors ?? [],
      })
      onOpenChange(false)
      setContent("")
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(v) => {
        if (!pending) onOpenChange(v)
      }}
    >
      <DialogContent className="sm:max-w-[38rem]">
        <DialogHeader>
          <DialogTitle>导入代理节点</DialogTitle>
          <DialogDescription>
            支持 VLESS / VMess / Trojan / SS / Hysteria2 / TUIC 分享链接、Base64 订阅内容及 Clash YAML 节点列表。
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-1.5">
          <Label>导入至分组</Label>
          <Choice
            value={String(importGroup)}
            options={groups.map((g) => ({ value: String(g.id), label: g.name }))}
            onChange={(v) => {
              setImportGroup(Number(v))
              setImportError("")
            }}
          />
        </div>
        <Textarea
          aria-label="节点链接或配置"
          value={content}
          onChange={(e) => {
            setContent(e.target.value)
            setImportError("")
          }}
          placeholder="粘贴 vless://、vmess://、hy2://、trojan://、ss:// 链接，或 Clash YAML proxies 配置…"
          className="font-mono text-xs min-h-40"
          spellCheck={false}
        />
        {importError && (
          <p role="alert" className="text-sm text-destructive">
            {importError}
          </p>
        )}
        <DialogFooter className="gap-2 sm:justify-between">
          <Button type="button" variant="outline" disabled={clipboardBusy || pending} onClick={() => void paste()}>
            <ClipboardPaste /> 从剪贴板粘贴
          </Button>
          <div className="flex gap-2 justify-end">
            <Button type="button" variant="outline" disabled={pending} onClick={() => onOpenChange(false)}>
              取消
            </Button>
            <Button type="button" disabled={pending || !content.trim() || !importGroup} onClick={() => void importNodes()}>
              导入节点
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

import { useState } from "react"
import { Plus, RefreshCw, Pencil, Trash2, Upload, Rss, ExternalLink, ClipboardPaste } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { invoke, subscribe } from "@/bridge"
import { bytes } from "@/lib/format"
import { cn } from "@/lib/utils"
import { useConfirm } from "../management-confirm"
import { type JSONRecord, asList, Choice, Field, Toggle } from "../management-form"
import {
  type PageProps, list, str, num, rec, clone, time, errorText, safeHost,
  useAction, Header, TextField, subscriptionInfo, formatSubSyncMsg,
} from "./shared"

export default function Subscriptions({ snapshot, refresh, onOpenGroup }: PageProps) {
  const confirmAction = useConfirm()
  const s = rec(snapshot)
  const a = useAction(refresh)
  const [draft, setDraft] = useState<JSONRecord | null>(null)
  const [content, setContent] = useState("")
  const [gid, setGid] = useState("")
  const [importOpen, setImportOpen] = useState(false)
  const subscriptions = list(s.groups).filter((g) => g.type === "subscription")
  const create = () => setDraft({ id: 0, name: "", type: "subscription", sub_url: "", sub_auto_update_min: 0, sub_use_proxy: false })
  const showImport = () => {
    setGid(str(list(s.groups)[0]?.id))
    setContent("")
    setImportOpen(true)
  }

  return (
    <>
      <Header
        title="订阅管理"
        subtitle="支持标准 Base64 节点订阅与 Clash YAML 订阅同步，自动统计流量配额与到期时间"
        extra={
          <>
            {subscriptions.length > 0 && (
              <Button
                variant="outline"
                disabled={a.busy}
                onClick={() =>
                  void a.run(async () => {
                    let ok = 0
                    let failed = 0
                    for (const g of subscriptions) {
                      try {
                        await invoke("UpdateSubscription", g.id)
                        ok++
                      } catch {
                        failed++
                      }
                    }
                    a.setMessage(`已更新 ${ok} 个订阅${failed ? `，${failed} 个更新失败` : ""}`)
                  })
                }
              >
                <RefreshCw />
                更新全部
              </Button>
            )}
            <Button variant="outline" disabled={a.busy} onClick={showImport}>
              <Upload />
              导入节点
            </Button>
            <Button disabled={a.busy} onClick={create}>
              <Plus />
              新增订阅
            </Button>
          </>
        }
      />
      {subscriptions.length ? (
        <div className="grid grid-cols-1 xl:grid-cols-2 gap-3.5">
          {subscriptions.map((g) => {
            const info = subscriptionInfo(g.sub_userinfo_raw)
            const count = list(s.profiles).filter((p) => p.group_id === g.id).length
            const pct =
              info.total && info.used !== undefined ? Math.min(100, (info.used / info.total) * 100) : undefined
            const host = safeHost(g.sub_url)
            return (
              <article key={str(g.id)} className="surface p-4 flex flex-col gap-3.5">
                <div className="flex gap-3 items-start">
                  <span className="rounded-lg bg-primary/10 text-primary p-2.5 shrink-0">
                    <Rss className="size-4" />
                  </span>
                  <button
                    type="button"
                    className="min-w-0 flex-1 text-left group"
                    onClick={() => onOpenGroup?.(num(g.id))}
                    title="查看此订阅下的节点"
                  >
                    <div className="truncate text-base font-semibold group-hover:text-primary transition-colors">
                      {str(g.name)}
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground mt-0.5">
                      <span>{count} 个节点</span>
                      <span>·</span>
                      <span>{num(g.sub_auto_update_min) > 0 ? `每 ${num(g.sub_auto_update_min)} 分钟自动更新` : "手动更新"}</span>
                      {g.sub_use_proxy && (
                        <>
                          <span>·</span>
                          <span className="text-primary">通过代理拉取</span>
                        </>
                      )}
                      {host && (
                        <>
                          <span>·</span>
                          <span className="font-mono">{host}</span>
                        </>
                      )}
                    </div>
                  </button>
                  <div className="flex gap-1 shrink-0">
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      title="立即同步订阅"
                      aria-label={"更新 " + str(g.name)}
                      disabled={a.busy}
                      onClick={() =>
                        void a.run(async () => {
                          const r = rec(await invoke("UpdateSubscription", g.id))
                          a.setMessage(formatSubSyncMsg(`「${str(g.name)}」更新完成`, r))
                        })
                      }
                    >
                      <RefreshCw />
                    </Button>
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      title="编辑订阅"
                      aria-label={"编辑 " + str(g.name)}
                      disabled={a.busy}
                      onClick={() => {
                        if (!str(g.sub_url).endsWith("…")) return setDraft(clone(g))
                        void a.run(async () => setDraft(await invoke<JSONRecord>("GroupForEdit", g.id)), "", false)
                      }}
                    >
                      <Pencil />
                    </Button>
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      title="删除订阅"
                      aria-label={"删除 " + str(g.name)}
                      disabled={a.busy}
                      onClick={async () => {
                        if (await confirmAction(`确定删除订阅「${str(g.name)}」及其下属节点？`))
                          void a.run(() => invoke("DeleteGroup", g.id), "订阅已删除")
                      }}
                    >
                      <Trash2 />
                    </Button>
                  </div>
                </div>

                {(info.used !== undefined || info.total !== undefined) && (
                  <div className="space-y-1.5 rounded-lg bg-muted/35 p-3">
                    <div className="flex justify-between text-xs">
                      <span className="text-muted-foreground">已用流量配额</span>
                      <span className="font-semibold tabular-nums text-foreground">
                        {info.used !== undefined ? bytes(info.used) : "—"}
                        {info.total !== undefined ? " / " + (info.total === 0 ? "无限制" : bytes(info.total)) : ""}
                      </span>
                    </div>
                    {pct !== undefined && (
                      <div
                        className="h-2 rounded-full bg-secondary overflow-hidden"
                        role="progressbar"
                        aria-label="已用流量"
                        aria-valuenow={Math.round(pct)}
                      >
                        <div
                          className={cn(
                            "h-full rounded-full transition-all",
                            pct > 90 ? "bg-destructive" : "bg-primary"
                          )}
                          style={{ width: pct + "%" }}
                        />
                      </div>
                    )}
                  </div>
                )}

                <div className="border-t pt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                  <span>上次同步：{time(g.sub_last_updated_at)}</span>
                  {info.expire !== undefined && (
                    <span>
                      到期时间：{info.expire === 0 ? "长期有效" : new Date(info.expire * 1000).toLocaleDateString("zh-CN")}
                    </span>
                  )}
                  <Button
                    size="xs"
                    variant="ghost"
                    className="ml-auto text-primary hover:text-primary"
                    onClick={() => onOpenGroup?.(num(g.id))}
                  >
                    查看节点
                    <ExternalLink className="size-3" />
                  </Button>
                </div>
              </article>
            )
          })}
        </div>
      ) : (
        <div className="surface flex flex-col items-center justify-center gap-3 py-16 text-center">
          <div className="empty-icon">
            <Rss />
          </div>
          <h2 className="font-semibold text-base">尚未添加远程订阅</h2>
          <p className="text-xs text-muted-foreground max-w-md">
            添加 HTTPS 订阅链接后，可一键同步全部节点并查看剩余流量与到期时间。
          </p>
          <Button onClick={create}>
            <Plus />
            新增订阅
          </Button>
        </div>
      )}

      <Dialog
        open={draft !== null}
        onOpenChange={(v) => {
          if (!v && !a.busy) setDraft(null)
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{num(draft?.id) ? "编辑订阅" : "新增订阅"}</DialogTitle>
            <DialogDescription>填写机场提供的 HTTPS 订阅地址与自动更新策略。</DialogDescription>
          </DialogHeader>
          {draft && (
            <div className="grid gap-3.5">
              <TextField r={draft} onChange={setDraft} k="name" label="订阅名称" placeholder="例如：主力机场" />
              <TextField
                r={draft}
                onChange={setDraft}
                k="sub_url"
                label="订阅地址（HTTPS）"
                placeholder="https://example.com/api/v1/client/subscribe?token=..."
              />
              <div className="grid gap-3 sm:grid-cols-2">
                <TextField
                  r={draft}
                  onChange={setDraft}
                  k="sub_auto_update_min"
                  label="自动更新间隔（分钟，0 为手动）"
                  type="number"
                />
                <Field name="通过当前代理更新">
                  <div className="flex h-9 items-center justify-between gap-2 rounded-md border border-input px-3 text-sm shadow-xs dark:bg-input/30">
                    <span>{draft.sub_use_proxy ? "已开启" : "已关闭"}</span>
                    <Toggle label="通过当前代理更新" value={draft.sub_use_proxy === true}
                      onChange={(v) => setDraft({ ...draft, sub_use_proxy: v })} />
                  </div>
                </Field>
              </div>
            </div>
          )}
          <DialogFooter>
            <Button variant="outline" disabled={a.busy} onClick={() => setDraft(null)}>
              取消
            </Button>
            <Button
              disabled={a.busy || !str(draft?.name).trim() || !str(draft?.sub_url).trim()}
              onClick={() =>
                draft &&
                void a.run(
                  async () => {
                    const isNew = !num(draft.id)
                    const saved = rec(await invoke("SaveGroup", draft))
                    setDraft(null)
                    if (isNew) {
                      try {
                        const r = rec(await invoke("UpdateSubscription", num(saved.id)))
                        a.setMessage(formatSubSyncMsg("已添加并同步订阅", r))
                      } catch (e) {
                        await refresh()
                        throw Error("订阅已保存，但首次拉取失败：" + errorText(e))
                      }
                    }
                  },
                  num(draft.id) ? "订阅设置已保存" : ""
                )
              }
            >
              {num(draft?.id) ? "保存" : "添加并同步"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={importOpen}
        onOpenChange={(v) => {
          if (!a.busy) setImportOpen(v)
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>导入节点</DialogTitle>
            <DialogDescription>粘贴节点分享链接、Base64 订阅内容或 Clash YAML 节点配置。</DialogDescription>
          </DialogHeader>
          <Field name="目标分组">
            <Choice
              value={gid}
              options={list(s.groups).map((g) => ({ value: str(g.id), label: str(g.name) }))}
              onChange={setGid}
            />
          </Field>
          <Field name="节点链接或配置">
            <Textarea
              rows={5}
              className="font-mono text-xs"
              placeholder="粘贴分享链接或 Clash YAML 配置…"
              value={content}
              onChange={(e) => setContent(e.target.value)}
            />
          </Field>
          <DialogFooter className="gap-2 sm:justify-between">
            <Button
              type="button"
              variant="outline"
              disabled={a.busy}
              onClick={() => {
                void (async () => {
                  try {
                    const clip = await invoke<string>("ClipboardText")
                    setContent(clip)
                    a.setError("")
                  } catch {
                    a.setError("无法读取剪贴板，请手动粘贴。")
                  }
                })()
              }}
            >
              <ClipboardPaste />
              从剪贴板粘贴
            </Button>
            <div className="flex gap-2 justify-end">
              <Button variant="outline" disabled={a.busy} onClick={() => setImportOpen(false)}>
                取消
              </Button>
              <Button
                disabled={a.busy || !gid || !content.trim()}
                onClick={() =>
                  void a.run(async () => {
                    const r = rec(await invoke("ImportContent", Number(gid), content))
                    const errors = asList(r.errors)
                    const firstErr = errors.length ? str(errors[0]) : ""
                    a.setMessage(
                      `已导入 ${asList(r.imported).length} 个节点${errors.length ? `（跳过 ${errors.length} 项${firstErr ? `：${firstErr}` : ""}）` : ""}`
                    )
                    if (!errors.length) {
                      setContent("")
                      setImportOpen(false)
                    }
                  })
                }
              >
                导入
              </Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

import { useState } from "react"
import { ChevronRight, CloudDownload, Monitor, ShoppingBag } from "lucide-react"
import type { SteamExit, SteamGroup } from "@/bridge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Box } from "./shared"

const icons = { "steam-session": Monitor, "steam-download": CloudDownload, "steam-store": ShoppingBag }
const exits = { direct: "直连", proxy: "代理" } as const

interface Props {
  groups: SteamGroup[]
  choices: Record<string, unknown>
  disabled: boolean
  onChange: (id: string, value: SteamExit) => void
}

export function SteamRouting({ groups, choices, disabled, onChange }: Props) {
  const [selected, setSelected] = useState<SteamGroup>()
  return (
    <Box title="Steam 分流" description="「绕过中国大陆」下优先于通用规则集匹配。选择出口后点击「保存覆写」。">
      <div className="grid gap-2.5 md:grid-cols-3">
        {groups.map((group) => {
          const Icon = icons[group.id as keyof typeof icons] ?? Monitor
          const active = choices[group.id] ?? group.default_outbound
          return (
            <div key={group.id} role="group" aria-label={group.name}
              className="min-w-0 rounded-xl border bg-muted/20 p-3">
              <button type="button" aria-label={"查看" + group.name + "域名"}
                className="flex w-full items-center gap-2.5 rounded-md text-left hover:text-primary focus-visible:ring-2 focus-visible:ring-ring"
                onClick={() => setSelected(group)}>
                <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary">
                  <Icon className="size-4" />
                </span>
                <span className="grid min-w-0 gap-0.5">
                  <span className="text-sm font-semibold">{group.name}</span>
                  <span className="text-xs text-muted-foreground">
                    {group.domain_suffixes.length + (group.domains?.length ?? 0)} 条域名规则
                  </span>
                </span>
                <ChevronRight className="ml-auto size-4 shrink-0 text-muted-foreground" />
              </button>
              <div className="mt-3 grid grid-cols-2 gap-1 rounded-lg bg-muted p-1">
                {(["direct", "proxy"] as const).map((value) => (
                  <Button type="button" key={value} size="sm" disabled={disabled}
                    aria-pressed={active === value} variant={active === value ? "default" : "ghost"}
                    className="h-7 text-xs"
                    onClick={() => { if (active !== value) onChange(group.id, value) }}>
                    {exits[value]}
                  </Button>
                ))}
              </div>
            </div>
          )
        })}
      </div>
      <Dialog open={!!selected} onOpenChange={(open) => { if (!open) setSelected(undefined) }}>
        <DialogContent className="sm:max-w-lg">
          {selected && <>
            <DialogHeader>
              <DialogTitle>{selected.name}</DialogTitle>
              <DialogDescription>
                默认{exits[selected.default_outbound]}。后缀包含域名本身和子域名，完整域名只匹配当前地址。
              </DialogDescription>
            </DialogHeader>
            <div className="max-h-[50vh] overflow-auto rounded-lg border p-1 text-xs select-text">
              {[...selected.domain_suffixes, ...(selected.domains ?? [])].map((domain) => (
                <div key={domain} className="flex items-center justify-between gap-3 rounded px-3 py-2 even:bg-muted/60">
                  <span className="break-all font-mono">{domain}</span>
                  <span className="shrink-0 text-muted-foreground">
                    {selected.domains?.includes(domain) ? "完整域名" : "域名后缀"}
                  </span>
                </div>
              ))}
            </div>
          </>}
        </DialogContent>
      </Dialog>
    </Box>
  )
}

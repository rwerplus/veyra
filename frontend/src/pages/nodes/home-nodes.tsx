import { useMemo, useRef, useState } from "react"
import { ArrowLeftRight, ArrowUpDown, Check, CircleCheck, Clipboard, ClipboardPaste, Globe2, LocateFixed, Plus, Radio, Search, Signal, Star, X, Zap } from "lucide-react"
import { Button } from "@/components/ui/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { invoke, type Profile, type Snapshot } from "@/bridge"
import { latency } from "@/lib/format"
import { cn } from "@/lib/utils"
import { protocolLabel, type RunAction, type useNodeTests } from "./node-tests"

interface HomeProps {
  snapshot: Snapshot
  tests: ReturnType<typeof useNodeTests>
  pending: boolean
  run: RunAction
  selectedId: number
  onSelect: (id: number) => void
  onConnect: (p: Profile) => void
  onImport: () => void
  onPaste: () => void
  onSubscribe: () => void
  onCreate: () => void
}

function Region({ code }: { code: string }) {
  const country = code.trim().toLowerCase()
  return /^[a-z]{2}$/.test(country) ? (
    <span className={"fi fi-" + country} role="img" aria-label={code.toUpperCase()} />
  ) : <span className="region-globe"><Globe2 /></span>
}

export function HomeNodes({
  snapshot, tests, pending, run, selectedId, onSelect, onConnect, onImport, onPaste, onSubscribe, onCreate,
}: HomeProps) {
  const [group, setGroup] = useState(0)
  const [query, setQuery] = useState("")
  const [sort, setSort] = useState(false)
  const grid = useRef<HTMLDivElement>(null)
  const { profiles, groups, settings, status: s, status_verified: verified } = snapshot
  const { checks, checking, testNodes } = tests
  const favorites = useMemo(() => new Set(settings.favorite_ids ?? []), [settings.favorite_ids])
  const groupNames = new Map(groups.map((g) => [g.id, g.name]))
  const counts = new Map<number, number>()
  let starred = 0
  for (const p of profiles) {
    counts.set(p.group_id, (counts.get(p.group_id) || 0) + 1)
    if (favorites.has(p.id)) starred++
  }
  const tabs = [
    {id: 0, name: "全部节点", count: profiles.length},
    ...groups.map((g) => ({id: g.id, name: g.name, count: counts.get(g.id) || 0})),
    {id: -1, name: "已收藏", count: starred},
  ]
  const current = tabs.some((t) => t.id === group) ? group : 0
  const search = query.trim().toLowerCase()
  const shown = profiles.filter((p) =>
    (current === -1 ? favorites.has(p.id) : !current || p.group_id === current) &&
    (!search || [p.name, p.address, p.country_code, protocolLabel(p), p.protocol, groupNames.get(p.group_id)].join(" ").toLowerCase().includes(search)))
  const ms = (p: Profile) => checks[p.id]?.latency_ms ?? p.latency_ms
  if (sort) shown.sort((a, b) => (ms(a) > 0 ? ms(a) : Infinity) - (ms(b) > 0 ? ms(b) : Infinity))
  const running = verified && s.running && !s.core_external
  const locate = () => {
    setGroup(0)
    setQuery("")
    onSelect(s.active_profile_id)
    requestAnimationFrame(() => {
      const target = grid.current?.querySelector<HTMLButtonElement>(".active-node .row-radio")
      target?.focus({preventScroll: true})
      target?.scrollIntoView({block: "nearest"})
    })
  }
  return (
    <section className="node-picker" aria-label="节点选择">
      <div className="picker-line">
        <h1>节点选择</h1>
        <div className="picker-actions">
          {running && <Button size="icon-sm" variant="ghost" onClick={locate} aria-label="定位当前节点" title="定位当前节点"><LocateFixed /></Button>}
          <div className="picker-search">
            <Search />
            <Input className="h-8 px-8 text-xs md:text-xs" value={query} placeholder="搜索节点、协议…" aria-label="搜索节点" onChange={(e) => setQuery(e.target.value)} />
            {query && <button aria-label="清除搜索" onClick={() => setQuery("")}><X /></button>}
          </div>
          <Button size="sm" variant="outline" disabled={!shown.length || !!checking.length}
            onClick={() => testNodes(shown.map((p) => p.id))}><Zap />{checking.length ? "测速中…" : "一键测速"}</Button>
        </div>
      </div>
      <div className="picker-line picker-filters">
        <div className="picker-tabs" role="group" aria-label="节点分组">
          {tabs.map((t) => (
            <button type="button" key={t.id} aria-pressed={current === t.id} title={t.name}
              onClick={() => setGroup(t.id)}><span>{t.name}</span> ({t.count})</button>
          ))}
        </div>
        <div className="picker-actions">
          <Button size="sm" variant="outline" aria-pressed={sort} onClick={() => setSort(!sort)}>
            <ArrowUpDown />延迟排序
          </Button>
          <Button size="sm" variant="outline" disabled={pending} onClick={onImport}><Clipboard />导入</Button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button size="sm" disabled={pending}><Plus />添加节点</Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={onCreate}><Plus />手动新建节点</DropdownMenuItem>
              <DropdownMenuItem onSelect={onPaste}><ClipboardPaste />剪贴板导入</DropdownMenuItem>
              <DropdownMenuItem onSelect={onImport}><Clipboard />导入链接 / Clash 配置</DropdownMenuItem>
              <DropdownMenuItem onSelect={onSubscribe}><Radio />订阅管理</DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>
      {!shown.length && <div className="empty-node dashboard-panel">
        <h2>{!profiles.length ? "还没有代理节点" : current === -1 && !starred ? "还没有收藏的节点" : "没有匹配的节点"}</h2>
        {profiles.length
          ? <Button size="sm" variant="outline" onClick={() => {setGroup(0); setQuery("")}}>查看全部节点</Button>
          : <div className="flex justify-center gap-2"><Button size="sm" onClick={onImport}>导入节点</Button><Button size="sm" variant="outline" onClick={onSubscribe}>添加订阅</Button></div>}
      </div>}
      <div className="node-cards" ref={grid}>
        {shown.map((p) => {
          const active = running && s.active_profile_id === p.id
          const selected = p.id === selectedId
          const favorite = favorites.has(p.id)
          const busy = checking.includes(p.id)
          const failure = checks[p.id]?.error
          const delay = ms(p)
          const address = p.address + ":" + p.port
          const blocked = !verified || pending || s.core_external || (!s.running && s.tun_state === "restore_failed")
          const tone = busy ? "idle" : failure || delay === 0 ? "bad" : delay < 0 ? "idle" : delay < 120 ? "good" : "slow"
          return (
            <article key={p.id} className={cn("node-card dashboard-panel", selected && "chosen", active && "active-node")}>
              <button type="button" className="row-radio" aria-pressed={selected} aria-label={"选择 " + p.name}
                onClick={() => onSelect(p.id)} onDoubleClick={() => { if (!blocked && !active) onConnect(p) }}>
                <Region code={p.country_code || ""} />
                <span className="node-identity">
                  <strong className="truncate" title={p.name}>{p.name}</strong>
                  <small className="truncate">{groupNames.get(p.group_id) || "默认分组"}</small>
                </span>
                {selected && <CircleCheck className="card-selection" aria-hidden />}
              </button>
              <div className="card-metrics">
                <span className="protocol-label">{protocolLabel(p)}</span>
                <span className="delay-label" data-tone={tone} title={failure}>
                  <Signal aria-hidden /><span className="truncate">{busy ? "测速中" : failure || latency(delay)}</span>
                </span>
              </div>
              <div className="card-footer">
                <span className="truncate" title={address}>{address}</span>
                <Button size="xs" variant={selected && !active ? "default" : "outline"} disabled={blocked}
                  onClick={() => onConnect(p)}>
                  {active || selected ? <Check /> : <ArrowLeftRight />}{active ? "断开" : running ? "切换" : selected ? "立即连接" : "连接"}
                </Button>
                <button className="favorite" aria-label={(favorite ? "取消收藏 " : "收藏 ") + p.name} aria-pressed={favorite}
                  disabled={pending} onClick={() => void run("更新收藏", () => invoke("SetFavorite", p.id, !favorite))}>
                  <Star />
                </button>
              </div>
            </article>
          )
        })}
      </div>
    </section>
  )
}

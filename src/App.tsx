import React, { useEffect, useMemo, useState } from 'react';
import {
  Activity,
  Check,
  ChevronRight,
  Copy,
  FileCode2,
  GitFork,
  LayoutDashboard,
  LayoutGrid,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  Power,
  Search,
  Server,
  Settings,
  Shield,
  Sparkles,
  Sun,
  Table2,
  Terminal,
  Trash2,
  X,
} from 'lucide-react';

type PageId = 'dashboard' | 'profiles' | 'routing' | 'logs' | 'settings';

interface ProfileItem {
  id: number;
  name: string;
  protocol: 'vless' | 'vmess' | 'ss' | 'trojan' | 'hy2' | 'tuic';
  address: string;
  port: number;
  latencyMs: number;
  group: string;
}

const INITIAL_PROFILES: ProfileItem[] = [
  { id: 1, name: 'HK-Edge-Reality-01', protocol: 'vless', address: 'hk01.edge.example.com', port: 443, latencyMs: 38, group: 'Default' },
  { id: 2, name: 'JP-Tokyo-HY2-02', protocol: 'hy2', address: 'jp02.edge.example.com', port: 8443, latencyMs: 64, group: 'Default' },
  { id: 3, name: 'SG-Direct-Trojan-03', protocol: 'trojan', address: 'sg03.edge.example.com', port: 443, latencyMs: 82, group: 'Default' },
  { id: 4, name: 'US-West-SS2022-04', protocol: 'ss', address: 'us04.edge.example.com', port: 8388, latencyMs: 168, group: 'Default' },
];

const ROUTING_PRESETS = [
  { id: 1, name: 'Bypass Private & LAN', finalOutbound: 'proxy', desc: 'Private LAN & local domains go direct; external traffic routes through the active proxy node.' },
  { id: 2, name: 'Global Proxy', finalOutbound: 'proxy', desc: 'All external destinations route through the active proxy node; local loopback stays direct.' },
  { id: 3, name: 'Direct Mode', finalOutbound: 'direct', desc: 'Bypass proxy outbound for diagnostics while keeping local mixed inbound active.' },
];

const PROTO_COLORS: Record<string, string> = {
  vless: 'bg-indigo-500/15 text-indigo-400 border-indigo-500/30',
  vmess: 'bg-sky-500/15 text-sky-400 border-sky-500/30',
  trojan: 'bg-rose-500/15 text-rose-400 border-rose-500/30',
  ss: 'bg-amber-500/15 text-amber-400 border-amber-500/30',
  hy2: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30',
  tuic: 'bg-teal-500/15 text-teal-400 border-teal-500/30',
};

function latencyBadge(ms: number) {
  if (ms < 0) return { text: 'Untested', cls: 'bg-slate-500/15 text-slate-400' };
  if (ms === 0) return { text: 'Timeout', cls: 'bg-rose-500/15 text-rose-400' };
  if (ms < 120) return { text: `${ms} ms`, cls: 'bg-emerald-500/15 text-emerald-400' };
  if (ms < 260) return { text: `${ms} ms`, cls: 'bg-amber-500/15 text-amber-400' };
  return { text: `${ms} ms`, cls: 'bg-rose-500/15 text-rose-400' };
}

export default function App() {
  const [dark, setDark] = useState(true);
  const [page, setPage] = useState<PageId>('dashboard');
  const [expertMode, setExpertMode] = useState(false);
  const [collapsed, setCollapsed] = useState(false);
  const [connected, setConnected] = useState(true);
  const [sysProxy, setSysProxy] = useState(true);
  const [allowLAN, setAllowLAN] = useState(false);
  const [mixedPort, setMixedPort] = useState('2080');
  const [activeProfileId, setActiveProfileId] = useState(1);
  const [activeRoutingId, setActiveRoutingId] = useState(1);
  const [profiles, setProfiles] = useState<ProfileItem[]>(INITIAL_PROFILES);
  const [importUri, setImportUri] = useState('');
  const [searchQuery, setSearchQuery] = useState('');
  const [tableView, setTableView] = useState(false);
  const [drawerProfile, setDrawerProfile] = useState<ProfileItem | null>(null);
  const [drawerTab, setDrawerTab] = useState<'form' | 'json'>('form');
  const [commandOpen, setCommandOpen] = useState(false);
  const [commandQuery, setCommandQuery] = useState('');
  const [copiedCmd, setCopiedCmd] = useState<string | null>(null);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setCommandOpen((o) => !o);
      } else if (e.key === 'Escape') {
        setCommandOpen(false);
        setDrawerProfile(null);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const activeProfile = useMemo(
    () => profiles.find((p) => p.id === activeProfileId) ?? profiles[0],
    [profiles, activeProfileId]
  );

  const activeRouting = useMemo(
    () => ROUTING_PRESETS.find((r) => r.id === activeRoutingId) ?? ROUTING_PRESETS[0],
    [activeRoutingId]
  );

  const filteredProfiles = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return profiles;
    return profiles.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        p.protocol.toLowerCase().includes(q) ||
        p.address.toLowerCase().includes(q)
    );
  }, [profiles, searchQuery]);

  const handleImport = () => {
    const raw = importUri.trim();
    if (!raw) return;
    const match = raw.match(/^(vless|vmess|ss|trojan|hy2|hysteria2|tuic):\/\//i);
    const protoRaw = match ? match[1].toLowerCase() : 'vless';
    const proto = (protoRaw === 'hysteria2' ? 'hy2' : protoRaw) as ProfileItem['protocol'];
    const hashIdx = raw.lastIndexOf('#');
    const name = hashIdx > -1 ? decodeURIComponent(raw.slice(hashIdx + 1)) : `Imported-${proto.toUpperCase()}-${profiles.length + 1}`;
    const next: ProfileItem = {
      id: Date.now(),
      name,
      protocol: proto,
      address: 'imported.node.example.com',
      port: 443,
      latencyMs: -1,
      group: 'Default',
    };
    setProfiles((prev) => [next, ...prev]);
    setImportUri('');
  };

  const copyCommand = (text: string) => {
    navigator.clipboard?.writeText(text);
    setCopiedCmd(text);
    setTimeout(() => setCopiedCmd(null), 1600);
  };

  const compiledJsonPreview = (p: ProfileItem) =>
    JSON.stringify(
      {
        log: { level: 'info', timestamp: true },
        inbounds: [
          {
            type: 'mixed',
            tag: 'mixed-in',
            listen: allowLAN ? '0.0.0.0' : '127.0.0.1',
            listen_port: Number(mixedPort) || 2080,
            sniff: true,
          },
        ],
        outbounds: [
          {
            type: p.protocol === 'ss' ? 'shadowsocks' : p.protocol === 'hy2' ? 'hysteria2' : p.protocol,
            tag: 'proxy',
            server: p.address,
            server_port: p.port,
          },
          { type: 'direct', tag: 'direct' },
          { type: 'block', tag: 'block' },
        ],
        route: {
          final: activeRouting.finalOutbound,
          rules: [{ ip_is_private: true, outbound: 'direct' }],
        },
      },
      null,
      2
    );

  const surface = dark ? 'bg-[#0B0D12] text-slate-100' : 'bg-[#F6F7FA] text-slate-900';
  const rail = dark ? 'bg-[#0F1117] border-[#262B38]' : 'bg-white border-slate-200';
  const card = dark ? 'bg-[#14171F] border-[#262B38]' : 'bg-white border-slate-200';
  const subtle = dark ? 'bg-[#1C202C] border-[#262B38]' : 'bg-slate-100 border-slate-200';
  const mutedText = dark ? 'text-slate-400' : 'text-slate-500';

  const navItems: { id: PageId; label: string; icon: React.ReactNode; advanced?: boolean }[] = [
    { id: 'dashboard', label: 'Dashboard', icon: <LayoutDashboard className="w-4 h-4" /> },
    { id: 'profiles', label: 'Profiles', icon: <Server className="w-4 h-4" /> },
    { id: 'routing', label: 'Routing & DNS', icon: <GitFork className="w-4 h-4" />, advanced: true },
    { id: 'logs', label: 'Live Logs', icon: <Terminal className="w-4 h-4" />, advanced: true },
    { id: 'settings', label: 'Settings', icon: <Settings className="w-4 h-4" /> },
  ];

  const commands = [
    { label: 'Go to Dashboard', action: () => setPage('dashboard') },
    { label: 'Go to Profiles', action: () => setPage('profiles') },
    { label: 'Go to Settings', action: () => setPage('settings') },
    { label: connected ? 'Disconnect Core' : 'Connect Core', action: () => setConnected((c) => !c) },
    { label: `Toggle Theme (${dark ? 'Light' : 'Dark'})`, action: () => setDark((d) => !d) },
    { label: `Switch to ${expertMode ? 'Simple' : 'Advanced'} Mode`, action: () => setExpertMode((m) => !m) },
    ...profiles.map((p) => ({
      label: `Connect: ${p.name} (${p.protocol.toUpperCase()})`,
      action: () => {
        setActiveProfileId(p.id);
        setConnected(true);
      },
    })),
  ].filter((c) => c.label.toLowerCase().includes(commandQuery.trim().toLowerCase()));

  return (
    <div className={`h-screen w-screen flex flex-col overflow-hidden select-none ${surface}`}>
      {/* Top 52px Bar */}
      <header className={`h-[52px] shrink-0 px-4 border-b flex items-center justify-between ${rail}`}>
        <div className="flex items-center gap-3">
          <div className="w-8 h-8 rounded-lg bg-indigo-500 flex items-center justify-center text-white shadow-sm">
            <Shield className="w-4 h-4" />
          </div>
          <div>
            <div className="text-sm font-bold leading-tight">VThrone</div>
            <div className={`text-[11px] leading-tight ${mutedText}`}>Pure-Go Viva + sing-box Desktop Preview</div>
          </div>
          <span
            className={`ml-2 px-2.5 py-0.5 rounded-full text-[11px] font-semibold flex items-center gap-1.5 ${
              connected ? 'bg-emerald-500/15 text-emerald-400' : 'bg-slate-500/15 text-slate-400'
            }`}
          >
            <span className={`w-1.5 h-1.5 rounded-full ${connected ? 'bg-emerald-400' : 'bg-slate-400'}`} />
            {connected && activeProfile ? `Live: ${activeProfile.name}` : 'Standby'}
          </span>
        </div>

        <div className="flex items-center gap-2.5">
          <button
            onClick={() => setCommandOpen(true)}
            className={`flex items-center gap-2.5 px-3 py-1.5 rounded-lg border text-xs transition hover:border-indigo-500/50 ${subtle}`}
          >
            <Search className="w-3.5 h-3.5 text-slate-400" />
            <span className={mutedText}>Search commands & nodes...</span>
            <kbd className="px-1.5 py-0.5 text-[10px] font-mono rounded bg-black/20 border border-white/10">Ctrl K</kbd>
          </button>
          <button
            onClick={() => setDark((d) => !d)}
            title="Switch Theme"
            className={`p-2 rounded-lg border transition hover:border-indigo-500/50 ${subtle}`}
          >
            {dark ? <Sun className="w-4 h-4 text-amber-300" /> : <Moon className="w-4 h-4 text-indigo-600" />}
          </button>
        </div>
      </header>

      {/* Middle 2-pane split */}
      <div className="flex-1 min-h-0 flex">
        {/* Sidebar */}
        <aside className={`${collapsed ? 'w-[68px]' : 'w-[224px]'} shrink-0 border-r flex flex-col justify-between p-2.5 transition-all ${rail}`}>
          <nav className="space-y-1">
            {!collapsed && <div className={`px-2.5 py-1 text-[10px] font-semibold tracking-wider ${mutedText}`}>WORKSPACE</div>}
            {navItems
              .filter((item) => !item.advanced || expertMode)
              .map((item) => {
                const active = page === item.id;
                return (
                  <button
                    key={item.id}
                    onClick={() => setPage(item.id)}
                    className={`w-full flex items-center ${collapsed ? 'justify-center' : 'gap-2.5 px-3'} py-2 rounded-lg text-[13px] font-medium transition ${
                      active
                        ? 'bg-indigo-500/15 text-indigo-400'
                        : dark
                          ? 'text-slate-400 hover:bg-white/5 hover:text-slate-200'
                          : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'
                    }`}
                  >
                    {item.icon}
                    {!collapsed && <span>{item.label}</span>}
                  </button>
                );
              })}
          </nav>

          <div className="space-y-2 pt-3 border-t border-white/10">
            <button
              onClick={() => {
                const next = !expertMode;
                setExpertMode(next);
                if (!next && (page === 'routing' || page === 'logs')) setPage('dashboard');
              }}
              className={`w-full flex items-center ${collapsed ? 'justify-center' : 'gap-2 px-3'} py-2 rounded-lg text-xs font-semibold transition ${
                expertMode ? 'bg-indigo-500/15 text-indigo-400' : subtle
              }`}
            >
              <Sparkles className="w-3.5 h-3.5 shrink-0" />
              {!collapsed && <span>{expertMode ? 'Advanced Mode' : 'Simple Mode'}</span>}
            </button>
            <button
              onClick={() => setCollapsed((c) => !c)}
              className={`w-full flex items-center ${collapsed ? 'justify-center' : 'gap-2 px-3'} py-1.5 rounded-lg text-xs ${mutedText} hover:bg-white/5`}
            >
              {collapsed ? <PanelLeftOpen className="w-4 h-4" /> : <PanelLeftClose className="w-4 h-4" />}
              {!collapsed && <span>Collapse</span>}
            </button>
          </div>
        </aside>

        {/* Scrollable Workspace */}
        <main className="flex-1 min-w-0 overflow-y-auto p-6 space-y-5">
          {page === 'dashboard' && (
            <>
              {/* Hero Connection Card */}
              <div
                className={`rounded-2xl border p-6 space-y-4 transition ${
                  connected
                    ? dark
                      ? 'bg-[#122320] border-emerald-500/35'
                      : 'bg-emerald-50 border-emerald-300'
                    : card
                }`}
              >
                <div className="flex flex-wrap items-center justify-between gap-4">
                  <div className="space-y-1.5">
                    <div className="flex items-center gap-2">
                      <span
                        className={`px-2.5 py-0.5 rounded-full text-[11px] font-semibold ${
                          connected ? 'bg-emerald-500/20 text-emerald-400' : 'bg-slate-500/20 text-slate-400'
                        }`}
                      >
                        {connected ? 'Connected' : 'Standby'}
                      </span>
                      {activeProfile && (
                        <span className={`px-2 py-0.5 rounded text-[10px] font-bold uppercase border ${PROTO_COLORS[activeProfile.protocol]}`}>
                          {activeProfile.protocol}
                        </span>
                      )}
                      <span className={`text-xs ${mutedText}`}>Built binary: ./dist/vthrone (33 MB)</span>
                    </div>
                    <h1 className="text-2xl font-bold tracking-tight">{activeProfile?.name ?? 'Ready to Connect'}</h1>
                    <p className={`text-xs font-mono ${mutedText}`}>
                      {activeProfile ? `${activeProfile.address}:${activeProfile.port}` : 'No profile selected'} • Mixed 127.0.0.1:{mixedPort} • sing-box v1.12.12
                    </p>
                  </div>

                  <button
                    onClick={() => setConnected((c) => !c)}
                    className={`px-5 py-2.5 rounded-xl font-semibold text-sm flex items-center gap-2 text-white shadow-sm transition cursor-pointer ${
                      connected ? 'bg-rose-500 hover:bg-rose-600' : 'bg-indigo-500 hover:bg-indigo-600'
                    }`}
                  >
                    <Power className="w-4 h-4" />
                    {connected ? 'Disconnect' : 'Connect'}
                  </button>
                </div>

                <div className="pt-3 border-t border-white/10 flex flex-wrap items-center justify-between gap-4 text-xs">
                  <div className="flex items-center gap-5">
                    <label className="flex items-center gap-2 cursor-pointer">
                      <input type="checkbox" checked={sysProxy} onChange={(e) => setSysProxy(e.target.checked)} className="accent-indigo-500" />
                      <span>System Proxy (WinINET / networksetup / gsettings)</span>
                    </label>
                    <label className="flex items-center gap-2 cursor-pointer">
                      <input type="checkbox" checked={allowLAN} onChange={(e) => setAllowLAN(e.target.checked)} className="accent-indigo-500" />
                      <span>Allow LAN</span>
                    </label>
                  </div>
                  <span className="px-2.5 py-1 rounded-full bg-indigo-500/15 text-indigo-400 font-semibold">
                    Rule: {activeRouting.name}
                  </span>
                </div>
              </div>

              {/* 4 KPI Cards */}
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3.5">
                {[
                  { title: 'DOWNLOAD', value: connected ? '14.8 MB/s' : '0 B/s', sub: 'Session 1.42 GB', dot: 'bg-sky-400' },
                  { title: 'UPLOAD', value: connected ? '2.3 MB/s' : '0 B/s', sub: 'Session 248 MB', dot: 'bg-indigo-400' },
                  { title: 'ROUTING MODE', value: activeRouting.name, sub: `Mixed Port :${mixedPort}`, dot: 'bg-violet-400' },
                  { title: 'PROFILES & CONNS', value: `${profiles.length} Nodes`, sub: connected ? '18 active connections' : '0 active connections', dot: 'bg-emerald-400' },
                ].map((kpi) => (
                  <div key={kpi.title} className={`rounded-xl border p-4 space-y-1.5 ${card}`}>
                    <div className="flex items-center justify-between">
                      <span className={`text-[11px] font-semibold tracking-wide ${mutedText}`}>{kpi.title}</span>
                      <span className={`w-2 h-2 rounded-full ${kpi.dot}`} />
                    </div>
                    <div className="text-lg font-bold truncate">{kpi.value}</div>
                    <div className={`text-[11px] ${mutedText}`}>{kpi.sub}</div>
                  </div>
                ))}
              </div>

              {/* Throughput Chart + Quick Switchers */}
              <div className={`rounded-2xl border p-5 space-y-3 ${card}`}>
                <div className="flex items-center justify-between">
                  <div>
                    <h2 className="text-sm font-semibold flex items-center gap-2">
                      <Activity className="w-4 h-4 text-sky-400" />
                      Live Throughput (1000ms foreground • 0% idle CPU in tray)
                    </h2>
                    <p className={`text-xs ${mutedText}`}>Mirrors the Viva GPU-native ui/chart AreaChart in internal/ui/pages/dashboard</p>
                  </div>
                </div>
                <svg viewBox="0 0 600 120" className="w-full h-36">
                  <defs>
                    <linearGradient id="dlGrad" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stopColor="#38BDF8" stopOpacity="0.35" />
                      <stop offset="100%" stopColor="#38BDF8" stopOpacity="0.02" />
                    </linearGradient>
                    <linearGradient id="ulGrad" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stopColor="#818CF8" stopOpacity="0.28" />
                      <stop offset="100%" stopColor="#818CF8" stopOpacity="0.02" />
                    </linearGradient>
                  </defs>
                  {connected ? (
                    <>
                      <path d="M0,95 C60,72 110,80 170,48 C230,22 290,55 360,34 C430,18 510,44 600,26 L600,120 L0,120 Z" fill="url(#dlGrad)" />
                      <path d="M0,95 C60,72 110,80 170,48 C230,22 290,55 360,34 C430,18 510,44 600,26" fill="none" stroke="#38BDF8" strokeWidth="2.2" />
                      <path d="M0,108 C80,102 150,94 230,86 C310,78 400,90 480,74 C540,66 575,78 600,72 L600,120 L0,120 Z" fill="url(#ulGrad)" />
                      <path d="M0,108 C80,102 150,94 230,86 C310,78 400,90 480,74 C540,66 575,78 600,72" fill="none" stroke="#818CF8" strokeWidth="2" />
                    </>
                  ) : (
                    <line x1="0" y1="112" x2="600" y2="112" stroke="#475569" strokeWidth="1.5" strokeDasharray="4 4" />
                  )}
                </svg>
              </div>

              {/* Native Go Build & Run Commands */}
              <div className={`rounded-2xl border p-5 space-y-3 ${card}`}>
                <h2 className="text-sm font-semibold">Native Go Binary & Cross-Platform Commands</h2>
                <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5">
                  {[
                    { label: 'Run Native Desktop GUI', cmd: './dist/vthrone' },
                    { label: 'Run All Tests (-race)', cmd: 'go test -race -p 1 ./... ' },
                    { label: 'Build Windows Native EXE', cmd: 'GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/vthrone.exe ./cmd/vthrone' },
                    { label: 'CLI Status & Import', cmd: './dist/vthrone ctl status && ./dist/vthrone ctl list' },
                  ].map((item) => (
                    <div key={item.label} className={`rounded-xl border p-3 flex items-center justify-between gap-3 ${subtle}`}>
                      <div className="min-w-0">
                        <div className={`text-[11px] font-semibold ${mutedText}`}>{item.label}</div>
                        <div className="text-xs font-mono truncate">{item.cmd}</div>
                      </div>
                      <button
                        onClick={() => copyCommand(item.cmd)}
                        className="p-1.5 rounded-lg hover:bg-indigo-500/20 text-indigo-400 shrink-0"
                        title="Copy command"
                      >
                        {copiedCmd === item.cmd ? <Check className="w-3.5 h-3.5" /> : <Copy className="w-3.5 h-3.5" />}
                      </button>
                    </div>
                  ))}
                </div>
              </div>
            </>
          )}

          {page === 'profiles' && (
            <div className="space-y-4">
              <div className={`rounded-2xl border p-4 flex flex-wrap gap-2.5 items-center ${card}`}>
                <input
                  value={importUri}
                  onChange={(e) => setImportUri(e.target.value)}
                  placeholder="Paste vless://, vmess://, ss://, trojan://, hy2://, tuic:// URI..."
                  className={`flex-1 min-w-[240px] px-3 py-2 rounded-lg border text-xs font-mono outline-none focus:border-indigo-500 ${subtle}`}
                />
                <button
                  onClick={handleImport}
                  className="px-4 py-2 rounded-lg bg-indigo-500 hover:bg-indigo-600 text-white text-xs font-semibold flex items-center gap-1.5"
                >
                  <Plus className="w-3.5 h-3.5" /> Import URI
                </button>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-3">
                <input
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  placeholder="Filter profiles by name, protocol, host..."
                  className={`w-64 px-3 py-1.5 rounded-lg border text-xs outline-none focus:border-indigo-500 ${subtle}`}
                />
                <div className="flex items-center gap-1.5">
                  <button
                    onClick={() => setTableView(false)}
                    className={`px-3 py-1.5 rounded-lg text-xs font-medium flex items-center gap-1.5 border ${
                      !tableView ? 'bg-indigo-500 text-white border-indigo-500' : subtle
                    }`}
                  >
                    <LayoutGrid className="w-3.5 h-3.5" /> Cards
                  </button>
                  <button
                    onClick={() => setTableView(true)}
                    className={`px-3 py-1.5 rounded-lg text-xs font-medium flex items-center gap-1.5 border ${
                      tableView ? 'bg-indigo-500 text-white border-indigo-500' : subtle
                    }`}
                  >
                    <Table2 className="w-3.5 h-3.5" /> Table
                  </button>
                </div>
              </div>

              {!tableView ? (
                <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3.5">
                  {filteredProfiles.map((p) => {
                    const isActive = connected && activeProfileId === p.id;
                    const lat = latencyBadge(p.latencyMs);
                    return (
                      <div
                        key={p.id}
                        className={`rounded-xl border p-4 space-y-3 transition ${
                          isActive ? 'border-emerald-500/60 bg-emerald-500/5' : card
                        }`}
                      >
                        <div className="flex items-center justify-between">
                          <span className={`px-2 py-0.5 rounded text-[10px] font-bold uppercase border ${PROTO_COLORS[p.protocol]}`}>
                            {p.protocol}
                          </span>
                          <span className={`px-2 py-0.5 rounded text-[11px] font-semibold ${lat.cls}`}>{lat.text}</span>
                        </div>
                        <div>
                          <div className="text-sm font-semibold">{p.name}</div>
                          <div className={`text-xs font-mono ${mutedText}`}>{p.address}:{p.port}</div>
                        </div>
                        <div className="pt-2 border-t border-white/10 flex items-center justify-between">
                          <button
                            onClick={() => {
                              setActiveProfileId(p.id);
                              setConnected(true);
                            }}
                            className={`px-3 py-1 rounded-lg text-xs font-semibold ${
                              isActive ? 'bg-emerald-500/20 text-emerald-400' : 'bg-indigo-500 hover:bg-indigo-600 text-white'
                            }`}
                          >
                            {isActive ? 'Active' : 'Connect'}
                          </button>
                          <button
                            onClick={() => {
                              setDrawerProfile(p);
                              setDrawerTab('form');
                            }}
                            className={`px-2.5 py-1 rounded-lg text-xs font-medium flex items-center gap-1 ${mutedText} hover:bg-white/5`}
                          >
                            Inspect <ChevronRight className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              ) : (
                <div className={`rounded-xl border overflow-hidden ${card}`}>
                  <table className="w-full text-left text-xs">
                    <thead className={subtle}>
                      <tr>
                        <th className="py-2.5 px-4 font-semibold">PROTOCOL</th>
                        <th className="py-2.5 px-4 font-semibold">PROFILE NAME</th>
                        <th className="py-2.5 px-4 font-semibold">ENDPOINT</th>
                        <th className="py-2.5 px-4 font-semibold">LATENCY</th>
                        <th className="py-2.5 px-4 font-semibold text-right">ACTIONS</th>
                      </tr>
                    </thead>
                    <tbody>
                      {filteredProfiles.map((p) => {
                        const lat = latencyBadge(p.latencyMs);
                        return (
                          <tr key={p.id} className="border-t border-white/10">
                            <td className="py-2.5 px-4">
                              <span className={`px-2 py-0.5 rounded text-[10px] font-bold uppercase border ${PROTO_COLORS[p.protocol]}`}>
                                {p.protocol}
                              </span>
                            </td>
                            <td className="py-2.5 px-4 font-medium">{p.name}</td>
                            <td className={`py-2.5 px-4 font-mono ${mutedText}`}>{p.address}:{p.port}</td>
                            <td className="py-2.5 px-4">
                              <span className={`px-2 py-0.5 rounded text-[11px] font-semibold ${lat.cls}`}>{lat.text}</span>
                            </td>
                            <td className="py-2.5 px-4 text-right space-x-2">
                              <button
                                onClick={() => {
                                  setActiveProfileId(p.id);
                                  setConnected(true);
                                }}
                                className="px-2.5 py-1 rounded bg-indigo-500 text-white font-semibold"
                              >
                                Connect
                              </button>
                              <button
                                onClick={() => {
                                  setDrawerProfile(p);
                                  setDrawerTab('json');
                                }}
                                className={`px-2.5 py-1 rounded border ${subtle}`}
                              >
                                JSON
                              </button>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          )}

          {page === 'routing' && (
            <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
              {ROUTING_PRESETS.map((rp) => {
                const active = rp.id === activeRoutingId;
                return (
                  <div
                    key={rp.id}
                    className={`rounded-xl border p-5 space-y-3 ${active ? 'border-indigo-500 bg-indigo-500/10' : card}`}
                  >
                    <div className="flex items-center justify-between">
                      <div className="font-semibold text-sm">{rp.name}</div>
                      {active && <span className="px-2 py-0.5 rounded-full text-[11px] bg-indigo-500 text-white font-semibold">Active</span>}
                    </div>
                    <p className={`text-xs ${mutedText}`}>{rp.desc}</p>
                    {!active && (
                      <button
                        onClick={() => setActiveRoutingId(rp.id)}
                        className="px-3 py-1.5 rounded-lg bg-indigo-500 text-white text-xs font-semibold"
                      >
                        Activate Preset
                      </button>
                    )}
                  </div>
                );
              })}
            </div>
          )}

          {page === 'logs' && (
            <div className={`rounded-xl border p-4 font-mono text-xs space-y-2 ${card}`}>
              {[
                { ts: '05:02:11', lvl: 'INFO', src: 'daemon', msg: 'VThrone Core Daemon initialized (isolated process, Bearer IPC active)' },
                { ts: '05:02:12', lvl: 'INFO', src: 'sing-box', msg: `inbound/mixed[mixed-in]: tcp server started at 127.0.0.1:${mixedPort}` },
                { ts: '05:02:12', lvl: 'INFO', src: 'sysproxy', msg: `system proxy applied (${sysProxy ? 'enabled' : 'disabled'})` },
                { ts: '05:02:15', lvl: 'INFO', src: 'gui', msg: 'visibility-aware telemetry stream subscribed (interval=1000ms)' },
              ].map((l, idx) => (
                <div key={idx} className={`flex items-center gap-3 px-3 py-1.5 rounded-lg ${subtle}`}>
                  <span className={mutedText}>{l.ts}</span>
                  <span className="px-1.5 py-0.5 rounded bg-sky-500/15 text-sky-400 text-[10px] font-bold">{l.lvl}</span>
                  <span className="text-indigo-400">[{l.src}]</span>
                  <span>{l.msg}</span>
                </div>
              ))}
            </div>
          )}

          {page === 'settings' && (
            <div className={`rounded-2xl border p-5 space-y-4 ${card}`}>
              <h2 className="text-sm font-semibold">Preferences & Cross-Platform Architecture</h2>
              <div className="flex items-center justify-between py-2 border-b border-white/10">
                <div>
                  <div className="text-sm font-medium">Mixed Inbound Port</div>
                  <div className={`text-xs ${mutedText}`}>Unified HTTP + SOCKS5 local listener port</div>
                </div>
                <input
                  value={mixedPort}
                  onChange={(e) => setMixedPort(e.target.value)}
                  className={`w-24 px-3 py-1.5 rounded-lg border text-xs font-mono ${subtle}`}
                />
              </div>
              <div className="flex items-center justify-between py-2 border-b border-white/10">
                <div>
                  <div className="text-sm font-medium">Advanced Workspace Mode</div>
                  <div className={`text-xs ${mutedText}`}>Show Routing & DNS and Live Logs in left rail</div>
                </div>
                <input
                  type="checkbox"
                  checked={expertMode}
                  onChange={(e) => setExpertMode(e.target.checked)}
                  className="accent-indigo-500 w-4 h-4"
                />
              </div>
              <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5 text-xs pt-2">
                <div className={`p-3 rounded-lg border ${subtle}`}>
                  <div className={`font-semibold ${mutedText}`}>Windows Primary Transport</div>
                  <div className="font-mono mt-0.5">\\.\pipe\vthrone-daemon + WinINET Live Refresh</div>
                </div>
                <div className={`p-3 rounded-lg border ${subtle}`}>
                  <div className={`font-semibold ${mutedText}`}>macOS / Linux Unified Transport</div>
                  <div className="font-mono mt-0.5">Unix Domain Socket (0600) + networksetup / gsettings</div>
                </div>
              </div>
            </div>
          )}
        </main>
      </div>

      {/* Bottom 30px Micro Status Bar */}
      <footer className={`h-[30px] shrink-0 px-4 border-t flex items-center justify-between text-[11px] ${rail}`}>
        <div className="flex items-center gap-4">
          <span className="flex items-center gap-1.5">
            <span className={`w-1.5 h-1.5 rounded-full ${connected ? 'bg-emerald-400' : 'bg-slate-400'}`} />
            {connected ? 'sing-box Running' : 'Core Idle'}
          </span>
          <span className={`font-mono ${mutedText}`}>Mixed :{mixedPort}</span>
          <span className={mutedText}>{sysProxy ? 'SysProxy On' : 'SysProxy Off'}</span>
        </div>
        <div className="flex items-center gap-4 font-mono">
          <span className="text-sky-400">↓ {connected ? '14.8 MB/s' : '0 B/s'}</span>
          <span className="text-indigo-400">↑ {connected ? '2.3 MB/s' : '0 B/s'}</span>
          <span className={mutedText}>{expertMode ? 'Advanced' : 'Simple'} • {dark ? 'DARK' : 'LIGHT'}</span>
        </div>
      </footer>

      {/* Slide-out Profile Inspector Drawer */}
      {drawerProfile && (
        <div className="fixed inset-0 z-40 flex justify-end bg-black/50" onClick={() => setDrawerProfile(null)}>
          <div className={`w-full max-w-md h-full border-l p-5 flex flex-col justify-between ${rail}`} onClick={(e) => e.stopPropagation()}>
            <div className="space-y-4 overflow-y-auto">
              <div className="flex items-center justify-between">
                <div>
                  <h3 className="font-semibold text-base">Profile Inspector</h3>
                  <p className={`text-xs ${mutedText}`}>#{drawerProfile.id} • {drawerProfile.protocol.toUpperCase()}</p>
                </div>
                <button onClick={() => setDrawerProfile(null)} className="p-1.5 rounded-lg hover:bg-white/10">
                  <X className="w-4 h-4" />
                </button>
              </div>
              <div className="flex gap-2">
                <button
                  onClick={() => setDrawerTab('form')}
                  className={`px-3 py-1.5 rounded-lg text-xs font-semibold ${drawerTab === 'form' ? 'bg-indigo-500 text-white' : subtle}`}
                >
                  Form Editor
                </button>
                <button
                  onClick={() => setDrawerTab('json')}
                  className={`px-3 py-1.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 ${
                    drawerTab === 'json' ? 'bg-indigo-500 text-white' : subtle
                  }`}
                >
                  <FileCode2 className="w-3.5 h-3.5" /> sing-box JSON
                </button>
              </div>

              {drawerTab === 'json' ? (
                <pre className={`p-3.5 rounded-xl border text-[11px] font-mono overflow-x-auto ${subtle}`}>
                  {compiledJsonPreview(drawerProfile)}
                </pre>
              ) : (
                <div className="space-y-3 text-xs">
                  <div>
                    <label className={`block mb-1 ${mutedText}`}>Node Name</label>
                    <input
                      value={drawerProfile.name}
                      onChange={(e) => setDrawerProfile({ ...drawerProfile, name: e.target.value })}
                      className={`w-full px-3 py-2 rounded-lg border ${subtle}`}
                    />
                  </div>
                  <div>
                    <label className={`block mb-1 ${mutedText}`}>Server Address</label>
                    <input
                      value={drawerProfile.address}
                      onChange={(e) => setDrawerProfile({ ...drawerProfile, address: e.target.value })}
                      className={`w-full px-3 py-2 rounded-lg border font-mono ${subtle}`}
                    />
                  </div>
                  <div>
                    <label className={`block mb-1 ${mutedText}`}>Port</label>
                    <input
                      type="number"
                      value={drawerProfile.port}
                      onChange={(e) => setDrawerProfile({ ...drawerProfile, port: Number(e.target.value) || 443 })}
                      className={`w-full px-3 py-2 rounded-lg border font-mono ${subtle}`}
                    />
                  </div>
                </div>
              )}
            </div>

            <div className="pt-4 border-t border-white/10 flex items-center justify-between">
              <button
                onClick={() => {
                  setProfiles((prev) => prev.filter((item) => item.id !== drawerProfile.id));
                  setDrawerProfile(null);
                }}
                className="px-3 py-1.5 rounded-lg bg-rose-500/15 text-rose-400 hover:bg-rose-500/25 text-xs font-semibold flex items-center gap-1.5"
              >
                <Trash2 className="w-3.5 h-3.5" /> Delete
              </button>
              <button
                onClick={() => {
                  setProfiles((prev) => prev.map((item) => (item.id === drawerProfile.id ? drawerProfile : item)));
                  setDrawerProfile(null);
                }}
                className="px-4 py-1.5 rounded-lg bg-indigo-500 hover:bg-indigo-600 text-white text-xs font-semibold"
              >
                Save Changes
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Ctrl+K Command Palette */}
      {commandOpen && (
        <div className="fixed inset-0 z-50 flex items-start justify-center pt-24 bg-black/55" onClick={() => setCommandOpen(false)}>
          <div className={`w-full max-w-lg rounded-2xl border shadow-2xl overflow-hidden ${rail}`} onClick={(e) => e.stopPropagation()}>
            <div className="p-3 border-b border-white/10 flex items-center gap-2.5">
              <Search className="w-4 h-4 text-slate-400" />
              <input
                autoFocus
                value={commandQuery}
                onChange={(e) => setCommandQuery(e.target.value)}
                placeholder="Jump to page, switch profile, toggle proxy or theme..."
                className="flex-1 bg-transparent text-sm outline-none"
              />
            </div>
            <div className="max-h-72 overflow-y-auto p-2 space-y-1">
              {commands.map((cmd) => (
                <button
                  key={cmd.label}
                  onClick={() => {
                    cmd.action();
                    setCommandOpen(false);
                    setCommandQuery('');
                  }}
                  className="w-full text-left px-3 py-2 rounded-lg text-xs hover:bg-indigo-500/15 hover:text-indigo-400 transition"
                >
                  {cmd.label}
                </button>
              ))}
              {commands.length === 0 && <div className={`p-4 text-center text-xs ${mutedText}`}>No matching commands</div>}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

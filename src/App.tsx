/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useMemo, useState } from 'react';
import {
  Activity,
  ChevronRight,
  Cpu,
  Globe,
  Layers,
  Minus,
  Moon,
  Palette,
  Play,
  Plus,
  RefreshCw,
  Search,
  Server,
  Settings,
  Shield,
  Split,
  Square,
  Sun,
  Terminal,
  Wrench,
  X,
  Zap,
} from 'lucide-react';

type NavKey = 'profiles' | 'subscriptions' | 'routing' | 'connections' | 'logs' | 'tools' | 'settings';

interface AccentPreset {
  id: string;
  name: string;
  hex: string;
}

const ACCENTS: AccentPreset[] = [
  { id: 'cyan', name: '赛博青', hex: '#22D3EE' },
  { id: 'emerald', name: '翡翠绿', hex: '#10B981' },
  { id: 'violet', name: '极光紫', hex: '#8B5CF6' },
  { id: 'amber', name: '琥珀橙', hex: '#F59E0B' },
  { id: 'rose', name: '珊瑚红', hex: '#F43F5E' },
  { id: 'blue', name: '深海蓝', hex: '#3B82F6' },
];

interface NodeItem {
  id: number;
  name: string;
  protocol: string;
  address: string;
  group: string;
  latency: number;
}

const INITIAL_NODES: NodeItem[] = [
  { id: 1, name: '香港 IEPL 专线 01', protocol: 'VLESS', address: 'hk-01.veyra.node:443', group: '主力专线', latency: 38 },
  { id: 2, name: '日本东京 BGP 02', protocol: 'HY2', address: 'jp-02.veyra.node:8443', group: '主力专线', latency: 62 },
  { id: 3, name: '新加坡优化 03', protocol: 'TROJAN', address: 'sg-03.veyra.node:443', group: '主力专线', latency: 74 },
  { id: 4, name: '美国硅谷原生 04', protocol: 'TUIC', address: 'us-04.veyra.node:443', group: '流媒体', latency: 148 },
];

export default function App() {
  const [nav, setNav] = useState<NavKey>('profiles');
  const [dark, setDark] = useState(true);
  const [accentIdx, setAccentIdx] = useState(0);
  const [connected, setConnected] = useState(true);
  const [activeNodeId, setActiveNodeId] = useState(1);
  const [sysProxy, setSysProxy] = useState(true);
  const [tunMode, setTunMode] = useState(false);
  const [killSwitch, setKillSwitch] = useState(false);
  const [allowLan, setAllowLan] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);
  const [ruleTarget, setRuleTarget] = useState('chatgpt.com');
  const [ruleResult, setRuleResult] = useState<{ rule: string; action: string }>({
    rule: 'AI 与海外开发服务代理',
    action: '代理',
  });
  const [selectedPreset, setSelectedPreset] = useState<'bypass' | 'global' | 'direct'>('bypass');

  const accent = ACCENTS[accentIdx];
  const activeNode = useMemo(
    () => INITIAL_NODES.find((n) => n.id === activeNodeId) ?? INITIAL_NODES[0],
    [activeNodeId]
  );

  const runRuleTest = () => {
    const t = ruleTarget.trim().toLowerCase();
    if (!t) return;
    if (t.startsWith('192.168.') || t.startsWith('10.') || t.startsWith('127.')) {
      setRuleResult({ rule: '局域网与私有地址直连', action: '直连' });
    } else if (t.includes('doubleclick') || t.includes('adservice')) {
      setRuleResult({ rule: '广告与追踪域名拦截', action: '拦截' });
    } else if (t.endsWith('.cn') || t.includes('qq.com') || t.includes('baidu.com')) {
      setRuleResult({ rule: '国内常见服务直连', action: '直连' });
    } else {
      setRuleResult({ rule: 'AI 与海外开发服务代理', action: '代理' });
    }
  };

  const navItems: { key: NavKey; label: string; icon: React.ReactNode; badge?: number }[] = [
    { key: 'profiles', label: '节点列表', icon: <Server className="w-4 h-4" />, badge: INITIAL_NODES.length },
    { key: 'subscriptions', label: '订阅管理', icon: <Layers className="w-4 h-4" />, badge: 2 },
    { key: 'routing', label: '路由规则', icon: <Split className="w-4 h-4" />, badge: 4 },
    { key: 'connections', label: '连接监控', icon: <Activity className="w-4 h-4" />, badge: connected ? 12 : 0 },
    { key: 'logs', label: '运行日志', icon: <Terminal className="w-4 h-4" /> },
    { key: 'tools', label: '实用工具', icon: <Wrench className="w-4 h-4" /> },
    { key: 'settings', label: '系统设置', icon: <Settings className="w-4 h-4" /> },
  ];

  const surfaceCanvas = dark ? 'bg-[#0E1015] text-slate-100' : 'bg-[#F5F7FA] text-slate-900';
  const surfaceChrome = dark ? 'bg-[#12151C] border-[#242A38]' : 'bg-white border-slate-200';
  const surfaceSide = dark ? 'bg-[#101319] border-[#242A38]' : 'bg-white border-slate-200';
  const surfaceCard = dark ? 'bg-[#14171F] border-[#242A38]' : 'bg-white border-slate-200';

  return (
    <div className={`min-h-screen w-full flex flex-col select-none ${surfaceCanvas}`}>
      {/* Custom Frameless 38px Titlebar */}
      <header className={`h-[38px] px-3 flex items-center justify-between border-b shrink-0 ${surfaceChrome}`}>
        <div className="flex items-center gap-2">
          <span
            className="w-5 h-5 rounded-md flex items-center justify-center text-[11px] font-bold"
            style={{ backgroundColor: accent.hex, color: '#0B0F16' }}
          >
            V
          </span>
          <span className="text-xs font-bold tracking-tight">Veyra</span>
          <span className="text-[11px] text-slate-500">· 跨平台代理工作台 (无边框桌面预览)</span>
        </div>

        <div className="flex items-center gap-2">
          <span
            className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-[11px] font-semibold"
            style={{
              backgroundColor: connected ? 'rgba(16,185,129,0.16)' : 'rgba(100,116,139,0.16)',
              color: connected ? '#10B981' : '#94A3B8',
            }}
          >
            <span className="w-1.5 h-1.5 rounded-full" style={{ backgroundColor: connected ? '#10B981' : '#94A3B8' }} />
            {connected ? `运行中 · ${activeNode.name}` : 'sing-box 核心待机'}
          </span>
        </div>

        <div className="flex items-center gap-1">
          <button
            onClick={() => setDark((v) => !v)}
            className="p-1.5 rounded-md hover:bg-white/10 text-slate-400 hover:text-slate-100 transition"
            title="切换深色/浅色模式"
          >
            {dark ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
          </button>
          <div className="w-px h-3.5 bg-slate-700/50 mx-1" />
          <span className="p-1.5 text-slate-400 hover:bg-white/10 rounded"><Minus className="w-3.5 h-3.5" /></span>
          <span className="p-1.5 text-slate-400 hover:bg-white/10 rounded"><Square className="w-3 h-3" /></span>
          <span className="p-1.5 text-slate-400 hover:bg-rose-500 hover:text-white rounded"><X className="w-3.5 h-3.5" /></span>
        </div>
      </header>

      {/* Main Split Workspace */}
      <div className="flex flex-1 min-h-0">
        {/* Left 222px Sidebar */}
        <aside className={`w-[222px] border-r flex flex-col justify-between p-2.5 shrink-0 ${surfaceSide}`}>
          <div className="space-y-1">
            <div className="flex items-center justify-between px-2.5 py-1.5 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
              <span>工作区导航</span>
              <span className="font-mono">v1.0.0</span>
            </div>
            {navItems.map((item) => {
              const active = nav === item.key;
              return (
                <button
                  key={item.key}
                  onClick={() => setNav(item.key)}
                  className={`w-full flex items-center justify-between px-3 py-2 rounded-lg text-[13px] font-medium transition ${
                    active ? '' : 'text-slate-400 hover:bg-white/5 hover:text-slate-200'
                  }`}
                  style={
                    active
                      ? { backgroundColor: `${accent.hex}22`, color: accent.hex }
                      : undefined
                  }
                >
                  <span className="flex items-center gap-2.5">
                    {item.icon}
                    {item.label}
                  </span>
                  {item.badge !== undefined && item.badge > 0 && (
                    <span className="text-[10px] px-1.5 py-0.5 rounded-full bg-white/5 text-slate-400 font-mono">
                      {item.badge}
                    </span>
                  )}
                </button>
              );
            })}
          </div>

          {/* Bottom Core Status Card */}
          <div className={`p-3 rounded-xl border space-y-1.5 ${surfaceCard}`}>
            <div className="flex items-center gap-2 text-[11px] font-semibold">
              <span className="w-2 h-2 rounded-full" style={{ backgroundColor: connected ? '#10B981' : '#64748B' }} />
              <span>{connected ? 'sing-box 核心 · 运行中' : 'sing-box 核心 · 已待机'}</span>
            </div>
            <div className="flex items-center justify-between text-[11px] font-mono">
              <span style={{ color: accent.hex }}>↓ {connected ? '14.2 MB/s' : '0 B/s'}</span>
              <span className="text-violet-400">↑ {connected ? '1.8 MB/s' : '0 B/s'}</span>
            </div>
            <div className="text-[10px] font-mono text-slate-500">混合端口 :2080 · 纯 Go 无 WebView</div>
          </div>
        </aside>

        {/* Right Column: Persistent Top Action Bar + Page Canvas */}
        <div className="flex-1 flex flex-col min-w-0">
          {/* 54px Persistent Top Action Bar */}
          <div className={`h-[54px] px-5 border-b flex items-center justify-between gap-3 shrink-0 ${surfaceChrome}`}>
            <button
              onClick={() => setCmdOpen(true)}
              className={`flex items-center gap-2.5 px-3 py-1.5 rounded-lg border text-xs text-slate-400 hover:text-slate-200 transition ${
                dark ? 'bg-[#0B0D12] border-[#242A38]' : 'bg-slate-50 border-slate-200'
              }`}
            >
              <Search className="w-3.5 h-3.5" />
              <span>搜索节点、规则或快捷指令...</span>
              <kbd className="px-1.5 py-0.5 text-[10px] font-mono rounded bg-white/10 text-slate-300">Ctrl K</kbd>
            </button>

            <div className="flex items-center gap-2 flex-wrap">
              <TogglePill label="系统代理" active={sysProxy} color={accent.hex} onClick={() => setSysProxy((v) => !v)} dark={dark} />
              <TogglePill label="TUN 模式" active={tunMode} color={accent.hex} onClick={() => setTunMode((v) => !v)} dark={dark} />
              <TogglePill label="断网保护" active={killSwitch} color="#F43F5E" onClick={() => setKillSwitch((v) => !v)} dark={dark} />
              <TogglePill label="局域网共享" active={allowLan} color={accent.hex} onClick={() => setAllowLan((v) => !v)} dark={dark} />
              <button
                onClick={() => setAccentIdx((i) => (i + 1) % ACCENTS.length)}
                className={`flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg border text-xs transition ${
                  dark ? 'bg-[#1A1E28] border-[#242A38]' : 'bg-slate-100 border-slate-200'
                }`}
                title="切换主题强调色"
              >
                <span className="w-2.5 h-2.5 rounded-full" style={{ backgroundColor: accent.hex }} />
                <Palette className="w-3.5 h-3.5 text-slate-400" />
              </button>
            </div>
          </div>

          {/* Scrollable Page Content */}
          <main className="flex-1 overflow-y-auto p-6 space-y-5">
            {nav === 'profiles' && (
              <>
                <div className="flex items-center justify-between">
                  <div>
                    <h1 className="text-lg font-bold">节点列表</h1>
                    <p className="text-xs text-slate-400">原生桌面程序基于 Viva GPU 引擎 + 内嵌 sing-box 1.12 构建，可直接打包为 Windows .exe</p>
                  </div>
                  <div className="flex items-center gap-2">
                    <button className="px-3 py-1.5 rounded-lg text-xs font-medium border border-[#242A38] bg-[#1A1E28] text-slate-200 flex items-center gap-1.5">
                      <Zap className="w-3.5 h-3.5" style={{ color: accent.hex }} />
                      全部测速
                    </button>
                    <button
                      className="px-3 py-1.5 rounded-lg text-xs font-semibold flex items-center gap-1.5"
                      style={{ backgroundColor: accent.hex, color: '#0B0F16' }}
                    >
                      <Plus className="w-3.5 h-3.5" />
                      导入节点
                    </button>
                  </div>
                </div>

                {/* Hero Card */}
                <div
                  className={`p-5 rounded-xl border flex flex-col md:flex-row md:items-center justify-between gap-4 ${surfaceCard}`}
                  style={connected ? { borderColor: `${accent.hex}66` } : undefined}
                >
                  <div className="space-y-2">
                    <div className="flex items-center gap-2">
                      <span className="px-2 py-0.5 rounded-full text-[11px] font-semibold bg-emerald-500/15 text-emerald-400">
                        {connected ? '已连接' : '待机中'}
                      </span>
                      <span className="px-2 py-0.5 rounded text-[10px] font-bold" style={{ backgroundColor: `${accent.hex}22`, color: accent.hex }}>
                        {activeNode.protocol}
                      </span>
                      <span className="text-xs text-slate-400">路由：绕过中国大陆</span>
                    </div>
                    <div className="text-xl font-bold">{connected ? activeNode.name : '未连接代理节点'}</div>
                    <div className="text-xs font-mono text-slate-400">{activeNode.address} · 本地混合端口 :2080</div>
                  </div>
                  <button
                    onClick={() => setConnected((v) => !v)}
                    className="px-5 py-2.5 rounded-xl text-sm font-semibold flex items-center gap-2 self-start md:self-center"
                    style={
                      connected
                        ? { backgroundColor: '#F43F5E', color: '#FFFFFF' }
                        : { backgroundColor: accent.hex, color: '#0B0F16' }
                    }
                  >
                    <Play className="w-4 h-4" />
                    {connected ? '断开连接' : '一键连接'}
                  </button>
                </div>

                {/* Node Table */}
                <div className={`rounded-xl border overflow-hidden ${surfaceCard}`}>
                  <div className="grid grid-cols-12 px-4 py-2.5 text-[11px] font-semibold text-slate-500 border-b border-[#242A38]">
                    <div className="col-span-4">节点名称</div>
                    <div className="col-span-2">协议</div>
                    <div className="col-span-3">服务器地址</div>
                    <div className="col-span-1">延迟</div>
                    <div className="col-span-2 text-right">操作</div>
                  </div>
                  {INITIAL_NODES.map((node) => {
                    const isAct = connected && activeNodeId === node.id;
                    return (
                      <div
                        key={node.id}
                        className="grid grid-cols-12 items-center px-4 py-3 text-xs border-b last:border-b-0 border-[#242A38]/60"
                        style={isAct ? { backgroundColor: `${accent.hex}14` } : undefined}
                      >
                        <div className="col-span-4 font-semibold flex items-center gap-2">
                          <span className="w-2 h-2 rounded-full" style={{ backgroundColor: isAct ? '#10B981' : '#475569' }} />
                          {node.name}
                        </div>
                        <div className="col-span-2">
                          <span className="px-2 py-0.5 rounded text-[10px] font-bold bg-white/5" style={{ color: accent.hex }}>
                            {node.protocol}
                          </span>
                        </div>
                        <div className="col-span-3 font-mono text-slate-400">{node.address}</div>
                        <div className="col-span-1 font-mono text-emerald-400">{node.latency} ms</div>
                        <div className="col-span-2 flex justify-end gap-2">
                          <button
                            onClick={() => {
                              setActiveNodeId(node.id);
                              setConnected(true);
                            }}
                            className="px-2.5 py-1 rounded-md text-[11px] font-semibold"
                            style={{ backgroundColor: `${accent.hex}22`, color: accent.hex }}
                          >
                            {isAct ? '使用中' : '连接'}
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </>
            )}

            {nav === 'routing' && (
              <div className="space-y-4">
                <h1 className="text-lg font-bold">路由规则与实时测试器</h1>
                <div className="grid grid-cols-3 gap-3">
                  {[
                    { id: 'bypass' as const, name: '绕过中国大陆', desc: '国内直连 · 海外走代理' },
                    { id: 'global' as const, name: '全局代理', desc: '全部流量经由代理节点' },
                    { id: 'direct' as const, name: '直连模式', desc: '全部流量直接访问目标' },
                  ].map((p) => (
                    <button
                      key={p.id}
                      onClick={() => setSelectedPreset(p.id)}
                      className={`p-4 rounded-xl border text-left transition ${surfaceCard}`}
                      style={selectedPreset === p.id ? { borderColor: accent.hex, backgroundColor: `${accent.hex}16` } : undefined}
                    >
                      <div className="text-sm font-semibold">{p.name}</div>
                      <div className="text-xs text-slate-400 mt-1">{p.desc}</div>
                    </button>
                  ))}
                </div>
                <div className={`p-4 rounded-xl border space-y-3 ${surfaceCard}`}>
                  <div className="text-sm font-semibold">实时规则测试器</div>
                  <div className="flex gap-2">
                    <input
                      value={ruleTarget}
                      onChange={(e) => setRuleTarget(e.target.value)}
                      className="flex-1 px-3 py-2 rounded-lg text-xs font-mono bg-[#0B0D12] border border-[#242A38] text-slate-100"
                      placeholder="输入域名或 IP，例如 chatgpt.com"
                    />
                    <button
                      onClick={runRuleTest}
                      className="px-4 py-2 rounded-lg text-xs font-semibold"
                      style={{ backgroundColor: accent.hex, color: '#0B0F16' }}
                    >
                      测试匹配
                    </button>
                  </div>
                  <div className="flex items-center justify-between p-3 rounded-lg bg-white/5 text-xs">
                    <span>命中规则：<strong>{ruleResult.rule}</strong></span>
                    <span className="px-2 py-0.5 rounded font-semibold" style={{ backgroundColor: `${accent.hex}22`, color: accent.hex }}>
                      {ruleResult.action}
                    </span>
                  </div>
                </div>
              </div>
            )}

            {nav === 'settings' && (
              <div className="space-y-4">
                <h1 className="text-lg font-bold">系统设置与 6 款主题色</h1>
                <div className={`p-5 rounded-xl border space-y-4 ${surfaceCard}`}>
                  <div className="text-sm font-semibold">主题强调色</div>
                  <div className="grid grid-cols-3 md:grid-cols-6 gap-2.5">
                    {ACCENTS.map((a, idx) => (
                      <button
                        key={a.id}
                        onClick={() => setAccentIdx(idx)}
                        className={`flex items-center justify-center gap-2 py-2.5 px-3 rounded-lg border text-xs font-semibold transition ${
                          idx === accentIdx ? '' : 'border-[#242A38] bg-white/5'
                        }`}
                        style={idx === accentIdx ? { borderColor: a.hex, backgroundColor: `${a.hex}22` } : undefined}
                      >
                        <span className="w-3 h-3 rounded-full" style={{ backgroundColor: a.hex }} />
                        {a.name}
                      </button>
                    ))}
                  </div>
                </div>
                <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                  <div className={`p-4 rounded-xl border ${surfaceCard}`}>
                    <div className="flex items-center gap-2 text-xs text-slate-400"><Cpu className="w-4 h-4" />内嵌核心</div>
                    <div className="text-base font-bold mt-1">sing-box 1.12</div>
                  </div>
                  <div className={`p-4 rounded-xl border ${surfaceCard}`}>
                    <div className="flex items-center gap-2 text-xs text-slate-400"><Shield className="w-4 h-4" />桌面窗口</div>
                    <div className="text-base font-bold mt-1">Viva 无边框 GPU 渲染</div>
                  </div>
                  <div className={`p-4 rounded-xl border ${surfaceCard}`}>
                    <div className="flex items-center gap-2 text-xs text-slate-400"><Globe className="w-4 h-4" />打包产物</div>
                    <div className="text-base font-bold mt-1">dist/veyra.exe (Windows)</div>
                  </div>
                </div>
              </div>
            )}

            {(nav === 'subscriptions' || nav === 'connections' || nav === 'logs' || nav === 'tools') && (
              <div className={`p-6 rounded-xl border space-y-3 ${surfaceCard}`}>
                <div className="flex items-center justify-between">
                  <h2 className="text-base font-bold flex items-center gap-2">
                    <RefreshCw className="w-4 h-4" style={{ color: accent.hex }} />
                    {navItems.find((i) => i.key === nav)?.label}
                  </h2>
                  <span className="text-xs text-slate-400 flex items-center gap-1">
                    完整功能已编译进 Go 原生客户端 <ChevronRight className="w-3.5 h-3.5" />
                  </span>
                </div>
                <p className="text-xs text-slate-400 leading-relaxed">
                  当前页面为浏览器同步预览；所有真实网络操作（HTTP 订阅拉取、并发 TCP 延迟测速、sing-box 活跃连接追踪与强制断开、WARP 端点优选与 AI/流媒体连通性探测）均已在纯 Go 原生桌面程序 <code className="font-mono text-slate-200">dist/veyra.exe</code> 与守护进程中完整实现。
                </p>
              </div>
            )}
          </main>
        </div>
      </div>

      {/* Command Palette Modal */}
      {cmdOpen && (
        <div className="fixed inset-0 bg-black/60 flex items-start justify-center pt-24 z-50" onClick={() => setCmdOpen(false)}>
          <div
            className={`w-full max-w-md rounded-xl border p-4 space-y-3 ${surfaceCard}`}
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between text-xs font-semibold">
              <span>快捷指令面板 (Ctrl+K)</span>
              <button onClick={() => setCmdOpen(false)} className="text-slate-400 hover:text-white"><X className="w-4 h-4" /></button>
            </div>
            <div className="space-y-1">
              {navItems.map((item) => (
                <button
                  key={item.key}
                  onClick={() => {
                    setNav(item.key);
                    setCmdOpen(false);
                  }}
                  className="w-full flex items-center justify-between px-3 py-2 rounded-lg text-xs hover:bg-white/10 transition"
                >
                  <span className="flex items-center gap-2">{item.icon}前往 {item.label}</span>
                  <ChevronRight className="w-3.5 h-3.5 text-slate-500" />
                </button>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

function TogglePill({
  label,
  active,
  color,
  dark,
  onClick,
}: {
  label: string;
  active: boolean;
  color: string;
  dark: boolean;
  onClick: () => void;
}) {
  return (
    <button
      onClick={onClick}
      className="flex items-center gap-2 px-2.5 py-1 rounded-lg border text-[11px] font-medium transition"
      style={{
        backgroundColor: active ? `${color}22` : dark ? '#14171F' : '#FFFFFF',
        borderColor: active ? `${color}80` : dark ? '#242A38' : '#E2E8F0',
        color: active ? (dark ? '#F8FAFC' : '#0F172A') : '#94A3B8',
      }}
    >
      <span>{label}</span>
      <span
        className="w-6 h-3.5 rounded-full p-0.5 flex items-center transition"
        style={{
          backgroundColor: active ? color : '#2B3140',
          justifyContent: active ? 'flex-end' : 'flex-start',
        }}
      >
        <span className="w-2.5 h-2.5 rounded-full bg-white" />
      </span>
    </button>
  );
}

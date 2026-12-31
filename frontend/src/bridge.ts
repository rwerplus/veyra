// Wails host bridge: local, typed methods only. No HTTP fallback, raw request
// forwarding, token exposure, browser persistence or simulated demo data.
export interface RuleList { tag: string; label: string; action: string; group: string; count: number }
export interface RuleLibrary { directory: string; updated: number; updating: boolean; applied: boolean; bundled?: boolean; error?: string; lists: RuleList[] }
export interface RuntimeStatus {
  app_build?: string
  rule_sets?: RuleLibrary
  running: boolean; connectivity_state?: string; connectivity_checked_at?: number; connectivity_latency_ms?: number; connectivity_detail?: string; active_profile_id: number; active_name: string;
  active_protocol: string; active_address: string; active_latency_ms: number;
  active_routing_id: number; routing_name: string; system_proxy: boolean;
  tun_split_active?: boolean; tun_enabled: boolean; tun_on_connect?: boolean; tun_state: string; windows_tun_access?: "admin" | "standard"; xray_tun_block?: string; kill_switch: boolean;
  allow_lan: boolean; mixed_port: number; core_type: string; core_version: string; transport_core?: string;
  core_external: boolean; core_mode: string; core_modes_available: boolean;
  core_stats_available: boolean; core_connection_available: boolean;
  started_at: number; upload_bytes: number; download_bytes: number;
  upload_rate_bps: number; download_rate_bps: number; active_conns: number;
}
export interface Settings {
  favorite_ids?: number[]
  mixed_listen_addr: string; mixed_port: number; allow_lan: boolean;
  lan_listen_addr: string; lan_port: number; lan_username: string; lan_password: string;
  theme_mode: string; visual_style: string; reduce_motion: boolean; accent_color: string;
  text_scale_percent: number; ui_font_mode: string; ui_font_family?: string; colorful_logo: boolean; expert_mode: boolean;
  subscription_user_agent: string; subscription_timeout_sec: number;
  test_mode: string; test_url: string; test_concurrency: number; test_timeout_sec: number;
  log_level: string; active_group_id: number; active_profile_id: number; active_routing_id: number;
  system_proxy_bypass: string[]; auto_set_system_proxy: boolean; start_hidden: boolean;
  disable_tray: boolean; skip_delete_confirm: boolean; minimize_to_tray_on_close: boolean;
  tun_stack: string; xray_interface?: string; tun_interface_name: string; dns_leak_protect: boolean; strict_route: boolean; ad_block_enabled: boolean;
  tun_fake_ip?: boolean; tun_fake_ip_exclude?: string[] | null;
  tun_parallel_dns?: boolean; tun_split_dns?: boolean; tun_auto_mtu?: boolean;
  ad_block_domains: string[]; tls_fragment_enabled: boolean; tls_fragment_range: string;
}
export interface Group {
  id: number; name: string; type: string; sort_order: number;
  sub_url: string; sub_auto_update_min: number; sub_use_proxy: boolean;
  sub_userinfo_raw: string; sub_last_updated_at: number; routing_profile_id?: number;
  created_at: number; updated_at: number;
}
export interface PingResult {profile_id:number;latency_ms:number;error?:string}
export interface Profile {
  id: number; group_id: number; name: string; protocol: string; core_type: string;
  address: string; port: number; config_json: string; latency_ms: number;
  speed_dl_bps: number; speed_ul_bps: number; country_code: string; sort_order: number;
  created_at: number; updated_at: number;
}
export interface RoutingProfile {
  id:number; name:string; is_preset:boolean; preset_source_url:string;
  final_outbound:string; dns_config_json:string; created_at:number; updated_at:number;
}
export interface RoutingRule {
  id:number; routing_profile_id:number; name:string; enabled:boolean; invert:boolean;
  sort_order:number; conditions_json:string; action:string;
}
export interface PolicyGroup {
  id:string; name:string; tag?:string; type:string; members:number[];
  selected?:number; outbounds?:string[]; default_outbound?:string;
  interrupt_exist_connections:boolean; url?:string; interval?:string;
  tolerance?:number; idle_timeout?:string;
}
export interface PolicyRule { kind:string; value:string; target:string }
export type SteamExit = "direct" | "proxy"
export interface SteamGroup {
  id:string; name:string; default_outbound:SteamExit; domain_suffixes:string[]; domains?:string[]
}
export interface PolicyDocument {
  revision:number; groups:PolicyGroup[]; rules:PolicyRule[]; default_target?:string
  steam?:Record<string,SteamExit>
}
export interface ActiveConnection {
  id:string; network:string; host:string; domain?:string; destination_ip?:string;
  process_path?:string; process_name?:string; inbound:string; outbound:string; rule:string;
  upload_bytes:number; download_bytes:number; started_at:number;
}
export interface LogEntry { timestamp:number; level:string; source:string; message:string }
export interface WARPResult {endpoint:string;latency_ms:number;reachable:boolean;error?:string}
export interface ServiceResult {name:string;url:string;category:string;status:string;latency_ms:number;detail:string}
export interface Snapshot {
  app_version:string; status_verified:boolean; status_error:string; capabilities:{tray:boolean;auto_start?:boolean; default_tun_name:string; resuming_tun_profile?:number};
  status:RuntimeStatus; settings:Settings; policy:PolicyDocument; steam_groups?:SteamGroup[];
  groups:Group[]; profiles:Profile[]; routing_profiles:RoutingProfile[]; routing_rules:RoutingRule[];
  connections:ActiveConnection[]; warp_results:WARPResult[]; service_results:ServiceResult[];
  logs:LogEntry[]; visible:boolean; last_error:string;
}
const METHODS = new Set([
  "Snapshot","LocalNetworkOptions","Quit","CloseWindow","FontFamilies","ClipboardText","CopyText","OpenJSONFile","SaveJSONFile","ExportGroupJSON","RefreshAll","RefreshConnections","ListLiveConnections","SetVisible","DismissError",
  "StartProfile","StopCore","CheckConnection","ToggleConnection","SetProxyMode","SelectRouting","UpdateSettings",
  "WindowsLoopbackStatus","SetWindowsLoopback","RestartForTUN",
  "ProfileForEdit","GroupForEdit","CopyProfileLink","RevealLANPassword","CopyLANPassword","SaveGroup","DeleteGroup","UpdateSubscription","ImportContent","PingProfiles","PingOne","SaveProfile","DeleteProfile",
  "SetAutoStart","SetFavorite","UpdateRuleSets","SearchRuleSet","SaveRoutingRule","ReorderRoutingRules","DeleteRoutingRule","TestRule","PreviewRoutingJSON","GetPolicy","SavePolicy",
  "CloseConnection","RefreshRecentLogs","ClearLocalLogs","ScanWARP","CheckServices",
  "CompareClients","CancelComparison",
  "ManagedCoreCatalog","CheckCoreRelease","InstallCore","NativeCoreConfig","SaveNativeCoreConfig","StartNativeCore",
  "SetNativeCoreMode","NativeRuleTargets","AssignNativeRule","AssignConnectionRule","ListBackups","CreateBackup","PreviewBackup","RestoreBackup",
  "CheckAppUpdate","DownloadAppUpdate","ResolveAppUpdate","ExportDiagnostics","BuiltinMihomoScript","MihomoProfileDraft","PreviewJS","ParseMihomoGroups",
  "ReplaceMihomoGroups","ImportMihomoGroupsJSON","ExportMihomoGroupsJSON","ImportPolicyJSON","ExportPolicyJSON","NativeJSON",
])
type NamedBridge = Record<string, (...args: unknown[]) => Promise<unknown>>
type Runtime = {
  WindowMinimise?: ()=>void;
  WindowToggleMaximise?: ()=>void;
  WindowIsMaximised?: ()=>Promise<boolean>;
  EventsOn?: (name:string,callback:(...args:unknown[])=>void)=>void|(()=>void);
  EventsOff?: (...names:string[])=>void;
}
declare global {
  interface Window {
    go?: { reactshell?: { Bridge?: NamedBridge } }
    runtime?: Runtime
  }
}
export async function invoke<T = void>(method:string,...args:unknown[]):Promise<T>{
  if (!METHODS.has(method)) throw new Error("不支持此本地操作")
  const host = window.go?.reactshell?.Bridge
  const fn = host?.[method]
  if (!fn) throw new Error("本地守护进程接口尚未就绪")
  return await fn.apply(host,args) as T
}
export function subscribe(name:"veyra:state"|"veyra:update-progress"|"veyra:benchmark",callback:(...args:unknown[])=>void):()=>void{
  const runtime=window.runtime
  const cleanup=runtime?.EventsOn?.(name,callback)
  return typeof cleanup==="function" ? cleanup : ()=>runtime?.EventsOff?.(name)
}
export function normalizeSnapshot(data:Snapshot):Snapshot {
  // Go nil slices legitimately marshal to null; make consumers safe without
  // manufacturing profiles, network status, or synthetic traffic.
  return {...data,groups:data.groups??[],profiles:data.profiles??[],
    routing_profiles:data.routing_profiles??[],routing_rules:data.routing_rules??[],
    connections:data.connections??[],warp_results:data.warp_results??[],service_results:data.service_results??[],
    logs:data.logs??[],
    policy:{...data.policy,groups:data.policy?.groups??[],rules:data.policy?.rules??[]}}
}

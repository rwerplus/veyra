import type { PolicyDocument, PolicyGroup, PolicyRule, Profile } from "@/bridge"

// An explicit local subset of the Mihomo template. No remote downloads, JS
// evaluation, fake-IP or unsupported balancing policies in the embedded engine.
export function builtinPolicy(p: PolicyDocument, profiles: Profile[]): PolicyDocument {
  const groups = [...p.groups]
  const rules = [...p.rules]
  const nodes = profiles.length <= 8 ? profiles.map((n) => "profile:" + n.id) : []
  const add = (id: string, name: string, outbounds: string[], auto = false) => {
    const key = "velora-" + id
    const existing = groups.find((g) => g.name === name || g.id === key)
    if (existing && (existing.id !== key || existing.name !== name))
      throw Error("已有同名或同 ID 的代理组，请先检查「" + name + "」")
    if (!existing) {
      const group: PolicyGroup = {
        id: key, name, members: [], interrupt_exist_connections: false, outbounds,
        type: auto ? "urltest" : "selector",
        ...(auto ? { url: "https://www.google.com/generate_204", interval: "5m", tolerance: 100 }
          : { default_outbound: outbounds[0] }),
      }
      groups.push(group)
    }
    return "group:" + key
  }
  const auto = nodes.length > 1 ? [add("test", "延迟选优", nodes, true)] : []
  const choice = add("choice", "节点选择", ["proxy", ...auto, ...nodes, "direct"])
  const direct = add("direct", "全局直连", ["direct", choice, ...auto, ...nodes])
  const via = [choice, ...auto, direct, ...nodes]
  add("google", "谷歌服务", via)
  add("media", "国外媒体", via)
  add("telegram", "电报消息", via)
  add("microsoft", "微软服务", [direct, choice, ...auto, ...nodes])
  add("apple", "苹果服务", via)
  const rest = add("rest", "漏网之鱼", via)
  const append = (kind: string, value: string) => {
    if (!rules.some((r) => r.kind === kind && r.value.toLowerCase() === value)) {
      const rule: PolicyRule = { kind, value, target: choice }
      rules.push(rule)
    }
  }
  for (const domain of ["googleapis.cn", "gstatic.com", "xn--ngstr-lra8j.com", "github.io"])
    append("domain_suffix", domain)
  append("domain", "v2rayse.com")
  return { ...p, groups, rules, default_target: p.default_target || rest }
}

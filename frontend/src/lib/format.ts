export const bytes = (value: number) => {
  const v = Number.isFinite(value) ? Math.max(0, value) : 0
  const units = ["B", "KB", "MB", "GB", "TB"]
  let n = v
  let i = 0
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024
    i++
  }
  return n.toLocaleString("zh-CN", { maximumFractionDigits: i ? 1 : 0 }) + " " + units[i]
}

export const rate = (n: number) => bytes(n) + "/s"

export const latency = (n: number) => (n < 0 ? "未测试" : n === 0 ? "失败" : n + " ms")

export const cleanIPCError = (error: unknown, fallback = "本地操作未完成") =>
  (typeof error === "string" ? error : error instanceof Error ? error.message : fallback)
    .replace(/^ipc (?:POST|GET) \/v1\/[\w/-]+ \(\d{3}\):\s*/i, "")

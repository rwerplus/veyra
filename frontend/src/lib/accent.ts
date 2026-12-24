const accents: Record<string, [string, string]> = {
  graphite: ["#303236", "#e5e5e6"],
  cyan: ["#0284c7", "#38bdf8"],
  emerald: ["#059669", "#34d399"],
  blue: ["#2563eb", "#60a5fa"],
  amber: ["#d97706", "#fbbf24"],
  rose: ["#e11d48", "#fb7185"],
  violet: ["#6d28d9", "#a78bfa"],
}

export function applyAccent(el: HTMLElement, id: string | undefined, dark: boolean) {
  const name = id && Object.hasOwn(accents, id) ? id : "graphite"
  el.dataset.accent = name
  el.style.setProperty("--brand", accents[name][dark ? 1 : 0])
}

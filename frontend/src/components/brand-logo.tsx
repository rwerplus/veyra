import { useId } from "react"
import type { Snapshot } from "@/bridge"

type BrandState = "disconnected" | "connecting" | "fast" | "normal" | "slow"

const CAT_SILHOUETTE =
  "M 51.2 24.0 C 50.8 24.1 50.1 24.7 49.8 25.2 C 49.4 25.8 49.3 26.4 49.1 27.3 C 48.6 30.9 48.0 38.3 46.7 46.3 C 45.1 55.8 41.0 76.2 39.8 83.5 C 39.4 85.7 39.4 86.9 39.5 88.9 C 39.7 90.8 40.7 94.3 40.8 95.0 C 40.8 95.3 40.6 95.5 40.4 95.6 C 40.2 95.7 39.2 96.0 38.8 95.9 C 38.4 95.9 36.9 95.3 35.9 94.6 C 34.8 93.9 33.5 92.9 32.6 91.8 C 31.7 90.7 31.0 89.3 30.5 88.2 C 30.1 87.1 30.0 86.4 29.9 85.2 C 29.8 83.9 29.6 82.6 30.0 80.8 C 30.6 78.5 32.8 73.9 33.2 72.1 C 33.4 71.3 33.0 70.5 32.7 70.2 C 32.4 69.8 30.6 68.6 30.1 68.5 C 29.7 68.3 28.8 68.3 28.1 68.7 C 27.3 69.1 26.3 69.6 25.7 70.7 C 24.8 72.4 23.4 75.7 22.9 78.5 C 22.4 81.3 22.3 84.6 22.7 87.2 C 23.1 89.8 24.1 92.1 25.0 94.0 C 26.0 95.8 27.3 97.0 28.4 98.1 C 29.5 99.2 30.4 99.9 31.7 100.7 C 33.1 101.5 34.7 102.3 36.4 102.9 C 38.0 103.4 39.3 103.9 41.5 104.0 C 48.4 104.2 69.0 104.4 76.9 104.4 C 81.5 104.4 85.3 104.2 87.8 103.9 C 89.5 103.7 90.4 103.5 91.8 102.8 C 93.2 102.1 94.8 101.0 96.1 99.8 C 97.3 98.6 98.5 97.0 99.2 95.6 C 100.0 94.2 100.3 93.1 100.6 91.7 C 100.9 90.3 101.2 89.2 100.9 87.4 C 99.8 80.0 95.7 58.5 94.0 48.0 C 92.4 38.8 91.2 28.1 90.8 25.9 C 90.5 24.8 89.2 24.2 88.8 24.1 C 88.5 24.0 87.6 24.2 87.0 24.7 C 85.5 26.1 81.2 30.7 79.6 32.1 C 79.0 32.7 78.8 33.1 77.9 33.1 C 76.2 33.2 72.1 32.4 69.6 32.4 C 67.1 32.4 64.7 33.2 63.2 33.1 C 62.0 33.0 61.5 32.5 60.6 31.6 C 59.0 30.2 55.6 26.1 54.0 24.8 C 53.0 24.1 51.6 24.0 51.2 24.0 Z"

const NOSE_PATH =
  "M 67.8 52.1 Q 67.8 51.5 68.5 51.5 L 71.7 51.5 Q 72.4 51.5 72.4 52.1 Q 72.4 52.9 70.6 54.3 Q 70.1 54.7 69.6 54.3 Q 67.8 52.9 67.8 52.1 Z"

const COLOR_GRADIENTS: Record<BrandState, [string, string]> = {
  fast: ["#34D399", "#06B6D4"],
  normal: ["#38BDF8", "#7C3AED"],
  connecting: ["#38BDF8", "#2563EB"],
  slow: ["#FBBF24", "#F97316"],
  disconnected: ["#64748B", "#475569"],
}

function resolveState(snapshot: Snapshot | null, pending: string): BrandState {
  if (pending === "连接节点" || pending === "切换节点") return "connecting"
  const s = snapshot?.status
  const verified = snapshot?.status_verified === true
  if (!verified || !s?.running) return "disconnected"
  const latency = s.active_latency_ms || 0
  if (latency > 0 && latency < 120) return "fast"
  if (latency >= 260) return "slow"
  return "normal"
}

function FaceExpression({ state, color }: { state: BrandState; color: string }) {
  switch (state) {
    case "fast":
      return (
        <>
          <path d="M 55.6 49.0 Q 59.0 44.2 62.4 49.0" fill="none" stroke={color} strokeWidth={3.6} strokeLinecap="round" />
          <path d="M 77.8 49.0 Q 81.2 44.2 84.6 49.0" fill="none" stroke={color} strokeWidth={3.6} strokeLinecap="round" />
          <path d={NOSE_PATH} fill={color} />
          <path d="M 64.8 56.8 Q 70.1 61.8 75.4 56.8" fill="none" stroke={color} strokeWidth={3.4} strokeLinecap="round" />
        </>
      )
    case "normal":
      return (
        <>
          <circle cx={59.1} cy={48.2} r={3.6} fill={color} />
          <circle cx={81.1} cy={48.2} r={3.6} fill={color} />
          <path d={NOSE_PATH} fill={color} />
          <line x1={66.2} y1={57.9} x2={74.0} y2={57.9} stroke={color} strokeWidth={3.4} strokeLinecap="round" />
        </>
      )
    case "connecting":
      return (
        <>
          <circle cx={59.0} cy={48.0} r={3.6} fill={color} />
          <circle cx={81.2} cy={48.0} r={3.6} fill={color} />
          <path d={NOSE_PATH} fill={color} />
          <ellipse cx={70.1} cy={59.3} rx={2.7} ry={3.2} fill="none" stroke={color} strokeWidth={3.4} />
        </>
      )
    case "slow":
      return (
        <>
          <path d="M 55.8 47.6 Q 59.0 49.6 62.2 47.8" fill="none" stroke={color} strokeWidth={3.6} strokeLinecap="round" />
          <path d="M 78.0 47.8 Q 81.2 49.6 84.4 47.6" fill="none" stroke={color} strokeWidth={3.6} strokeLinecap="round" />
          <path d={NOSE_PATH} fill={color} />
          <path d="M 65.2 59.5 Q 70.1 55.2 75.0 59.5" fill="none" stroke={color} strokeWidth={3.4} strokeLinecap="round" />
        </>
      )
    case "disconnected":
    default:
      return (
        <>
          <path d="M 55.2 48.0 Q 59.0 50.2 62.8 48.0" fill="none" stroke={color} strokeWidth={3.6} strokeLinecap="round" />
          <path d="M 77.4 48.0 Q 81.2 50.2 85.0 48.0" fill="none" stroke={color} strokeWidth={3.6} strokeLinecap="round" />
          <path d={NOSE_PATH} fill={color} />
          <line x1={66.2} y1={58.0} x2={74.0} y2={58.0} stroke={color} strokeWidth={3.4} strokeLinecap="round" />
        </>
      )
  }
}

export function BrandLogo({ snapshot, pending }: { snapshot: Snapshot | null; pending: string }) {
  const gradId = useId()
  const state = resolveState(snapshot, pending)
  const colorful = snapshot?.settings.colorful_logo !== false
  const [startColor, endColor] = COLOR_GRADIENTS[state]
  const catFill = colorful ? "#FFFFFF" : "var(--brand-cat-fill)"
  const faceColor = colorful ? "#1E293B" : "var(--brand-face-fill)"

  return (
    <svg
      viewBox="0 0 128 128"
      className="brand-image"
      data-state={state}
      data-colorful={colorful ? "true" : "false"}
      aria-hidden="true"
    >
      <defs>
        <linearGradient id={gradId} x1="0%" y1="0%" x2="100%" y2="100%">
          <stop offset="0%" style={{ stopColor: colorful ? startColor : "var(--brand-tile-start)" }} />
          <stop offset="100%" style={{ stopColor: colorful ? endColor : "var(--brand-tile-end)" }} />
        </linearGradient>
      </defs>
      <rect x={2} y={2} width={124} height={124} rx={34} ry={34} fill={`url(#${gradId})`} />
      <rect
        x={3}
        y={3}
        width={122}
        height={122}
        rx={33}
        ry={33}
        fill="none"
        stroke="rgba(255,255,255,0.22)"
        strokeWidth={2}
      />
      <path d={CAT_SILHOUETTE} fill={catFill} />
      <FaceExpression state={state} color={faceColor} />
    </svg>
  )
}

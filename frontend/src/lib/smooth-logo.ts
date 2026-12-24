// Keep the original SVG as the fallback. Supply one supersampled bitmap per
// physical size so Chromium need not approximate subpixel curves at 28–43px.
export function smoothLogo(element: HTMLImageElement, svg: string) {
  const source = new Image()
  let previous = 0
  const paint = () => {
    if (!source.naturalWidth) return
    const pixels = Math.round(element.getBoundingClientRect().width * window.devicePixelRatio)
    if (pixels < 1 || pixels === previous || pixels > 512) return
    const canvas = document.createElement("canvas")
    const high = document.createElement("canvas")
    canvas.width = canvas.height = pixels
    high.width = high.height = pixels * 4
    const ctx = canvas.getContext("2d")
    const detail = high.getContext("2d")
    if (!ctx || !detail) return
    detail.drawImage(source, 0, 0, high.width, high.height)
    ctx.imageSmoothingEnabled = true
    ctx.imageSmoothingQuality = "high"
    ctx.drawImage(high, 0, 0, pixels, pixels)
    element.srcset = canvas.toDataURL() + " 1x"
    previous = pixels
  }
  source.onload = paint
  source.src = svg
  const observer = new ResizeObserver(paint)
  observer.observe(element, { box: "device-pixel-content-box" })
  window.addEventListener("resize", paint)
  return () => {
    source.onload = null
    observer.disconnect()
    window.removeEventListener("resize", paint)
    element.removeAttribute("srcset")
  }
}

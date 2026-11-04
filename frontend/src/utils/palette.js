export const PAL = {
  surface: '#ffffff',
  surface2: '#f5f6f8',
  text: '#1f2329',
  text2: '#4e5969',
  muted: '#86909c',
  grid: '#e5e6eb',
  axis: '#c9cdd4',
  s1: '#3370ff',
  s2: '#d95926',
  s3: '#00a870',
  s4: '#c98500',
  good: '#00a870',
  warning: '#ff7d00',
  critical: '#f53f3f',
}

export const FONT = '-apple-system, "Segoe UI", "Microsoft YaHei", system-ui, sans-serif'

export function lighten(hex, amt) {
  const n = parseInt(hex.slice(1), 16)
  const ch = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((c) =>
    Math.min(255, Math.round(c + 255 * amt)).toString(16).padStart(2, '0'),
  )
  return '#' + ch.join('')
}

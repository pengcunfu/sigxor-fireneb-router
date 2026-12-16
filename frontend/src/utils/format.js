const U = '\u00A0' // 数字与单位之间不换行

export function fmtInt(n) {
  return (n ?? 0).toLocaleString('zh-CN')
}

function trimZero(s) {
  return s.replace(/\.0$/, '')
}

export function fmtCompact(n) {
  n = n ?? 0
  if (n >= 1e6) return trimZero((n / 1e6).toFixed(1)) + 'M'
  if (n >= 1e4) return trimZero((n / 1e3).toFixed(1)) + 'k'
  return fmtInt(n)
}

export function fmtTokens(n) {
  n = n ?? 0
  if (n >= 1e6) return (n / 1e6).toFixed(2) + 'M'
  if (n >= 1e4) return (n / 1e3).toFixed(1) + 'k'
  return fmtInt(n)
}

/** 大数 Token 用「亿」压缩：≥1 亿时显示为 1.23 亿，否则保持千分位。 */
export function fmtTokenCN(n) {
  n = n ?? 0
  if (Math.abs(n) >= 1e8) {
    return (n / 1e8).toFixed(2).replace(/\.?0+$/, '') + U + '亿'
  }
  return fmtInt(n)
}

export function fmtMs(n) {
  n = n ?? 0
  if (n < 1000) return n + U + 'ms'
  if (n < 60000) return (n / 1000).toFixed(1) + U + 's'
  return (n / 60000).toFixed(1) + U + 'min'
}

/**
 * 金额展示：最多保留 2 位小数（不足 1 时 4 位，极小时 6 位），
 * 不强制补零，例如 1 显示为 1，而不是 1.00。
 *
 * 币种只做展示，换算由使用者按价格表自行处理。
 */
export function fmtMoney(n, currency = 'CNY') {
  n = Number(n ?? 0)
  if (!Number.isFinite(n)) n = 0
  const c = String(currency || '').toUpperCase()
  const symbol = c === 'CNY' || c === 'RMB' ? '¥' : c === 'USD' ? '$' : c ? c + U : ''
  const abs = Math.abs(n)
  const digits = abs > 0 && abs < 0.01 ? 6 : abs < 1 ? 4 : 2
  return (
    symbol +
    n.toLocaleString('zh-CN', {
      minimumFractionDigits: 0,
      maximumFractionDigits: digits,
    })
  )
}

export function fmtBytes(n) {
  n = n ?? 0
  if (n < 1024) return n + U + 'B'
  if (n < 1048576) return (n / 1024).toFixed(1) + U + 'KB'
  return (n / 1048576).toFixed(1) + U + 'MB'
}

export function fmtTime(iso) {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '-'
  const p = (x) => String(x).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

/** 表格用短 time：当天只显示 HH:mm:ss，否则 MM-DD HH:mm */
export function fmtTimeShort(iso) {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '-'
  const p = (x) => String(x).padStart(2, '0')
  const now = new Date()
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate()
  if (sameDay) return `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

export function fmtMsShort(n) {
  n = n ?? 0
  if (n < 1000) return n + 'ms'
  if (n < 60000) return (n / 1000).toFixed(1) + 's'
  return (n / 60000).toFixed(1) + 'm'
}

/**
 * Token 生成速度：输出 Token ÷ 生成耗时。
 * 生成耗时通常取「总耗时 - 首字耗时」，拿不到或无效时由调用方传入总耗时。
 * 没有输出 Token 或耗时无效时返回空串。
 */
export function fmtTokenSpeed(tokens, ms) {
  tokens = tokens ?? 0
  ms = ms ?? 0
  if (tokens <= 0 || ms <= 0) return ''
  const tps = tokens / (ms / 1000)
  if (!Number.isFinite(tps) || tps <= 0) return ''
  const digits = tps >= 100 ? 0 : tps >= 10 ? 1 : 2
  return tps.toFixed(digits) + U + 'tok/s'
}

export function pct(part, whole) {
  if (!whole) return '0%'
  return ((part / whole) * 100).toFixed(part / whole < 0.01 ? 2 : 1) + '%'
}

/**
 * 缓存命中率：缓存读 / (输入 + 缓存读 + 缓存写)。
 *
 * 统计口径里 input_tokens 已扣除缓存命中，三项相加就是本次提示的总输入。
 * 没有输入 token 时返回空串，由调用方决定是否展示。
 */
export function fmtCacheRate(read, total) {
  read = read ?? 0
  total = total ?? 0
  if (total <= 0) return ''
  const rate = (read / total) * 100
  if (rate <= 0) return '0%'
  if (rate < 0.1) return '<0.1%'
  return trimZero(rate.toFixed(1)) + '%'
}

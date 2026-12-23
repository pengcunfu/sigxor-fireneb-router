import { loadAbout } from './about'

const API = '/dashboard/api'
const TOKEN_STORAGE_KEY = 'fireneb.admin-token'

/** 管理令牌失效时广播，应用层收到后重新弹出登录页。 */
export const ADMIN_REQUIRED_EVENT = 'fireneb:admin-required'

function readStoredToken() {
  try {
    return localStorage.getItem(TOKEN_STORAGE_KEY) || ''
  } catch {
    return ''
  }
}

let adminToken = readStoredToken()

/**
 * 设置 Web 版管理令牌。
 *
 * 桌面版不配置令牌，这里始终为空；Web 部署时由登录页写入，
 * 之后所有面板 API 请求都会自动带上。
 */
export function setAdminToken(token) {
  adminToken = String(token || '').trim()
  try {
    if (adminToken) localStorage.setItem(TOKEN_STORAGE_KEY, adminToken)
    else localStorage.removeItem(TOKEN_STORAGE_KEY)
  } catch {
    // 隐私模式或存储被禁用时无法持久化，本次会话内仍然有效。
  }
}

export function getAdminToken() {
  return adminToken
}

async function request(path, options = {}) {
  const res = await fetch(API + path, {
    cache: 'no-store',
    ...options,
    headers: {
      ...(options.body ? { 'Content-Type': 'application/json' } : {}),
      ...(adminToken ? { 'X-Admin-Token': adminToken } : {}),
      ...options.headers,
    },
  })
  // 空列表在 Go 侧可能编成 JSON null，这里统一兜住。
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    const msg = data && typeof data === 'object' && !Array.isArray(data) ? data.error : null
    const err = new Error(msg || `HTTP ${res.status}`)
    err.status = res.status
    err.code = data && typeof data === 'object' && !Array.isArray(data) ? data.code : undefined
    if (err.code === 'admin_token_required') {
      window.dispatchEvent(new CustomEvent(ADMIN_REQUIRED_EVENT))
    }
    throw err
  }
  if (data && typeof data === 'object' && !Array.isArray(data) && data.error) {
    const err = new Error(data.error)
    err.code = data.code
    throw err
  }
  return data
}

/**
 * 查询面板是否需要管理令牌登录。
 *
 * 旧后端没有该接口时返回 404，调用方应视为无需登录。
 */
export function fetchSession() {
  return request('/session')
}

export function fetchStats(params = {}) {
  const q = new URLSearchParams()
  Object.entries(params).forEach(([k, v]) => {
    if (v != null && v !== '') q.set(k, v)
  })
  const qs = q.toString()
  return request('/stats' + (qs ? `?${qs}` : ''))
}

/**
 * 订阅统计更新，并在推送不可用时自动回退轮询。
 *
 * 三种通道按优先级选择：
 *   1. Wails 事件（桌面窗口）：内嵌窗口的 AssetServer 会缓冲 SSE 响应，只能走事件；
 *   2. SSE（浏览器）：服务端每写入一条调用记录推一个事件；
 *   3. 轮询：独立 `web` 命令没有运行中的 recorder，SSE 不可用，退回定时拉取。
 *
 * onUpdate 在连接建立后立即调用一次，之后有新数据时触发。返回的 close 会清理全部通道。
 */
export function watchStats(onUpdate, { pollInterval = 10000, timeout = 4000 } = {}) {
  let closed = false
  let es = null
  let stopWails = null
  let pollTimer = null
  let ready = false
  let readyTimer = null

  const fire = () => {
    if (!closed) onUpdate()
  }

  const startPolling = () => {
    if (closed || pollTimer) return
    // 回退到轮询时先立即拉一次，避免首屏空等一个轮询周期。
    if (!ready) {
      ready = true
      fire()
    }
    pollTimer = setInterval(fire, pollInterval)
  }

  const close = () => {
    if (closed) return
    closed = true
    if (typeof stopWails === 'function') stopWails()
    else if (stopWails) window.runtime?.EventsOff?.('fireneb:stats-updated')
    stopWails = null
    es?.close()
    es = null
    if (pollTimer) clearInterval(pollTimer)
    pollTimer = null
    if (readyTimer) clearTimeout(readyTimer)
  }

  // 1. 桌面窗口：Wails 事件。
  if (typeof window !== 'undefined' && window.runtime?.EventsOn) {
    stopWails = window.runtime.EventsOn('fireneb:stats-updated', fire)
    fire()
    return { mode: 'wails', close }
  }

  // 2. 浏览器：SSE。连接失败或迟迟等不到 ready 时回退轮询。
  if (typeof EventSource === 'function') {
    try {
      es = new EventSource('/dashboard/api/stream')
      es.addEventListener('ready', () => {
        ready = true
        if (readyTimer) {
          clearTimeout(readyTimer)
          readyTimer = null
        }
        fire()
      })
      es.addEventListener('stats', fire)
      es.onerror = () => {
        // 连接建立前就失败（独立 web 模式、服务端未启用推送）：直接用轮询。
        if (!ready) {
          es?.close()
          es = null
          if (readyTimer) {
            clearTimeout(readyTimer)
            readyTimer = null
          }
          startPolling()
        }
        // 已建立过连接则交给 EventSource 自动重连。
      }
      readyTimer = setTimeout(() => {
        if (!ready) {
          es?.close()
          es = null
          startPolling()
        }
      }, timeout)
      return { mode: 'sse', close }
    } catch {
      es = null
    }
  }

  // 3. 兜底轮询。
  startPolling()
  return { mode: 'poll', close }
}

export function fetchCalls(params = {}) {
  const q = new URLSearchParams()
  Object.entries(params).forEach(([k, v]) => {
    if (v != null && v !== '') q.set(k, String(v))
  })
  const qs = q.toString()
  return request('/calls' + (qs ? `?${qs}` : '')).then((data) => (Array.isArray(data) ? data : []))
}

/** 拉取调用筛选下拉框的可选值（按时间范围汇总）。 */
export function fetchCallFacets(params = {}) {
  const q = new URLSearchParams()
  Object.entries(params).forEach(([k, v]) => {
    if (v != null && v !== '') q.set(k, String(v))
  })
  const qs = q.toString()
  return request('/calls/facets' + (qs ? `?${qs}` : ''))
}

/** 分页拉取调用记录，返回 { calls, total }。 */
export function fetchCallPage(params = {}) {
  const q = new URLSearchParams({ with_total: '1' })
  Object.entries(params).forEach(([k, v]) => {
    if (v != null && v !== '') q.set(k, String(v))
  })
  return request('/calls?' + q.toString()).then((data) => {
    if (Array.isArray(data)) return { calls: data, total: data.length }
    return {
      calls: Array.isArray(data?.calls) ? data.calls : [],
      total: Number(data?.total) || 0,
    }
  })
}

/** 按记录 id 拉取请求 / 响应详情；详情超过保留期时接口返回 404。 */
export function fetchCallDetail(id) {
  const q = new URLSearchParams({ id: String(id) })
  return request('/call?' + q.toString())
}

export function fetchModels() {
  return request('/models')
}

export function setDefaultModel(model) {
  return request('/model', {
    method: 'POST',
    body: JSON.stringify({ model: model || '' }),
  })
}

export function fetchAbout() {
  return loadAbout(request)
}

/** 读取随二进制内嵌的更新日志 Markdown 原文。 */
export function fetchChangelog() {
  return request('/changelog').then((data) =>
    data && typeof data.markdown === 'string' ? data.markdown : '',
  )
}

/** 读取随二进制内嵌的版权与第三方组件声明原文。 */
export function fetchNotice() {
  return request('/notice').then((data) =>
    data && typeof data.text === 'string' ? data.text : '',
  )
}

export function fetchConfig() {
  return request('/config')
}

export function saveConfig(body) {
  return request('/config', {
    method: 'PUT',
    body: JSON.stringify(body),
  })
}

/** 读取独立的计费规则文件 pricing.json。 */
export function fetchPricing() {
  return request('/pricing')
}

/** 保存计费规则到 pricing.json，立即生效。 */
export function savePricing(body) {
  return request('/pricing', {
    method: 'PUT',
    body: JSON.stringify(body),
  })
}

/** 在系统文件管理器中定位 pricing.json。 */
export function revealPricingFile() {
  return request('/pricing/reveal', { method: 'POST' })
}

/** 为某个模型绑定计费规则名称（空字符串表示解除绑定）。 */
export function setModelPricing(model, pricing) {
  return request('/model-pricing', {
    method: 'PUT',
    body: JSON.stringify({ model, pricing: pricing || '' }),
  })
}

/**
 * 在系统文件管理器中定位 config.json。
 *
 * 桌面版与浏览器版都可用（只允许本机请求）；远程部署的面板会返回 403。
 */
export function revealConfigFile() {
  return request('/config/reveal', { method: 'POST' })
}

export function fetchAutostart() {
  return request('/autostart')
}

export function setAutostart(enabled) {
  return request('/autostart', {
    method: 'POST',
    body: JSON.stringify({ enabled: !!enabled }),
  })
}

export function fetchKeys() {
  return request('/keys')
}

export function createKey(payload) {
  return request('/keys', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export function revokeKey(id) {
  return request(`/keys/${encodeURIComponent(id)}/revoke`, { method: 'POST' })
}

/** 用指定凭证向本地代理发一次 chat completions 测试请求。 */
export function runKeyTest(payload) {
  return request('/keys/test', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

/**
 * 开启或关闭强制凭证校验。开关写进 config.json，代理无需重启即可生效。
 */
export function setKeyEnforcement(requireKey) {
  return request('/keys/enforcement', {
    method: 'PUT',
    body: JSON.stringify({ require_key: requireKey }),
  })
}

export function fetchAgentConfigs() {
  return request('/agent-configs')
}

export function fetchAgentConfig(target, file) {
  return request(`/agent-configs/${encodeURIComponent(target)}/${encodeURIComponent(file)}`)
}

export function saveAgentConfig(target, file, content) {
  return request(`/agent-configs/${encodeURIComponent(target)}/${encodeURIComponent(file)}`, {
    method: 'PUT',
    body: JSON.stringify({ content }),
  })
}

export function fetchAgentSetup(target) {
  return request(`/agent-setup/${encodeURIComponent(target)}`)
}

export function applyAgentSetup(target) {
  return request(`/agent-setup/${encodeURIComponent(target)}/apply`, { method: 'POST' })
}

export function restoreAgentSetup(target) {
  return request(`/agent-setup/${encodeURIComponent(target)}/restore`, { method: 'POST' })
}

import { loadAbout } from './about'

const API = '/dashboard/api'

async function request(path, options = {}) {
  const res = await fetch(API + path, {
    cache: 'no-store',
    ...options,
    headers: {
      ...(options.body ? { 'Content-Type': 'application/json' } : {}),
      ...options.headers,
    },
  })
  // 空列表在 Go 侧可能编成 JSON null，这里统一兜住。
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    const msg = data && typeof data === 'object' && !Array.isArray(data) ? data.error : null
    throw new Error(msg || `HTTP ${res.status}`)
  }
  if (data && typeof data === 'object' && !Array.isArray(data) && data.error) {
    throw new Error(data.error)
  }
  return data
}

export function fetchStats(params = {}) {
  const q = new URLSearchParams()
  Object.entries(params).forEach(([k, v]) => {
    if (v != null && v !== '') q.set(k, v)
  })
  const qs = q.toString()
  return request('/stats' + (qs ? `?${qs}` : ''))
}

export function fetchCalls(params = {}) {
  const q = new URLSearchParams()
  Object.entries(params).forEach(([k, v]) => {
    if (v != null && v !== '') q.set(k, String(v))
  })
  const qs = q.toString()
  return request('/calls' + (qs ? `?${qs}` : '')).then((data) => (Array.isArray(data) ? data : []))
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

export function fetchConfig() {
  return request('/config')
}

export function saveConfig(body) {
  return request('/config', {
    method: 'PUT',
    body: JSON.stringify(body),
  })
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

import { GetAbout } from '../../wailsjs/go/main/App'

export const DEFAULT_ABOUT = {
  name: 'SigXorRouter 燧岚路由',
  version: 'dev',
  tagline: '本地多协议代理',
  website: 'https://fireneb.com',
  email: 'contact@fireneb.com',
}

export function normalizeAbout(data) {
  if (!data || typeof data !== 'object') return null
  const version = data.version
  if (version == null || String(version).trim() === '') return null
  return {
    name: data.name || DEFAULT_ABOUT.name,
    version: String(version),
    release_date: data.release_date || '',
    tagline: data.tagline || DEFAULT_ABOUT.tagline,
    website: data.website || DEFAULT_ABOUT.website,
    email: data.email || DEFAULT_ABOUT.email,
  }
}

/** HTTP 失败或旧二进制无 /about 时，回退 Wails 绑定或默认 dev。 */
export async function loadAbout(requestFn) {
  try {
    const data = await requestFn('/about')
    const info = normalizeAbout(data)
    if (info) return info
  } catch {
    /* HTTP */
  }
  try {
    if (typeof GetAbout === 'function') {
      const info = normalizeAbout(await GetAbout())
      if (info) return info
    }
  } catch {
    /* 非 Wails 环境 */
  }
  return { ...DEFAULT_ABOUT }
}

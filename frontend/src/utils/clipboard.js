/**
 * 复制文本到剪贴板。
 *
 * 桌面壳（Wails）里 navigator.clipboard 不一定可用，
 * 这里退回 textarea + execCommand，保证两种窗口都能复制。
 */
export async function copyText(text) {
  const value = String(text ?? '')
  if (!value) return false
  try {
    if (navigator.clipboard && (window.isSecureContext || window.runtime)) {
      await navigator.clipboard.writeText(value)
      return true
    }
  } catch {
    // 继续走兜底方案
  }
  try {
    const ta = document.createElement('textarea')
    ta.value = value
    ta.setAttribute('readonly', '')
    ta.style.position = 'fixed'
    ta.style.top = '-1000px'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(ta)
    return ok
  } catch {
    return false
  }
}

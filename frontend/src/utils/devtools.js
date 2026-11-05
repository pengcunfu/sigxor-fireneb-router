import { ElMessage } from 'element-plus'

/** 桌面版打开 WebView2 开发者工具；浏览器访问面板时不可用。 */
export async function openDevTools() {
  const open = window.go?.main?.App?.OpenDevTools
  if (!open) {
    ElMessage.warning('开发者工具仅在 Wails 桌面版可用')
    return
  }
  try {
    await open()
  } catch (e) {
    ElMessage.error('无法打开开发者工具：' + (e?.message || e))
  }
}

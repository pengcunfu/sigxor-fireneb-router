<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Cpu, DataAnalysis, Document, Key, List, Setting } from '@element-plus/icons-vue'
import StatsView from './views/StatsView.vue'
import CallsView from './views/CallsView.vue'
import KeysView from './views/KeysView.vue'
import AgentConfigView from './views/AgentConfigView.vue'
import SettingsView from './views/SettingsView.vue'
import AboutView from './views/AboutView.vue'
import {
  ADMIN_REQUIRED_EVENT,
  fetchAbout,
  fetchModels,
  fetchSession,
  getAdminToken,
  setAdminToken,
  setDefaultModel,
} from './api'
import { ElMessage } from 'element-plus'

const messageConfig = { placement: 'bottom', offset: 24 }
const page = ref('stats')
const modelState = ref({ current: '', models: [], window: {}, auto_model: 'auto' })
const modelLoading = ref(false)
const modelOpen = ref(false)
const menuOpen = ref(false)
const updatedAt = ref('')
const appVersion = ref('…')

// Web 部署启用管理令牌时，未登录前不挂载面板，避免子组件请求全部 401。
const authChecked = ref(false)
const needsLogin = ref(false)
const tokenInput = ref('')
const tokenError = ref('')
const tokenLoading = ref(false)

const pageTitle = computed(() => {
  if (page.value === 'calls') return '最近调用'
  if (page.value === 'keys') return '访问凭证'
  if (page.value === 'claude') return 'Claude Code 配置'
  if (page.value === 'codex') return 'Codex 配置'
  if (page.value === 'settings') return '设置'
  if (page.value === 'about') return '关于'
  return '调用统计'
})

const modelOptions = computed(() => [
  { label: '按时段自动路由', value: '' },
  ...(modelState.value.models || []).map((m) => ({
    value: m.name,
    label: m.upstream_model
      ? `${m.name} → ${m.upstream_model}（${m.provider}）`
      : `${m.name}（${m.provider}）`,
  })),
])

const currentModelLabel = computed(() => {
  const cur = modelState.value.current || ''
  if (!cur) return '按时段自动路由'
  const hit = modelOptions.value.find((o) => o.value === cur)
  return hit ? hit.label : cur
})

const routeText = computed(() => {
  const cur = modelState.value.current || ''
  const win = modelState.value.window || {}
  if (cur) {
    return `当前路由：<b>默认模型 ${cur}</b> —— auto 请求直连该模型，客户端显式写死的模型名不受影响。`
  }
  return `当前路由：<b>按时段自动路由</b> → ${win.name || '空闲'}（${win.provider || '-'}）。可在上方选择模型，改写 config.json 后 auto 请求立即直连。`
})

async function loadModels() {
  modelLoading.value = true
  try {
    modelState.value = await fetchModels()
  } catch (e) {
    ElMessage.error('模型列表不可用：' + e.message)
  } finally {
    modelLoading.value = false
  }
}

async function chooseModel(val) {
  modelOpen.value = false
  if ((modelState.value.current || '') === (val || '')) return
  await onModelChange(val)
}

async function onModelChange(val) {
  modelLoading.value = true
  try {
    modelState.value = await setDefaultModel(val)
    ElMessage.success(val ? `已切换到 ${val}` : '已恢复按时段自动路由')
  } catch (e) {
    ElMessage.error('切换失败：' + e.message)
    await loadModels()
  } finally {
    modelLoading.value = false
  }
}

function onUpdated(iso) {
  updatedAt.value = iso
}

function onModelsUpdated(state) {
  if (state) modelState.value = state
  else loadModels()
}

const isDesktop = typeof window !== 'undefined' && !!(window.runtime && window.runtime.Quit)

function quitApp() {
  if (window.go?.main?.App?.QuitApp) {
    window.go.main.App.QuitApp()
    return
  }
  if (window.runtime?.Quit) window.runtime.Quit()
}

function openAbout() {
  menuOpen.value = false
  onPageSelect('about')
}

function quitFromMenu() {
  menuOpen.value = false
  quitApp()
}

const mainEl = ref(null)

function onPageSelect(key) {
  page.value = key
  requestAnimationFrame(() => {
    mainEl.value?.scrollTo({ top: 0, left: 0 })
  })
}

async function loadAppVersion() {
  try {
    const info = await fetchAbout()
    appVersion.value = info?.version || 'dev'
  } catch {
    appVersion.value = 'dev'
  }
}

watch(page, (p) => {
  if (p === 'stats') loadModels()
})

/** 探测是否需要管理令牌；旧后端没有 /session 时按无需登录处理。 */
async function checkSession() {
  try {
    const st = await fetchSession()
    needsLogin.value = !!st?.admin_required && !st?.admin_ok
  } catch {
    needsLogin.value = false
  } finally {
    authChecked.value = true
  }
}

async function submitToken() {
  const token = tokenInput.value.trim()
  if (!token) {
    tokenError.value = '请输入管理令牌'
    return
  }
  tokenLoading.value = true
  tokenError.value = ''
  const previous = getAdminToken()
  setAdminToken(token)
  try {
    const st = await fetchSession()
    if (st?.admin_required && !st?.admin_ok) {
      setAdminToken(previous)
      tokenError.value = '令牌不正确'
      return
    }
    needsLogin.value = false
    tokenInput.value = ''
    loadModels()
    loadAppVersion()
  } catch (e) {
    setAdminToken(previous)
    tokenError.value = e.message || '验证失败，请稍后重试'
  } finally {
    tokenLoading.value = false
  }
}

function onAdminRequired() {
  needsLogin.value = true
}

onMounted(async () => {
  window.addEventListener(ADMIN_REQUIRED_EVENT, onAdminRequired)
  await checkSession()
  if (!needsLogin.value) {
    loadModels()
    loadAppVersion()
  }
})

onBeforeUnmount(() => {
  window.removeEventListener(ADMIN_REQUIRED_EVENT, onAdminRequired)
})
</script>

<template>
  <el-config-provider :message="messageConfig">
    <div v-if="!authChecked" class="auth-loading"><span>正在连接…</span></div>
    <div v-else-if="needsLogin" class="auth-gate">
      <form class="auth-card" @submit.prevent="submitToken">
        <h1>Fireneb Router</h1>
        <p class="auth-desc">该面板已启用管理令牌，请输入令牌后继续。</p>
        <input
          v-model="tokenInput"
          class="auth-input"
          type="password"
          placeholder="管理令牌"
          autocomplete="current-password"
          autofocus
        />
        <p v-if="tokenError" class="auth-error">{{ tokenError }}</p>
        <button class="auth-submit" type="submit" :disabled="tokenLoading">
          {{ tokenLoading ? '验证中…' : '进入面板' }}
        </button>
        <p class="auth-hint">
          令牌由服务器启动参数 <code>--admin-token</code> 或环境变量
          <code>FIRENEB_ROUTER_ADMIN_TOKEN</code> 设置。
        </p>
      </form>
    </div>
    <div v-else class="app-shell">
      <aside class="app-aside">
        <div class="brand">
          <h1>Fireneb Router</h1>
          <span class="sub">本地多协议代理</span>
        </div>
        <el-menu class="aside-menu-main" :default-active="page" @select="onPageSelect">
          <el-menu-item index="stats">
            <el-icon><DataAnalysis /></el-icon>
            <span>统计</span>
          </el-menu-item>
          <el-menu-item index="calls">
            <el-icon><List /></el-icon>
            <span>最近调用</span>
          </el-menu-item>
          <el-menu-item index="keys">
            <el-icon><Key /></el-icon>
            <span>访问凭证</span>
          </el-menu-item>
          <el-menu-item index="claude">
            <el-icon><Cpu /></el-icon>
            <span>Claude Code</span>
          </el-menu-item>
          <el-menu-item index="codex">
            <el-icon><Document /></el-icon>
            <span>Codex</span>
          </el-menu-item>
          <el-menu-item index="settings">
            <el-icon><Setting /></el-icon>
            <span>设置</span>
          </el-menu-item>
        </el-menu>
        <div class="aside-footer">
          <div class="aside-menu-wrap">
            <button
              type="button"
              class="aside-menu-btn"
              :class="{ active: menuOpen }"
              :aria-expanded="menuOpen ? 'true' : 'false'"
              @click="menuOpen = !menuOpen"
            >
              <span>菜单</span>
              <span class="aside-menu-arrow" aria-hidden="true">▴</span>
            </button>
            <div v-if="menuOpen" class="aside-menu-mask" @click="menuOpen = false" />
            <ul v-if="menuOpen" class="aside-menu-pop" role="menu">
              <li
                role="menuitem"
                :class="{ active: page === 'about' }"
                @click="openAbout"
              >
                关于
              </li>
              <li v-if="isDesktop" role="menuitem" class="danger" @click="quitFromMenu">
                退出
              </li>
            </ul>
          </div>
          <span class="aside-version">{{ appVersion }}</span>
        </div>
      </aside>

      <div class="app-body">
        <header class="app-topbar">
          <h2>{{ pageTitle }}</h2>
          <template v-if="page === 'stats'">
            <div class="model-picker">
              <button
                type="button"
                class="model-picker-btn"
                :disabled="modelLoading"
                :title="currentModelLabel"
                @click="modelOpen = !modelOpen"
              >
                <span class="model-picker-label">{{ currentModelLabel }}</span>
                <span class="model-picker-arrow">▾</span>
              </button>
              <div v-if="modelOpen" class="model-picker-mask" @click="modelOpen = false" />
              <ul v-if="modelOpen" class="model-picker-list">
                <li
                  v-for="opt in modelOptions"
                  :key="opt.value || '__auto__'"
                  :class="{ active: (modelState.current || '') === opt.value }"
                  @click="chooseModel(opt.value)"
                >
                  {{ opt.label }}
                </li>
              </ul>
            </div>
          </template>
          <span class="spacer" />
          <span v-if="updatedAt" class="muted">{{ updatedAt }}</span>
        </header>

        <main ref="mainEl" class="app-main">
          <div v-if="page === 'stats'" key="page-stats" class="page-root">
            <p class="route-info" v-html="routeText" />
            <StatsView :active="true" @updated="onUpdated" />
          </div>
          <div v-else-if="page === 'calls'" key="page-calls" class="page-root">
            <CallsView :active="true" @updated="onUpdated" />
          </div>
          <div v-else-if="page === 'keys'" key="page-keys" class="page-root">
            <KeysView />
          </div>
          <div
            v-else-if="page === 'claude'"
            key="page-claude"
            class="page-root page-root--scroll-pane"
          >
            <AgentConfigView target="claude" />
          </div>
          <div
            v-else-if="page === 'codex'"
            key="page-codex"
            class="page-root page-root--scroll-pane"
          >
            <AgentConfigView target="codex" />
          </div>
          <div v-else-if="page === 'settings'" key="page-settings" class="page-root page-root--scroll-pane">
            <SettingsView @models-updated="onModelsUpdated" />
          </div>
          <div v-else-if="page === 'about'" key="page-about" class="page-root">
            <AboutView :version="appVersion" />
          </div>
        </main>
      </div>
    </div>
  </el-config-provider>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import StatsView from './views/StatsView.vue'
import CallsView from './views/CallsView.vue'
import ModelsView from './views/ModelsView.vue'
import PricingView from './views/PricingView.vue'
import ProvidersView from './views/ProvidersView.vue'
import KeysView from './views/KeysView.vue'
import AgentConfigsView from './views/AgentConfigsView.vue'
import SettingsView from './views/SettingsView.vue'
import AboutView from './views/AboutView.vue'
import {
  ADMIN_REQUIRED_EVENT,
  fetchAbout,
  fetchModels,
  fetchNotice,
  fetchSession,
  getAdminToken,
  setAdminToken,
  setDefaultModel,
} from './api'
import { ElMessage } from 'element-plus'

const messageConfig = { placement: 'bottom', offset: 24 }
const NOTICE_ACK_KEY = 'sigxor.notice-ack'
const page = ref('stats')
const noticeVisible = ref(false)
const noticeText = ref('')
const modelState = ref({ current: '', models: [], pricing_rules: [], window: {}, auto_model: 'auto' })
const modelLoading = ref(false)
const appVersion = ref('…')

// Web 部署启用管理令牌时，未登录前不挂载面板，避免子组件请求全部 401。
const authChecked = ref(false)
const needsLogin = ref(false)
const tokenInput = ref('')
const tokenError = ref('')
const tokenLoading = ref(false)

const pageTitle = computed(() => {
  if (page.value === 'calls') return '最近调用'
  if (page.value === 'models') return '模型中心'
  if (page.value === 'pricing') return '计费规则'
  if (page.value === 'providers') return '上游厂商'
  if (page.value === 'keys') return '访问凭证'
  if (page.value === 'agents') return '接入工具'
  if (page.value === 'settings') return '设置'
  if (page.value === 'about') return '关于'
  return '统计面板'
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
  if (p === 'stats' || p === 'models' || p === 'pricing' || p === 'providers') loadModels()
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

function noticeAcked() {
  try {
    return localStorage.getItem(NOTICE_ACK_KEY) === '1'
  } catch {
    return false
  }
}

/** 首次进入时弹窗展示随程序内嵌的版权与第三方组件声明。 */
async function loadNotice() {
  if (noticeAcked()) return
  try {
    const text = await fetchNotice()
    if (!text.trim()) return
    noticeText.value = text
    noticeVisible.value = true
  } catch {
    // 旧后端没有声明接口时静默跳过，不影响正常使用。
  }
}

function acceptNotice() {
  try {
    localStorage.setItem(NOTICE_ACK_KEY, '1')
  } catch {
    // 存储不可用时本次会话内关闭即可。
  }
  noticeVisible.value = false
}

onMounted(async () => {
  window.addEventListener(ADMIN_REQUIRED_EVENT, onAdminRequired)
  loadNotice()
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
        <h1>SigXorRouter 燧岚路由</h1>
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
          <code>SIGXOR_ROUTER_ADMIN_TOKEN</code> 设置。
        </p>
      </form>
    </div>
    <div v-else class="app-shell">
      <aside class="app-aside">
        <el-menu class="aside-menu-main" :default-active="page" @select="onPageSelect">
          <el-menu-item index="stats">
            <el-icon><i class="ri-dashboard-line" /></el-icon>
            <span>统计面板</span>
          </el-menu-item>
          <el-menu-item index="calls">
            <el-icon><i class="ri-history-line" /></el-icon>
            <span>最近调用</span>
          </el-menu-item>
          <el-menu-item index="models">
            <el-icon><i class="ri-stack-line" /></el-icon>
            <span>模型中心</span>
          </el-menu-item>
          <el-menu-item index="pricing">
            <el-icon><i class="ri-price-tag-3-line" /></el-icon>
            <span>计费规则</span>
          </el-menu-item>
          <el-menu-item index="providers">
            <el-icon><i class="ri-server-line" /></el-icon>
            <span>上游厂商</span>
          </el-menu-item>
          <el-menu-item index="keys">
            <el-icon><i class="ri-key-2-line" /></el-icon>
            <span>访问凭证</span>
          </el-menu-item>
          <el-menu-item index="agents">
            <el-icon><i class="ri-plug-line" /></el-icon>
            <span>接入工具</span>
          </el-menu-item>
          <el-menu-item index="settings">
            <el-icon><i class="ri-settings-3-line" /></el-icon>
            <span>设置</span>
          </el-menu-item>
          <el-menu-item index="about">
            <el-icon><i class="ri-information-line" /></el-icon>
            <span>关于</span>
          </el-menu-item>
        </el-menu>
      </aside>

      <div class="app-body">
        <header v-if="page !== 'settings'" class="app-topbar">
          <h2>{{ pageTitle }}</h2>
          <el-select
            v-if="page === 'stats'"
            class="topbar-model-select"
            :model-value="modelState.current || ''"
            size="small"
            :loading="modelLoading"
            @change="onModelChange"
          >
            <el-option label="按时段自动路由" value="" />
            <el-option
              v-for="m in modelState.models || []"
              :key="m.name"
              :label="m.name"
              :value="m.name"
            />
          </el-select>
          <span class="spacer" />
          <div
            v-if="page === 'calls' || page === 'pricing' || page === 'providers'"
            id="topbar-title-actions"
            class="topbar-actions"
          />
          <div id="topbar-actions" class="topbar-actions"></div>
        </header>

        <main ref="mainEl" class="app-main">
          <div v-if="page === 'stats'" key="page-stats" class="page-root">
            <StatsView :active="true" />
          </div>
          <div v-else-if="page === 'calls'" key="page-calls" class="page-root">
            <CallsView :active="true" />
          </div>
          <div v-else-if="page === 'models'" key="page-models" class="page-root">
            <ModelsView
              :state="modelState"
              :loading="modelLoading"
              @change="onModelChange"
              @refresh="loadModels"
            />
          </div>
          <div v-else-if="page === 'pricing'" key="page-pricing" class="page-root page-root--scroll-pane">
            <PricingView />
          </div>
          <div v-else-if="page === 'providers'" key="page-providers" class="page-root page-root--scroll-pane">
            <ProvidersView @models-updated="onModelsUpdated" />
          </div>
          <div v-else-if="page === 'keys'" key="page-keys" class="page-root">
            <KeysView />
          </div>
          <div
            v-else-if="page === 'agents'"
            key="page-agents"
            class="page-root page-root--scroll-pane"
          >
            <AgentConfigsView />
          </div>
          <div v-else-if="page === 'settings'" key="page-settings" class="page-root page-root--scroll-pane">
            <SettingsView @models-updated="onModelsUpdated" @quit="quitApp" />
          </div>
          <div v-else-if="page === 'about'" key="page-about" class="page-root">
            <AboutView :version="appVersion" />
          </div>
        </main>
      </div>
    </div>

    <el-dialog
      v-model="noticeVisible"
      class="notice-dialog"
      title="声明"
      width="640px"
      :close-on-click-modal="false"
      :close-on-press-escape="false"
      :show-close="false"
      append-to-body
    >
      <pre class="notice-text">{{ noticeText }}</pre>
      <template #footer>
        <el-button type="primary" size="small" @click="acceptNotice">我已阅读</el-button>
      </template>
    </el-dialog>
  </el-config-provider>
</template>

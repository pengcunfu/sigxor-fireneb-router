<script setup>
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import SettingsBasic from '../components/settings/SettingsBasic.vue'
import SettingsPricing from '../components/settings/SettingsPricing.vue'
import SettingsProviders from '../components/settings/SettingsProviders.vue'
import SettingsWindows from '../components/settings/SettingsWindows.vue'
import { fetchConfig, revealConfigFile, saveConfig } from '../api'
import { openDevTools } from '../utils/devtools'

const emit = defineEmits(['models-updated'])

const loading = ref(false)
const saving = ref(false)
const restartHint = ref('')
const settingsTab = ref('basic')
const configRevision = ref(0)
const visitedTabs = reactive({
  basic: true,
  providers: false,
  windows: false,
  pricing: false,
})

const panelsEl = ref(null)

watch(settingsTab, (tab) => {
  visitedTabs[tab] = true
  panelsEl.value?.scrollTo({ top: 0 })
})

const tabItems = computed(() => [
  { id: 'basic', label: '基础' },
  { id: 'providers', label: '上游厂商', count: Object.keys(draft.providers || {}).length },
  { id: 'windows', label: '时段路由', count: (draft.windows || []).length },
  { id: 'pricing', label: '价格', count: (draft.pricing?.rules || []).length },
])
const draft = reactive({
  listen: '',
  log_file: '',
  log_retention_days: 7,
  stats_retention_days: 0,
  payload_retention_days: 7,
  stats_file: '',
  default_provider: '',
  auto_model: 'auto',
  default_model: '',
  providers: {},
  models: {},
  windows: [],
  pricing: { rules: [] },
})

// extraTop 保存设置页不编辑的顶层字段（例如凭证页的 require_key），
// 保存时原样写回，避免在这里保存其他改动时把它们重置。
const extraTop = ref({})
const EDITABLE_TOP_KEYS = new Set([
  'listen',
  'log_file',
  'log_retention_days',
  'stats_retention_days',
  'payload_retention_days',
  'stats_file',
  'default_provider',
  'auto_model',
  'default_model',
  'providers',
  'models',
  'windows',
  'pricing',
])

function normalizeConfig(data) {
  const cfg = structuredClone(data || {})
  cfg.providers ||= {}
  cfg.models ||= {}
  cfg.windows ||= []
  Object.keys(cfg.models).forEach((k) => {
    const v = cfg.models[k]
    if (typeof v === 'string') cfg.models[k] = { provider: v }
  })
  Object.values(cfg.providers).forEach((p) => {
    if (!p || typeof p !== 'object') return
    if (!p.protocols || typeof p.protocols !== 'object') {
      p.protocols = {}
      return
    }
    Object.keys(p.protocols).forEach((proto) => {
      const ep = p.protocols[proto]
      if (!ep || typeof ep !== 'object') delete p.protocols[proto]
      else if (ep.base_url == null) ep.base_url = ''
    })
  })
  return cfg
}

function syncRecord(target, source) {
  for (const key of Object.keys(target)) {
    if (!(key in source)) delete target[key]
  }
  Object.assign(target, source)
}

function applyDraft(cfg) {
  const n = normalizeConfig(cfg)
  draft.listen = n.listen || ''
  draft.log_file = n.log_file || ''
  draft.log_retention_days = n.log_retention_days ?? 7
  draft.stats_retention_days = n.stats_retention_days ?? 0
  draft.payload_retention_days = n.payload_retention_days ?? 7
  draft.stats_file = n.stats_file || ''
  draft.default_provider = n.default_provider || ''
  draft.auto_model = n.auto_model || 'auto'
  draft.default_model = n.default_model || ''
  syncRecord(draft.providers, n.providers || {})
  syncRecord(draft.models, n.models || {})
  draft.windows.splice(0, draft.windows.length, ...(n.windows || []))
  const pricing = n.pricing && typeof n.pricing === 'object' ? n.pricing : {}
  // 币种、计价单位与节假日已迁到规则级；顶层字段只作为旧配置的继承默认值。
  const defaultCurrency = pricing.currency || 'CNY'
  const defaultUnit = Number(pricing.unit) > 0 ? Number(pricing.unit) : 1000000
  const defaultHolidays = Array.isArray(pricing.holidays) ? pricing.holidays.filter(Boolean) : []
  draft.pricing.rules.splice(
    0,
    draft.pricing.rules.length,
    ...(Array.isArray(pricing.rules)
      ? pricing.rules.map((r) => {
          // 旧版单时段 start/end 自动迁移为 windows 列表。
          const rule = { ...r }
          delete rule.start
          delete rule.end
          rule.windows = Array.isArray(r.windows)
            ? r.windows.map((w) => ({ start: '', end: '', ...w }))
            : []
          if (!rule.windows.length && r.start && r.end) {
            rule.windows = [{ start: r.start, end: r.end }]
          }
          rule.currency = String(r.currency || defaultCurrency).trim() || defaultCurrency
          rule.unit = Number(r.unit) > 0 ? Number(r.unit) : defaultUnit
          rule.holidays = Array.isArray(r.holidays) ? r.holidays.filter(Boolean) : [...defaultHolidays]
          return rule
        })
      : []),
  )
  extraTop.value = Object.fromEntries(
    Object.entries(n).filter(([key]) => !EDITABLE_TOP_KEYS.has(key)),
  )
  configRevision.value += 1
}

async function load() {
  loading.value = true
  restartHint.value = ''
  try {
    applyDraft(await fetchConfig())
  } catch (e) {
    ElMessage.error('加载配置失败：' + e.message)
  } finally {
    loading.value = false
  }
}

function collect() {
  // Vue reactive Proxy 不能 structuredClone，先走 JSON 得到纯对象。
  // 先铺上设置页不编辑的顶层字段，再用表单内容覆盖。
  const body = {
    ...JSON.parse(JSON.stringify(extraTop.value)),
    ...JSON.parse(JSON.stringify(draft)),
  }
  body.providers ||= {}
  Object.values(body.providers).forEach((p) => {
    if (!p) return
    // 0 / null 表示未配置，写进配置会让启动校验把它当成显式值。
    if (p.context_length == null || p.context_length === 0) delete p.context_length
    if (!p.protocols) return
    Object.keys(p.protocols).forEach((proto) => {
      const ep = p.protocols[proto]
      if (!ep) {
        delete p.protocols[proto]
        return
      }
      ;['api_key', 'model', 'auth_header'].forEach((k) => {
        if (ep[k] === '' || ep[k] == null) delete ep[k]
      })
      if (typeof ep.override_model !== 'boolean') delete ep.override_model
    })
    if (p.auth_header === '') delete p.auth_header
    if (typeof p.override_model !== 'boolean') delete p.override_model
  })
  Object.values(body.models || {}).forEach((m) => {
    if (m && (m.context_length == null || m.context_length === 0)) delete m.context_length
  })
  if (!body.default_model) delete body.default_model
  // 丢掉尚未填写客户端模型名的临时映射行。
  Object.keys(body.models || {}).forEach((k) => {
    if (String(k).startsWith('__draft_')) delete body.models[k]
  })
  // 价格表：清空字段统一按 0 处理，规则为空时不写入配置。
  if (body.pricing && typeof body.pricing === 'object') {
    const num = (v) => {
      const n = Number(v)
      return Number.isFinite(n) && n > 0 ? n : 0
    }
    const rules = (Array.isArray(body.pricing.rules) ? body.pricing.rules : []).map((r) => {
      const rule = {
        provider: String(r.provider || '*').trim() || '*',
        model: String(r.model || '*').trim() || '*',
        currency: String(r.currency || 'CNY').trim() || 'CNY',
        unit: Number(r.unit) > 0 ? Number(r.unit) : 1000000,
        input: num(r.input),
        output: num(r.output),
        cache_read: num(r.cache_read),
      }
      // 缓存写留空表示按输出价计费；显式填 0 才表示免费。
      if (r.cache_write !== undefined && r.cache_write !== null && String(r.cache_write).trim() !== '') {
        rule.cache_write = num(r.cache_write)
      }
      const holidays = (Array.isArray(r.holidays) ? r.holidays : [])
        .map((d) => String(d || '').trim())
        .filter(Boolean)
      if (holidays.length) rule.holidays = holidays
      const windows = (Array.isArray(r.windows) ? r.windows : [])
        .map((w) => {
          const win = {
            start: String(w?.start || '').trim(),
            end: String(w?.end || '').trim(),
          }
          // 星期限定（如「仅工作日」）必须一起回写，否则保存后规则会退化成每天生效。
          const days = Array.isArray(w?.days)
            ? [...new Set(w.days.map(Number))]
                .filter((d) => Number.isInteger(d) && d >= 1 && d <= 7)
                .sort((a, b) => a - b)
            : []
          if (days.length) win.days = days
          return win
        })
        .filter((w) => w.start || w.end)
      if (windows.length) rule.windows = windows
      return rule
    })
    if (rules.length) {
      // 币种、计价单位与节假日都写在规则里，顶层不再保留这三项。
      body.pricing = { rules }
    } else {
      delete body.pricing
    }
  } else {
    delete body.pricing
  }
  return body
}

// 「打开配置文件位置」走本机接口，桌面版和本机浏览器都能用；
// 远程部署的面板会被后端以 403 拒绝，这里给出明确提示。
const revealing = ref(false)

async function revealConfig() {
  revealing.value = true
  try {
    await revealConfigFile()
  } catch (e) {
    ElMessage.error('无法打开配置文件位置：' + e.message)
  } finally {
    revealing.value = false
  }
}

async function save() {
  saving.value = true
  try {
    const data = await saveConfig(collect())
    const restart = data.restart_required || []
    if (restart.length) {
      restartHint.value = '已写入配置。以下字段需重启 Fireneb Router 后生效：' + restart.join('、')
      ElMessage.warning('已保存；部分字段需重启')
    } else {
      restartHint.value = ''
      ElMessage.success('已保存，配置立即生效')
    }
    if (data.models) emit('models-updated', data.models)
    else emit('models-updated')
    await load()
  } catch (e) {
    ElMessage.error('保存失败：' + e.message)
  } finally {
    saving.value = false
  }
}

load()

onBeforeUnmount(() => {
  loading.value = false
})
</script>

<template>
  <div v-loading="loading" class="settings-page">
    <el-alert
      v-if="restartHint"
      :title="restartHint"
      type="warning"
      show-icon
      :closable="false"
      class="settings-alert"
    />

    <section :key="configRevision" class="settings-tabs">
      <div class="settings-toolbar">
        <div class="settings-tab-bar" role="tablist" aria-label="设置分类">
          <button
            v-for="tab in tabItems"
            :key="tab.id"
            type="button"
            role="tab"
            class="settings-tab"
            :class="{ active: settingsTab === tab.id }"
            :aria-selected="settingsTab === tab.id"
            @click="settingsTab = tab.id"
          >
            <span class="settings-tab-text">{{ tab.label }}</span>
            <span v-if="tab.count" class="settings-tab-count">{{ tab.count }}</span>
          </button>
        </div>
        <span class="spacer" />
        <div class="settings-bar-actions">
          <el-button size="small" text :loading="revealing" @click="revealConfig">打开配置文件位置</el-button>
          <el-button size="small" text @click="openDevTools">开发者工具</el-button>
          <el-button size="small" :loading="loading" @click="load">重新加载</el-button>
          <el-button type="primary" size="small" :loading="saving" @click="save">保存</el-button>
        </div>
      </div>
      <div ref="panelsEl" class="settings-tab-panels">
        <SettingsBasic v-if="visitedTabs.basic" v-show="settingsTab === 'basic'" :draft="draft" />
        <SettingsProviders v-if="visitedTabs.providers" v-show="settingsTab === 'providers'" :draft="draft" />
        <SettingsWindows v-if="visitedTabs.windows" v-show="settingsTab === 'windows'" :draft="draft" />
        <SettingsPricing v-if="visitedTabs.pricing" v-show="settingsTab === 'pricing'" :draft="draft" />
      </div>
    </section>
  </div>
</template>

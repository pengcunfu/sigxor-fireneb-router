<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import SettingsProviders from '../components/settings/SettingsProviders.vue'
import { fetchConfig, fetchPricing, revealConfigFile, saveConfig } from '../api'

const emit = defineEmits(['models-updated'])

const loading = ref(false)
const saving = ref(false)
const revealing = ref(false)
const revision = ref(0)
const pricingRules = ref([])
const providersRef = ref(null)

const draft = reactive({
  default_provider: '',
  default_model: '',
  providers: {},
  models: {},
  windows: [],
})

// 保存上游厂商时不编辑的顶层字段（监听、日志、凭证开关等）原样写回。
const extraTop = ref({})
const EDITABLE_TOP_KEYS = new Set([
  'default_provider',
  'default_model',
  'providers',
  'models',
  'windows',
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

function applyDraft(cfg) {
  const n = normalizeConfig(cfg)
  draft.default_provider = n.default_provider || ''
  draft.default_model = n.default_model || ''
  draft.providers = n.providers || {}
  draft.models = n.models || {}
  draft.windows.splice(0, draft.windows.length, ...(n.windows || []))
  extraTop.value = Object.fromEntries(
    Object.entries(n).filter(([key]) => !EDITABLE_TOP_KEYS.has(key)),
  )
  revision.value += 1
}

async function load() {
  loading.value = true
  try {
    const [cfg, pricing] = await Promise.all([
      fetchConfig(),
      fetchPricing().catch(() => ({ rules: [] })),
    ])
    applyDraft(cfg)
    pricingRules.value = [
      ...new Set(
        (Array.isArray(pricing?.rules) ? pricing.rules : [])
          .map((r) => String(r?.name || '').trim())
          .filter(Boolean),
      ),
    ].sort()
  } catch (e) {
    ElMessage.error('加载配置失败：' + e.message)
  } finally {
    loading.value = false
  }
}

function collect() {
  const body = {
    ...JSON.parse(JSON.stringify(extraTop.value)),
    ...JSON.parse(JSON.stringify(draft)),
  }
  body.providers ||= {}
  Object.values(body.providers).forEach((p) => {
    if (!p) return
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
    if (!m || typeof m !== 'object') return
    if (m.context_length == null || m.context_length === 0) delete m.context_length
    if (!m.pricing) delete m.pricing
    if (m.multiplier == null || m.multiplier === '' || Number(m.multiplier) === 1) delete m.multiplier
  })
  if (!body.default_model) delete body.default_model
  Object.keys(body.models || {}).forEach((k) => {
    if (String(k).startsWith('__draft_')) delete body.models[k]
  })
  return body
}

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
      ElMessage.warning('已保存；部分字段需重启')
    } else {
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

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="settings-page">
    <Teleport defer to="#topbar-title-actions">
      <div class="settings-bar-actions">
        <el-button size="small" text :loading="revealing" @click="revealConfig">打开配置文件位置</el-button>
        <el-button size="small" :loading="loading" @click="load">重新加载</el-button>
        <el-button size="small" @click="providersRef?.addProvider()">添加厂商</el-button>
        <el-button type="primary" size="small" :loading="saving" @click="save">保存</el-button>
      </div>
    </Teleport>
    <section :key="revision" class="settings-tabs">
      <div class="settings-tab-panels">
        <SettingsProviders ref="providersRef" :draft="draft" :pricing-rules="pricingRules" />
      </div>
    </section>
  </div>
</template>

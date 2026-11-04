<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import SettingsBasic from '../components/settings/SettingsBasic.vue'
import SettingsProviders from '../components/settings/SettingsProviders.vue'
import SettingsModels from '../components/settings/SettingsModels.vue'
import SettingsWindows from '../components/settings/SettingsWindows.vue'
import { fetchConfig, saveConfig } from '../api'

const emit = defineEmits(['models-updated'])

const loading = ref(false)
const saving = ref(false)
const restartHint = ref('')
const draft = reactive({
  listen: '',
  log_file: '',
  stats_file: '',
  default_provider: '',
  auto_model: 'auto',
  default_model: '',
  providers: {},
  models: {},
  windows: [],
})

function normalizeConfig(data) {
  const cfg = structuredClone(data || {})
  cfg.providers ||= {}
  cfg.models ||= {}
  cfg.windows ||= []
  Object.keys(cfg.models).forEach((k) => {
    const v = cfg.models[k]
    if (typeof v === 'string') cfg.models[k] = { provider: v }
  })
  return cfg
}

function applyDraft(cfg) {
  draft.listen = cfg.listen || ''
  draft.log_file = cfg.log_file || ''
  draft.stats_file = cfg.stats_file || ''
  draft.default_provider = cfg.default_provider || ''
  draft.auto_model = cfg.auto_model || 'auto'
  draft.default_model = cfg.default_model || ''
  draft.providers = cfg.providers || {}
  draft.models = cfg.models || {}
  draft.windows = cfg.windows || []
}

async function load() {
  loading.value = true
  restartHint.value = ''
  try {
    applyDraft(normalizeConfig(await fetchConfig()))
  } catch (e) {
    ElMessage.error('加载配置失败：' + e.message)
  } finally {
    loading.value = false
  }
}

function collect() {
  const body = structuredClone(draft)
  body.providers ||= {}
  Object.values(body.providers).forEach((p) => {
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
  if (!body.default_model) delete body.default_model
  return body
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

onMounted(load)
</script>

<template>
  <div v-loading="loading">
    <el-alert
      v-if="restartHint"
      :title="restartHint"
      type="warning"
      show-icon
      :closable="false"
      style="margin-bottom: 16px"
    />

    <div class="settings-bar">
      <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      <el-button @click="load">重新加载</el-button>
      <span class="muted">保存后路由相关立即生效；listen / log_file / stats_file 需重启进程</span>
    </div>

    <SettingsBasic :draft="draft" />
    <SettingsProviders :draft="draft" />
    <SettingsModels :draft="draft" />
    <SettingsWindows :draft="draft" />
  </div>
</template>

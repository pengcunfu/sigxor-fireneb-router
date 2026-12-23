<script setup>
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import InlineSelect from '../InlineSelect.vue'

const AUTH_OPTIONS = [
  { label: 'Bearer', value: 'bearer' },
  { label: 'x-api-key', value: 'x-api-key' },
  { label: '两者同时', value: 'both' },
]

const PROTOS = [
  { key: 'chat', label: 'Chat', hint: 'OpenAI 兼容' },
  { key: 'anthropic', label: 'Anthropic', hint: 'Claude Code' },
  { key: 'responses', label: 'Responses', hint: 'Codex' },
]

const props = defineProps({
  draft: { type: Object, required: true },
  pricingRules: { type: Array, default: () => [] },
})

const providerNames = computed(() => Object.keys(props.draft.providers || {}))
const openProviders = ref([])

function addProvider() {
  let i = 1
  let name = 'provider-' + i
  while (props.draft.providers[name]) {
    i++
    name = 'provider-' + i
  }
  props.draft.providers[name] = {
    api_key: '',
    model: '',
    override_model: true,
    protocols: { chat: { base_url: 'https://' } },
  }
  if (!props.draft.default_provider) props.draft.default_provider = name
  if (!openProviders.value.includes(name)) openProviders.value.push(name)
}

defineExpose({ addProvider })

function removeProvider(name) {
  delete props.draft.providers[name]
  openProviders.value = openProviders.value.filter((n) => n !== name)
  const left = Object.keys(props.draft.providers)
  if (props.draft.default_provider === name) props.draft.default_provider = left[0] || ''
  Object.values(props.draft.models || {}).forEach((m) => {
    if (m && m.provider === name) m.provider = props.draft.default_provider
  })
  ;(props.draft.windows || []).forEach((w) => {
    if (w && w.provider === name) w.provider = props.draft.default_provider
  })
}

function renameProvider(oldName, newName) {
  newName = (newName || '').trim()
  if (!newName || newName === oldName) return
  if (props.draft.providers[newName]) {
    ElMessage.error('provider 名称已存在：' + newName)
    return
  }
  props.draft.providers[newName] = props.draft.providers[oldName]
  delete props.draft.providers[oldName]
  clearDraftEdit('provider', oldName)
  if (props.draft.default_provider === oldName) props.draft.default_provider = newName
  openProviders.value = openProviders.value.map((n) => (n === oldName ? newName : n))
  Object.values(props.draft.models || {}).forEach((m) => {
    if (m && m.provider === oldName) m.provider = newName
  })
  ;(props.draft.windows || []).forEach((w) => {
    if (w && w.provider === oldName) w.provider = newName
  })
}

function isProtoEnabled(name, key) {
  const ep = props.draft.providers[name]?.protocols?.[key]
  return !!ep && typeof ep === 'object'
}

function toggleProto(pname, proto, enabled) {
  const p = props.draft.providers[pname]
  if (!p) return
  p.protocols ||= {}
  if (enabled) {
    const cur = p.protocols[proto]
    if (!cur || typeof cur !== 'object') p.protocols[proto] = { base_url: '' }
  } else {
    delete p.protocols[proto]
  }
}

function enabledProtos(name) {
  return PROTOS.filter((p) => isProtoEnabled(name, p.key))
}

// 名称类字段（对象 key）用本地草稿编辑，避免受控 :model-value 一输入就被打回。
const renameDrafts = ref({})

function draftEditKey(kind, id) {
  return kind + ':' + id
}

function getDraftEdit(kind, id, fallback = '') {
  const k = draftEditKey(kind, id)
  // 必须真实读取该键，草稿首次写入才能触发重渲染；
  // 用 hasOwnProperty 判断会让这次读取不被依赖收集，输入框会被打回旧值。
  const draft = renameDrafts.value[k]
  return draft === undefined ? fallback : draft
}

function setDraftEdit(kind, id, value) {
  renameDrafts.value[draftEditKey(kind, id)] = value
}

function clearDraftEdit(kind, id) {
  delete renameDrafts.value[draftEditKey(kind, id)]
}

function isDraftModelKey(name) {
  return String(name || '').startsWith('__draft_')
}

function modelsForProvider(provider) {
  return Object.keys(props.draft.models || {})
    .filter((name) => (props.draft.models[name]?.provider || '') === provider)
    .map((name) => ({
      name,
      model: props.draft.models[name]?.model || '',
      context_length: props.draft.models[name]?.context_length || null,
      pricing: props.draft.models[name]?.pricing || '',
      multiplier: props.draft.models[name]?.multiplier ?? null,
      // 上游模型留空时实际继承厂商默认模型，占位符直接写出来，避免猜。
      inheritedModel: props.draft.providers[provider]?.model || '',
    }))
}

function setModelPricing(name, value) {
  const row = props.draft.models[name]
  if (!row) return
  if (value) row.pricing = value
  else delete row.pricing
}

// 倍率用于中转站折扣或加价；留空或 1 表示原价。
function setModelMultiplier(name, value) {
  const row = props.draft.models[name]
  if (!row) return
  const n = Number(value)
  if (value !== null && value !== undefined && value !== '' && Number.isFinite(n) && n >= 0 && n !== 1) {
    row.multiplier = n
  } else {
    delete row.multiplier
  }
}

// 上下文长度单位是 tokens；留空表示继承厂商（映射行）或客户端默认（厂商行）。
const CONTEXT_MAX = 10000000

function setModelContextLength(name, value) {
  const row = props.draft.models[name]
  if (!row) return
  if (typeof value === 'number' && value > 0) row.context_length = value
  else delete row.context_length
}

function fmtContextLength(n) {
  if (!n) return ''
  if (n >= 1000000 && n % 100000 === 0) return n / 1000000 + 'M'
  if (n >= 1000 && n % 1000 === 0) return n / 1000 + 'k'
  return String(n)
}

function addModel(provider) {
  props.draft.models ||= {}
  let i = 1
  let name = '__draft_' + i
  while (props.draft.models[name]) {
    i++
    name = '__draft_' + i
  }
  props.draft.models[name] = { provider }
  setDraftEdit('model', name, '')
  if (!openProviders.value.includes(provider)) openProviders.value.push(provider)
}

function commitProviderName(oldName, value) {
  clearDraftEdit('provider', oldName)
  renameProvider(oldName, value)
}

function commitModelClientName(provider, oldName, value) {
  const next = (value || '').trim()
  if (!next) {
    if (isDraftModelKey(oldName)) setDraftEdit('model', oldName, '')
    else clearDraftEdit('model', oldName)
    return
  }
  clearDraftEdit('model', oldName)
  if (next === oldName) return
  if (props.draft.models[next]) {
    ElMessage.error('模型名已存在：' + next)
    if (isDraftModelKey(oldName)) setDraftEdit('model', oldName, '')
    return
  }
  props.draft.models[next] = props.draft.models[oldName]
  delete props.draft.models[oldName]
  if (props.draft.default_model === oldName) props.draft.default_model = next
}

function setUpstreamModel(clientName, value) {
  const row = props.draft.models[clientName]
  if (!row) return
  if (value) row.model = value
  else delete row.model
}

function removeModel(name) {
  clearDraftEdit('model', name)
  delete props.draft.models[name]
  if (props.draft.default_model === name) props.draft.default_model = ''
}

function providerSummary(name) {
  const p = props.draft.providers[name]
  if (!p) return ''
  const protos = enabledProtos(name).map((x) => x.label)
  const mapCount = modelsForProvider(name).filter((row) => !isDraftModelKey(row.name)).length
  const parts = []
  parts.push(p.model || '未填默认模型')
  if (!p.api_key) parts.push('未填 Key')
  if (p.context_length) parts.push(fmtContextLength(p.context_length) + ' 上下文')
  if (protos.length) parts.push(protos.join(' · '))
  if (mapCount) parts.push(mapCount + ' 映射')
  return parts.join(' · ')
}

const advancedOpen = ref({})

function advKey(name, proto) {
  return `${name}:${proto}`
}

function isAdvancedOpen(name, proto) {
  return !!advancedOpen.value[advKey(name, proto)]
}

function toggleAdvanced(name, proto) {
  const k = advKey(name, proto)
  advancedOpen.value[k] = !advancedOpen.value[k]
}

function hasAdvancedFields(name, proto) {
  const ep = props.draft.providers[name]?.protocols?.[proto]
  if (!ep) return false
  return !!(ep.api_key || ep.model || ep.auth_header || ep.override_model === false)
}

watch(
  providerNames,
  (names) => {    if (!names.length) {
      openProviders.value = []
      return
    }
    openProviders.value = openProviders.value.filter((n) => names.includes(n))
    names.forEach((name) => {
      PROTOS.forEach((p) => {
        if (hasAdvancedFields(name, p.key)) advancedOpen.value[advKey(name, p.key)] = true
      })
    })
  },
  { immediate: true },
)
</script>

<template>
  <section class="settings-section settings-section--flat">
    <div v-if="!providerNames.length" class="settings-empty">暂无厂商，点击顶部添加</div>

    <el-collapse v-else v-model="openProviders" class="provider-collapse">
      <el-collapse-item v-for="name in providerNames" :key="name" :name="name">
        <template #title>
          <div class="provider-collapse-title">
            <span class="provider-collapse-name">{{ name }}</span>
            <span class="provider-collapse-meta muted">{{ providerSummary(name) }}</span>
          </div>
        </template>

        <div class="provider-card">
          <div class="settings-subblock">
            <div class="settings-subblock-head">
              <div>
                <h3>基本信息</h3>
                <p class="desc">API Key、默认模型与上下文长度会被未单独覆盖的协议端点继承。</p>
              </div>
            </div>
            <el-form label-position="top" size="small" class="settings-form-compact">
              <el-row :gutter="10">
                <el-col :xs="24" :sm="8">
                  <el-form-item label="名称">
                    <el-input
                      :model-value="getDraftEdit('provider', name, name)"
                      @update:model-value="(v) => setDraftEdit('provider', name, v)"
                      @change="(v) => commitProviderName(name, v)"
                    />
                  </el-form-item>
                </el-col>
                <el-col :xs="24" :sm="16">
                  <el-form-item label="API Key">
                    <el-input v-model="draft.providers[name].api_key" show-password placeholder="必填" />
                  </el-form-item>
                </el-col>
                <el-col :xs="24" :sm="8">
                  <el-form-item label="默认上游模型">
                    <el-input v-model="draft.providers[name].model" placeholder="如 deepseek-chat" />
                  </el-form-item>
                </el-col>
                <el-col :xs="24" :sm="8">
                  <el-form-item label="上下文长度（tokens）">
                    <el-input-number
                      v-model="draft.providers[name].context_length"
                      :min="0"
                      :max="CONTEXT_MAX"
                      :step="1000"
                      :controls="false"
                      placeholder="留空 = 客户端默认"
                      style="width: 100%"
                    />
                  </el-form-item>
                </el-col>
                <el-col :xs="24" :sm="8">
                  <el-form-item label="认证头">
                    <InlineSelect
                      v-model="draft.providers[name].auth_header"
                      clearable
                      placeholder="默认 Bearer"
                      style="width: 100%"
                      :options="AUTH_OPTIONS"
                    />
                  </el-form-item>
                </el-col>
                <el-col :span="24">
                  <div class="provider-inline-actions">
                    <el-checkbox v-model="draft.providers[name].override_model">请求可覆盖模型名</el-checkbox>
                    <el-button type="danger" link size="small" @click="removeProvider(name)">删除厂商</el-button>
                  </div>
                </el-col>
              </el-row>
            </el-form>
          </div>

          <div class="settings-subblock">
            <div class="settings-subblock-head proto-head">
              <div>
                <h3>协议端点</h3>
                <p class="desc">勾选客户端会使用的协议；Base URL 必填，覆盖项留空时继承厂商默认。</p>
              </div>
              <div class="proto-toolbar">
                <el-check-tag
                  v-for="p in PROTOS"
                  :key="p.key"
                  :checked="isProtoEnabled(name, p.key)"
                  class="proto-tag"
                  @change="(v) => toggleProto(name, p.key, v)"
                >
                  {{ p.label }}
                </el-check-tag>
              </div>
            </div>

            <div v-if="!enabledProtos(name).length" class="proto-empty">
              未启用协议端点，点击上方标签启用
            </div>
            <div v-else class="proto-grid">
              <div v-for="p in enabledProtos(name)" :key="p.key" class="proto-panel">
                <div class="proto-panel-head">
                  <span class="proto-panel-title">{{ p.label }}</span>
                  <span class="muted">{{ p.hint }}</span>
                </div>
                <el-form label-position="top" size="small" class="settings-form-compact">
                  <el-form-item label="Base URL">
                    <el-input
                      v-model="draft.providers[name].protocols[p.key].base_url"
                      placeholder="https://api.example.com/v1"
                    />
                  </el-form-item>
                  <button
                    type="button"
                    class="proto-advanced-toggle"
                    :class="{ open: isAdvancedOpen(name, p.key) || hasAdvancedFields(name, p.key) }"
                    @click="toggleAdvanced(name, p.key)"
                  >
                    {{ isAdvancedOpen(name, p.key) ? '收起覆盖项' : '覆盖项（可选）' }}
                  </button>
                  <div v-show="isAdvancedOpen(name, p.key)" class="proto-advanced-fields">
                    <el-form-item label="覆盖 API Key">
                      <el-input
                        v-model="draft.providers[name].protocols[p.key].api_key"
                        show-password
                        placeholder="继承厂商"
                      />
                    </el-form-item>
                    <el-form-item label="覆盖模型">
                      <el-input v-model="draft.providers[name].protocols[p.key].model" placeholder="继承厂商" />
                    </el-form-item>
                    <el-form-item label="覆盖认证头">
                      <InlineSelect
                        v-model="draft.providers[name].protocols[p.key].auth_header"
                        clearable
                        placeholder="继承厂商"
                        style="width: 100%"
                        :options="AUTH_OPTIONS"
                      />
                    </el-form-item>
                    <el-checkbox v-model="draft.providers[name].protocols[p.key].override_model">
                      允许客户端覆盖该端点模型名
                    </el-checkbox>
                  </div>
                </el-form>
              </div>
            </div>
          </div>

          <div class="settings-subblock">
            <div class="provider-models-head">
              <div>
                <h3>模型映射</h3>
                <p class="desc">
                  客户端写死的模型名直连到本厂商；上游模型留空则用厂商默认；上下文长度留空继承厂商；
                  计费规则在「计费规则」页维护，这里按名称选择；倍率按模型配置，用于中转站折扣或加价，
                  留空或填 1 表示原价。
                </p>
              </div>
              <el-button type="primary" link size="small" @click="addModel(name)">添加映射</el-button>
            </div>
            <el-table
              :data="modelsForProvider(name)"
              size="small"
              class="settings-table"
              empty-text="暂无映射，客户端可直接使用厂商默认模型"
            >
              <el-table-column label="客户端模型名" min-width="140">
                <template #default="{ row }">
                  <el-input
                    size="small"
                    :model-value="getDraftEdit('model', row.name, isDraftModelKey(row.name) ? '' : row.name)"
                    placeholder="客户端模型名"
                    @update:model-value="(v) => setDraftEdit('model', row.name, v)"
                    @change="(v) => commitModelClientName(name, row.name, v)"
                  />
                </template>
              </el-table-column>
              <el-table-column label="上游模型（可选）" min-width="140">
                <template #default="{ row }">
                  <el-input
                    size="small"
                    :model-value="row.model"
                    :placeholder="row.inheritedModel ? `继承 ${row.inheritedModel}` : '继承厂商默认'"
                    @update:model-value="(v) => setUpstreamModel(row.name, v)"
                  />
                </template>
              </el-table-column>
              <el-table-column label="上下文长度（tokens）" min-width="140">
                <template #default="{ row }">
                  <el-input-number
                    size="small"
                    :model-value="row.context_length"
                    :min="0"
                    :max="CONTEXT_MAX"
                    :step="1000"
                    :controls="false"
                    placeholder="继承厂商"
                    style="width: 100%"
                    @update:model-value="(v) => setModelContextLength(row.name, v)"
                  />
                </template>
              </el-table-column>
              <el-table-column label="计费规则" min-width="140">
                <template #default="{ row }">
                  <el-select
                    :model-value="row.pricing"
                    size="small"
                    clearable
                    filterable
                    placeholder="未设置"
                    style="width: 100%"
                    @update:model-value="(v) => setModelPricing(row.name, v)"
                  >
                    <el-option v-for="r in pricingRules" :key="r" :label="r" :value="r" />
                  </el-select>
                </template>
              </el-table-column>
              <el-table-column label="倍率" min-width="100">
                <template #default="{ row }">
                  <el-input-number
                    size="small"
                    :model-value="row.multiplier"
                    :min="0"
                    :step="0.1"
                    :controls="false"
                    placeholder="1 = 原价"
                    style="width: 100%"
                    @update:model-value="(v) => setModelMultiplier(row.name, v)"
                  />
                </template>
              </el-table-column>
              <el-table-column label="" width="64" align="right">
                <template #default="{ row }">
                  <el-button type="danger" link size="small" @click="removeModel(row.name)">删除</el-button>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </div>
      </el-collapse-item>
    </el-collapse>
  </section>
</template>

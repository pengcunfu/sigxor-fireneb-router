<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { createKey, fetchKeys, revokeKey, runKeyTest, setKeyEnforcement } from '../api'
import { copyText } from '../utils/clipboard'
import { fmtMsShort, fmtTime } from '../utils/format'

const loading = ref(false)
const loaded = ref(false)
const loadError = ref('')
const state = ref({
  available: false,
  require_key: true,
  enforced: false,
  keys: [],
  connect: { models: [] },
})
const selectedId = ref('')
const requireKey = ref(true)
const switching = ref(false)
const revealed = reactive({})
const snippetTab = ref('json')

const dialogVisible = ref(false)
const creating = ref(false)
const draft = reactive({ name: '', expiry: '30d', customAt: null })

const statusMeta = {
  active: { label: '有效', type: 'success' },
  expired: { label: '已过期', type: 'warning' },
  revoked: { label: '已吊销', type: 'danger' },
}

const activeKeys = computed(() => (state.value.keys || []).filter((k) => k.status === 'active'))
const selectedKey = computed(
  () => activeKeys.value.find((k) => k.id === selectedId.value) || activeKeys.value[0] || null,
)
const connect = computed(() => state.value.connect || { models: [] })
const models = computed(() =>
  Array.isArray(connect.value.models) && connect.value.models.length
    ? connect.value.models
    : ['auto'],
)
// 快速接入里选中的请求模型：默认跟随配置里的默认模型（未设置时用 auto），
// 点击模型标签可临时切换，配置片段与 curl 同步更新。
const selectedModel = ref('')
const fallbackModel = computed(
  () => connect.value.default_model || connect.value.auto_model || 'auto',
)
const requestModel = computed(() => {
  const list = models.value
  if (selectedModel.value && list.includes(selectedModel.value)) return selectedModel.value
  const def = fallbackModel.value
  if (def && list.includes(def)) return def
  return list[0] || def || 'auto'
})
const running = ref(false)
const runResult = ref(null)

watch(
  models,
  (list) => {
    if (selectedModel.value && !list.includes(selectedModel.value)) selectedModel.value = ''
  },
  { immediate: true },
)

watch(
  activeKeys,
  (list) => {
    if (!list.length) {
      selectedId.value = ''
      return
    }
    if (!list.some((k) => k.id === selectedId.value)) selectedId.value = list[0].id
  },
  { immediate: true },
)

const snippetTabs = [
  { id: 'json', label: '通用参数' },
  { id: 'claude', label: 'Claude Code' },
  { id: 'codex', label: 'Codex' },
  { id: 'curl', label: 'curl' },
]

const snippets = computed(() => {
  const c = connect.value
  const base = c.base_url || 'http://127.0.0.1:4169'
  const openai = c.openai_base_url || base.replace(/\/$/, '') + '/v1'
  const token = selectedKey.value?.token || '<请先创建凭证>'
  const model = requestModel.value
  const modelList = models.value.map((m) => JSON.stringify(m)).join(', ')
  return {
    json: `{
  "base_url": ${JSON.stringify(base)},
  "api_key": ${JSON.stringify(token)},
  "model": ${JSON.stringify(model)},
  "models": [${modelList}]
}`,
    claude: `{
  "env": {
    "ANTHROPIC_BASE_URL": ${JSON.stringify(base)},
    "ANTHROPIC_AUTH_TOKEN": ${JSON.stringify(token)},
    "ANTHROPIC_MODEL": ${JSON.stringify(model)},
    "ANTHROPIC_DEFAULT_HAIKU_MODEL": ${JSON.stringify(model)},
    "ANTHROPIC_DEFAULT_SONNET_MODEL": ${JSON.stringify(model)},
    "ANTHROPIC_DEFAULT_OPUS_MODEL": ${JSON.stringify(model)}
  }
}`,
    codex: `model = ${JSON.stringify(model)}
model_provider = "fireneb-router"

[model_providers.fireneb-router]
name = "Fireneb Router"
base_url = ${JSON.stringify(openai)}
wire_api = "responses"
experimental_bearer_token = ${JSON.stringify(token)}`,
    curl: `curl "${openai}/chat/completions" \\
  -H "Authorization: Bearer ${token}" \\
  -H "Content-Type: application/json" \\
  -d '{"model":${JSON.stringify(model)},"messages":[{"role":"user","content":"你好"}]}'`,
  }
})

const snippet = computed(() => snippets.value[snippetTab.value] || '')

function maskToken(token) {
  if (!token) return ''
  if (token.length <= 18) return token
  return token.slice(0, 10) + '…' + token.slice(-6)
}

function toggleReveal(key) {
  revealed[key.id] = !revealed[key.id]
}

async function copy(text, label) {
  if (!text) return
  const ok = await copyText(text)
  if (ok) ElMessage.success(`已复制${label || ''}`)
  else ElMessage.error('复制失败，请手动选择文本复制')
}

// applyState 统一处理接口返回的状态，并同步开关的本地值。
function applyState(s) {
  if (!s) return
  state.value = s
  requireKey.value = s.require_key !== false
}

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    applyState(await fetchKeys())
  } catch (e) {
    loadError.value = e.message
  } finally {
    loading.value = false
    loaded.value = true
  }
}

// toggleEnforcement 切换强制校验开关；失败时把开关拨回原位。
async function toggleEnforcement(value) {
  switching.value = true
  try {
    const res = await setKeyEnforcement(value)
    applyState(res.state)
    ElMessage.success(value ? '已开启强制校验' : '已关闭强制校验')
    if (value && res.state && !res.state.enforced) {
      ElMessage.warning({
        message: '还没有访问凭证，当前调用不会被拦截；创建第一张凭证后立即生效。',
        duration: 7000,
        showClose: true,
      })
    }
  } catch (e) {
    requireKey.value = !value
    ElMessage.error('切换失败：' + e.message)
  } finally {
    switching.value = false
  }
}

function openCreate() {
  draft.name = ''
  draft.expiry = '30d'
  draft.customAt = null
  dialogVisible.value = true
}

function resolveExpiry() {
  if (draft.expiry === 'never') return null
  if (draft.expiry === 'custom') {
    const d = draft.customAt ? new Date(draft.customAt) : null
    if (!d || Number.isNaN(d.getTime())) throw new Error('请选择到期时间')
    if (d.getTime() <= Date.now()) throw new Error('到期时间必须晚于当前时间')
    return d.toISOString()
  }
  const offsets = {
    '1h': 60 * 60 * 1000,
    '1d': 24 * 60 * 60 * 1000,
    '7d': 7 * 24 * 60 * 60 * 1000,
    '30d': 30 * 24 * 60 * 60 * 1000,
  }
  const ms = offsets[draft.expiry]
  return new Date(Date.now() + ms).toISOString()
}

async function submitCreate() {
  let expiresAt
  try {
    expiresAt = resolveExpiry()
  } catch (e) {
    ElMessage.warning(e.message)
    return
  }
  const wasEnforced = state.value.enforced
  creating.value = true
  try {
    const res = await createKey({ name: draft.name, expires_at: expiresAt })
    applyState(res.state)
    if (res.key?.id) selectedId.value = res.key.id
    dialogVisible.value = false
    ElMessage.success('已创建访问凭证')
    if (!wasEnforced && res.state?.enforced) {
      ElMessage.warning({
        message:
          '已开启强制校验：所有调用都必须携带凭证。Claude Code / Codex 若仍使用旧的占位 token，请到对应页面重新点一次「一键接入」。',
        duration: 7000,
        showClose: true,
      })
    }
  } catch (e) {
    ElMessage.error('创建失败：' + e.message)
  } finally {
    creating.value = false
  }
}

async function doRevoke(key) {
  try {
    await ElMessageBox.confirm(
      `吊销「${key.name}」后，使用该凭证的客户端会立即收到 401，且无法恢复。`,
      '吊销访问凭证',
      {
        confirmButtonText: '吊销',
        cancelButtonText: '取消',
        type: 'warning',
      },
    )
  } catch {
    return
  }
  try {
    const res = await revokeKey(key.id)
    applyState(res.state)
    ElMessage.success('已吊销')
  } catch (e) {
    ElMessage.error('吊销失败：' + e.message)
  }
}

function disablePastDate(d) {
  return d.getTime() < Date.now() - 24 * 60 * 60 * 1000
}

// 切换模型或凭证后清掉旧结果，避免把上一次请求的响应当成本次结果。
watch([requestModel, selectedId], () => {
  runResult.value = null
})

function prettyBody(raw) {
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

async function runSnippet() {
  const key = selectedKey.value
  if (!key?.token) {
    ElMessage.warning('请先创建可用的访问凭证')
    return
  }
  running.value = true
  runResult.value = null
  try {
    runResult.value = await runKeyTest({
      key_id: key.id,
      model: requestModel.value,
      prompt: '你好',
    })
  } catch (e) {
    runResult.value = {
      ok: false,
      status: 0,
      duration_ms: 0,
      model: requestModel.value,
      error: e.message || '运行失败',
    }
  } finally {
    running.value = false
  }
}

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="keys-page">
    <el-alert
      v-if="loadError"
      :title="'访问凭证不可用：' + loadError"
      type="error"
      show-icon
      :closable="false"
    />
    <el-alert
      v-else-if="loaded && !state.available"
      title="凭证存储未启用"
      type="error"
      show-icon
      :closable="false"
    >
      <template #default>当前进程没有加载访问凭证文件，无法创建或吊销凭证。</template>
    </el-alert>
    <el-alert
      v-else-if="loaded && !state.require_key"
      title="强制校验已关闭"
      type="info"
      show-icon
      :closable="false"
    >
      <template #default>
        当前模型调用不校验凭证，即使已经创建了凭证也会直接放行。适合只在本机使用的场景；
        需要对外提供服务时请打开下方开关。
      </template>
    </el-alert>
    <el-alert
      v-else-if="loaded && state.enforced"
      title="强制校验已开启"
      type="success"
      show-icon
      :closable="false"
    >
      <template #default>
        所有模型调用（含本机请求）都必须携带有效凭证；未携带、已过期或已吊销的请求会返回 401。
        如果 Claude Code / Codex 仍在用旧的占位 Token，请到对应页面重新点一次「一键接入」。
      </template>
    </el-alert>
    <el-alert
      v-else-if="loaded"
      title="已开启强制校验，但还没有凭证"
      type="warning"
      show-icon
      :closable="false"
    >
      <template #default>
        当前没有访问凭证，模型调用不会被拦截。创建第一张凭证后立即开始校验。
      </template>
    </el-alert>

    <section class="settings-section keys-section">
      <div class="settings-toggle-row">
        <el-switch
          v-model="requireKey"
          :loading="switching"
          :disabled="!state.available"
          @change="toggleEnforcement"
        />
        <div class="settings-toggle-text">
          <h2>强制校验</h2>
          <p class="desc">
            开启后所有模型调用（含本机请求）都必须携带有效凭证；关闭后直接放行。
            开关写入 config.json，保存后立即生效，无需重启。
          </p>
          <p v-if="!state.available" class="desc">凭证存储未启用，当前无法切换。</p>
        </div>
      </div>
    </section>

    <section class="settings-section keys-section">
      <div class="settings-section-head">
        <div>
          <h2>快速接入</h2>
          <p class="desc">
            复制下面的 URL、模型名和凭证，直接填到客户端里。凭证保存在本机，可随时复制，请妥善保管。
          </p>
        </div>
        <el-select
          v-model="selectedId"
          size="small"
          class="keys-key-select"
          placeholder="选择凭证"
          :disabled="!activeKeys.length"
        >
          <el-option v-for="k in activeKeys" :key="k.id" :label="k.name" :value="k.id" />
        </el-select>
      </div>

      <div v-if="!state.available" class="keys-empty">
        <span>凭证存储未启用，无法读取调用参数。</span>
      </div>
      <div v-else-if="!activeKeys.length" class="keys-empty">
        <span>还没有可用凭证，先创建一张再复制调用参数。</span>
        <el-button type="primary" size="small" @click="openCreate">新建凭证</el-button>
      </div>

      <template v-else>
        <div class="keys-fields">
          <div class="keys-field">
            <span class="keys-field-label">Claude Code Base URL</span>
            <code>{{ connect.base_url }}</code>
            <el-button size="small" text @click="copy(connect.base_url, ' Base URL')">复制</el-button>
          </div>
          <div class="keys-field">
            <span class="keys-field-label">OpenAI / Codex Base URL</span>
            <code>{{ connect.openai_base_url }}</code>
            <el-button size="small" text @click="copy(connect.openai_base_url, ' Base URL')">
              复制
            </el-button>
          </div>
          <div class="keys-field">
            <span class="keys-field-label">访问凭证</span>
            <code>{{ revealed[selectedKey.id] ? selectedKey.token : maskToken(selectedKey.token) }}</code>
            <span class="keys-field-actions">
              <el-button size="small" text @click="toggleReveal(selectedKey)">
                {{ revealed[selectedKey.id] ? '隐藏' : '显示' }}
              </el-button>
              <el-button size="small" text @click="copy(selectedKey.token, '凭证')">复制</el-button>
            </span>
          </div>
          <div class="keys-field keys-field--models">
            <span class="keys-field-label">可用模型（点击选用）</span>
            <el-tag
              v-for="m in models"
              :key="m"
              size="small"
              :effect="requestModel === m ? 'dark' : 'light'"
              class="keys-model-tag"
              :class="{ 'is-active': requestModel === m }"
              :title="`点击选择请求模型 ${m}`"
              @click="selectedModel = m"
            >
              {{ m }}
            </el-tag>
            <el-button size="small" text @click="copy(models.join('\n'), '模型列表')">复制</el-button>
          </div>
        </div>

        <div class="keys-snippet">
          <div class="keys-snippet-head">
            <div class="keys-snippet-tabs">
              <button
                v-for="tab in snippetTabs"
                :key="tab.id"
                type="button"
                :class="{ active: snippetTab === tab.id }"
                @click="snippetTab = tab.id"
              >
                {{ tab.label }}
              </button>
            </div>
            <div class="keys-snippet-actions">
              <el-button
                v-if="snippetTab === 'curl'"
                size="small"
                type="primary"
                :loading="running"
                @click="runSnippet"
              >
                运行
              </el-button>
              <el-button size="small" @click="copy(snippet, '配置片段')">复制全部</el-button>
            </div>
          </div>
          <pre class="keys-snippet-body">{{ snippet }}</pre>
          <div v-if="snippetTab === 'curl' && runResult" class="keys-run-result">
            <div class="keys-run-meta">
              <el-tag size="small" :type="runResult.ok ? 'success' : 'danger'">
                {{ runResult.status ? `HTTP ${runResult.status}` : '请求失败' }}
              </el-tag>
              <span v-if="runResult.duration_ms">耗时 {{ fmtMsShort(runResult.duration_ms) }}</span>
              <span v-if="runResult.model">模型 {{ runResult.model }}</span>
              <span v-if="runResult.error" class="keys-run-error">{{ runResult.error }}</span>
            </div>
            <template v-if="runResult.content">
              <div class="keys-run-label">回复内容</div>
              <pre class="keys-run-content">{{ runResult.content }}</pre>
            </template>
            <details v-if="runResult.body" class="keys-run-raw">
              <summary>原始响应</summary>
              <pre>{{ prettyBody(runResult.body) }}</pre>
            </details>
          </div>
        </div>
      </template>
    </section>

    <section class="settings-section keys-section">
      <div class="settings-section-head">
        <div>
          <h2>访问凭证</h2>
          <p class="desc">
            吊销后立即失效，记录会保留在列表里。是否强制校验由上方开关决定。
          </p>
        </div>
        <div class="keys-head-actions">
          <el-button size="small" :loading="loading" @click="load">刷新</el-button>
          <el-button
            size="small"
            type="primary"
            :disabled="!state.available"
            @click="openCreate"
          >
            新建凭证
          </el-button>
        </div>
      </div>

      <el-table
        :data="state.keys"
        size="small"
        class="settings-table keys-table"
        empty-text="还没有访问凭证"
      >
        <el-table-column label="名称" min-width="150">
          <template #default="{ row }">
            <span>{{ row.name }}</span>
            <el-tag v-if="row.local" size="small" type="info" class="keys-local-tag">本机接入</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="凭证" min-width="300">
          <template #default="{ row }">
            <div class="keys-token-cell">
              <code>{{ revealed[row.id] ? row.token : maskToken(row.token) }}</code>
              <el-button link size="small" @click="toggleReveal(row)">
                {{ revealed[row.id] ? '隐藏' : '显示' }}
              </el-button>
              <el-button link size="small" @click="copy(row.token, '凭证')">复制</el-button>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="88">
          <template #default="{ row }">
            <el-tag :type="(statusMeta[row.status] || statusMeta.active).type" size="small">
              {{ (statusMeta[row.status] || statusMeta.active).label }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="到期时间" width="158">
          <template #default="{ row }">
            {{ row.expires_at ? fmtTime(row.expires_at) : '永不过期' }}
          </template>
        </el-table-column>
        <el-table-column label="最近使用" width="158">
          <template #default="{ row }">
            {{ row.last_used_at ? fmtTime(row.last_used_at) : '-' }}
          </template>
        </el-table-column>
        <el-table-column label="创建时间" width="158">
          <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="80" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="row.status === 'active'"
              link
              type="danger"
              size="small"
              @click="doRevoke(row)"
            >
              吊销
            </el-button>
            <span v-else class="muted">—</span>
          </template>
        </el-table-column>
      </el-table>
    </section>

    <el-dialog
      v-model="dialogVisible"
      title="新建访问凭证"
      width="460px"
      :close-on-click-modal="false"
      append-to-body
    >
      <el-form label-position="top" size="small" @submit.prevent>
        <el-form-item label="名称">
          <el-input
            v-model="draft.name"
            maxlength="64"
            placeholder="例如：家里笔记本 / 测试脚本"
            @keyup.enter="submitCreate"
          />
        </el-form-item>
        <el-form-item label="有效期">
          <el-radio-group v-model="draft.expiry" class="keys-expiry-group">
            <el-radio-button value="1h">1 小时</el-radio-button>
            <el-radio-button value="1d">1 天</el-radio-button>
            <el-radio-button value="7d">7 天</el-radio-button>
            <el-radio-button value="30d">30 天</el-radio-button>
            <el-radio-button value="never">永不过期</el-radio-button>
            <el-radio-button value="custom">自定义</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="draft.expiry === 'custom'" label="到期时间">
          <el-date-picker
            v-model="draft.customAt"
            type="datetime"
            placeholder="选择日期时间"
            style="width: 100%"
            :disabled-date="disablePastDate"
          />
        </el-form-item>
      </el-form>
      <p class="keys-dialog-hint">
        创建后立即生效。强制校验开关开启时，所有模型调用（含本机）都必须携带有效凭证。
      </p>
      <template #footer>
        <el-button size="small" @click="dialogVisible = false">取消</el-button>
        <el-button size="small" type="primary" :loading="creating" @click="submitCreate">
          创建
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

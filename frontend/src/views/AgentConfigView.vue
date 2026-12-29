<script setup>
import { computed, onBeforeUnmount, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  applyAgentSetup,
  fetchAgentConfig,
  fetchAgentConfigs,
  fetchAgentSetup,
  restoreAgentSetup,
  saveAgentConfig,
} from '../api'
import { fmtBytes, fmtTime } from '../utils/format'
import CodeEditor from '../components/CodeEditor.vue'

const props = defineProps({
  target: { type: String, required: true },
  label: { type: String, default: '' },
})

// 切换菜单时组件会销毁，用模块级缓存记住未保存的草稿，回来时还在。
const draftCache = new Map()

const loading = ref(false)
const saving = ref(false)
const loadError = ref('')
const files = ref({})
const activeId = ref('')
const setup = ref(null)
const applying = ref(false)
const restoring = ref(false)

const targetLabel = computed(
  () => props.label || (props.target === 'claude' ? 'Claude Code' : props.target === 'codex' ? 'Codex' : props.target),
)

function fmtContextLength(n) {
  if (!n) return ''
  if (n >= 1000000 && n % 100000 === 0) return n / 1000000 + 'M'
  if (n >= 1000 && n % 1000 === 0) return n / 1000 + 'k'
  return String(n)
}

const fileList = computed(() => Object.values(files.value))
const active = computed(() => files.value[activeId.value] || null)
const dirty = computed(() => !!active.value && active.value.content !== active.value.savedContent)
const anyDirty = computed(() =>
  Object.values(files.value).some((f) => f.content !== f.savedContent),
)
const lineCount = computed(() => {
  const text = active.value?.content || ''
  return text === '' ? 0 : text.split('\n').length
})

// JSON 实时校验：切换页签、输入时都能立刻看到是否合法。
const jsonCheck = computed(() => {
  const f = active.value
  if (!f || f.language !== 'json') return { applicable: false, ok: true, empty: false, message: '' }
  const text = f.content
  if (text.trim() === '') {
    return { applicable: true, ok: false, empty: true, message: '' }
  }
  try {
    JSON.parse(text)
    return { applicable: true, ok: true, empty: false, message: '' }
  } catch (e) {
    return { applicable: true, ok: false, empty: false, message: jsonErrorHint(text, e) }
  }
})

const editorText = computed({
  get: () => active.value?.content ?? '',
  set: (v) => {
    if (active.value) active.value.content = v
  },
})

function isDirty(f) {
  return f.content !== f.savedContent
}

// jsonErrorHint 尽量把浏览器给出的 position 转成行列号。
function jsonErrorHint(text, err) {
  const msg = String(err && err.message ? err.message : err)
  const m = /position (\d+)/.exec(msg)
  if (!m) return msg
  const idx = Math.min(Number(m[1]), text.length)
  const before = text.slice(0, idx)
  const line = before.split('\n').length
  const col = idx - before.lastIndexOf('\n')
  return `第 ${line} 行第 ${col} 列：${msg}`
}

async function loadTarget() {
  loading.value = true
  loadError.value = ''
  try {
    const data = await fetchAgentConfigs()
    const t = (data?.targets || []).find((x) => x.id === props.target)
    if (!t) throw new Error(`未找到 ${props.target} 的配置文件`)
    const next = {}
    for (const meta of t.files || []) {
      const snap = await fetchAgentConfig(props.target, meta.id)
      next[meta.id] = {
        id: meta.id,
        label: snap.label || meta.label || meta.id,
        path: snap.path || meta.path || '',
        language: snap.language || meta.language || '',
        exists: !!snap.exists,
        size: snap.size || 0,
        modified: snap.modified || '',
        content: snap.content || '',
        savedContent: snap.content || '',
      }
    }
    files.value = next
    activeId.value = (t.files && t.files[0] && t.files[0].id) || Object.keys(next)[0] || ''
  } catch (e) {
    loadError.value = e.message
  } finally {
    loading.value = false
  }
}

function restoreOrLoad() {
  loadSetup()
  const cached = draftCache.get(props.target)
  if (cached) {
    files.value = cached.files
    activeId.value = cached.activeId
    return
  }
  loadTarget()
}

async function loadSetup() {
  try {
    setup.value = await fetchAgentSetup(props.target)
  } catch {
    setup.value = null
  }
}

// refreshFromDisk 放弃本地草稿，重新读取磁盘内容与接入状态。
async function refreshFromDisk() {
  draftCache.delete(props.target)
  await Promise.all([loadTarget(), loadSetup()])
}

async function applySetup() {
  const endpoint = setup.value?.endpoint || ''
  const lines = []
  if (anyDirty.value) {
    lines.push('当前有未保存的修改，接入后会从磁盘重新加载，未保存内容将丢失。')
  }
  lines.push(
    `将把 ${targetLabel.value} 的配置指向 SigXorRouter 燧岚路由（${endpoint || '本机代理'}），并保存接入前的配置快照，之后可一键还原。`,
  )
  if (setup.value?.current) lines.push(`当前配置：${setup.value.current}`)
  try {
    await ElMessageBox.confirm(lines.join('\n\n'), '一键接入', {
      confirmButtonText: '接入',
      cancelButtonText: '取消',
      type: 'warning',
    })
  } catch {
    return
  }
  applying.value = true
  try {
    const res = await applyAgentSetup(props.target)
    if (res?.status) setup.value = res.status
    const count = (res?.changed || []).length
    ElMessage.success(count ? `已接入，更新 ${count} 个文件` : '配置已是接入状态')
    await refreshFromDisk()
  } catch (e) {
    ElMessage.error('接入失败：' + e.message)
  } finally {
    applying.value = false
  }
}

async function restoreSetup() {
  try {
    await ElMessageBox.confirm(
      `将恢复 ${targetLabel.value} 接入前的配置，当前的 SigXorRouter 燧岚路由 接入设置会被覆盖。`,
      '还原原配置',
      { confirmButtonText: '还原', cancelButtonText: '取消', type: 'warning' },
    )
  } catch {
    return
  }
  restoring.value = true
  try {
    const res = await restoreAgentSetup(props.target)
    if (res?.status) setup.value = res.status
    ElMessage.success('已还原原配置')
    await refreshFromDisk()
  } catch (e) {
    ElMessage.error('还原失败：' + e.message)
  } finally {
    restoring.value = false
  }
}

async function reload() {
  if (anyDirty.value) {
    try {
      await ElMessageBox.confirm(
        '有未保存的修改，重新加载会丢弃它们。',
        '重新加载',
        { confirmButtonText: '丢弃并重载', cancelButtonText: '取消', type: 'warning' },
      )
    } catch {
      return
    }
  }
  draftCache.delete(props.target)
  await loadTarget()
}

async function save() {
  const f = active.value
  if (!f || !dirty.value) return
  if (f.language === 'json' && !jsonCheck.value.ok) {
    ElMessage.error(jsonCheck.value.empty ? '内容为空，请先输入 JSON' : jsonCheck.value.message)
    return
  }
  saving.value = true
  try {
    const res = await saveAgentConfig(props.target, f.id, f.content)
    f.savedContent = f.content
    f.exists = true
    f.size = res?.size || f.size
    f.modified = new Date().toISOString()
    if (res?.unchanged) ElMessage.info('内容与磁盘一致，未写入')
    else if (res?.backup) ElMessage.success('已保存，原文件已备份')
    else ElMessage.success('已保存')
    await loadSetup()
  } catch (e) {
    ElMessage.error('保存失败：' + e.message)
  } finally {
    saving.value = false
  }
}

function formatJson() {
  const f = active.value
  if (!f) return
  try {
    const obj = JSON.parse(f.content)
    f.content = JSON.stringify(obj, null, 2) + '\n'
    ElMessage.success('已格式化')
  } catch (e) {
    ElMessage.error('JSON 有误，无法格式化：' + e.message)
  }
}

function snapshotForCache() {
  if (Object.keys(files.value).length === 0) return
  draftCache.set(props.target, {
    activeId: activeId.value,
    files: JSON.parse(JSON.stringify(files.value)),
  })
}

onBeforeUnmount(snapshotForCache)
restoreOrLoad()
</script>

<template>
  <div v-loading="loading" class="agent-config-page">
    <div class="agent-config-bar">
      <div class="settings-tab-bar agent-config-tabs" role="tablist" aria-label="配置文件">
        <button
          v-for="f in fileList"
          :key="f.id"
          type="button"
          role="tab"
          class="settings-tab"
          :class="{ active: f.id === activeId }"
          :aria-selected="f.id === activeId"
          @click="activeId = f.id"
        >
          <span class="settings-tab-text">{{ f.label || f.id }}</span>
          <span v-if="isDirty(f)" class="agent-dirty-dot" title="有未保存的修改" />
        </button>
      </div>
      <span class="spacer" />
      <span v-if="active" class="muted agent-config-path" :title="active.path">
        {{ active.path }}
      </span>
      <div class="agent-config-actions">
        <el-button size="small" :loading="loading" @click="reload">重新加载</el-button>
        <el-button v-if="active && active.language === 'json'" size="small" @click="formatJson">
          格式化
        </el-button>
        <el-button type="primary" size="small" :disabled="!dirty" :loading="saving" @click="save">
          保存
        </el-button>
      </div>
    </div>

    <div v-if="setup" class="agent-setup" :class="{ integrated: setup.integrated }">
      <span class="agent-badge" :class="setup.integrated ? 'ok' : 'warn'">
        {{ setup.integrated ? '已接入 SigXorRouter 燧岚路由' : '未接入 SigXorRouter 燧岚路由' }}
      </span>
      <span class="muted agent-setup-current" :title="setup.current">
        当前：{{ setup.current || '未配置' }}
      </span>
      <span class="muted agent-setup-endpoint">接入地址：{{ setup.endpoint }}</span>
      <span v-if="setup.context_length" class="muted agent-setup-endpoint">
        上下文窗口：{{ fmtContextLength(setup.context_length) }}
      </span>
      <span class="spacer" />
      <el-button
        size="small"
        :type="setup.integrated ? 'default' : 'primary'"
        :loading="applying"
        @click="applySetup"
      >
        {{ setup.integrated ? '更新接入' : '一键接入' }}
      </el-button>
      <el-button v-if="setup.can_restore" size="small" :loading="restoring" @click="restoreSetup">
        还原原配置
      </el-button>
    </div>

    <el-alert
      v-if="loadError"
      :title="loadError"
      type="error"
      show-icon
      :closable="false"
      class="agent-config-alert"
    />

    <template v-else-if="active">
      <div class="agent-config-meta">
        <span v-if="!active.exists" class="agent-badge warn">文件不存在，保存后创建</span>
        <span v-else class="muted">已存在 · {{ fmtBytes(active.size) }}</span>
        <span
          v-if="active.language === 'json'"
          class="agent-badge"
          :class="jsonCheck.empty ? 'warn' : jsonCheck.ok ? 'ok' : 'bad'"
        >
          {{ jsonCheck.empty ? '空文件' : jsonCheck.ok ? 'JSON 有效' : 'JSON 有误' }}
        </span>
        <span v-else-if="active.language === 'toml'" class="agent-badge">TOML</span>
        <span v-else-if="active.language === 'yaml'" class="agent-badge">YAML</span>
        <span v-if="dirty" class="agent-badge warn">未保存</span>
        <span class="spacer" />
        <span class="muted">{{ lineCount }} 行</span>
        <span v-if="active.modified" class="muted">修改于 {{ fmtTime(active.modified) }}</span>
      </div>
      <p v-if="jsonCheck.message" class="agent-config-error">{{ jsonCheck.message }}</p>
      <CodeEditor
        v-model="editorText"
        :language="active.language"
        @save="save"
      />
    </template>

    <div v-else-if="!loading && !loadError" class="settings-empty">没有可编辑的配置文件</div>
  </div>
</template>

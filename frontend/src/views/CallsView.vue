<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { fetchCallDetail, fetchCalls, watchStats } from '../api'
import InlineSelect from '../components/InlineSelect.vue'
import { fmtBytes, fmtCacheRate, fmtInt, fmtMoney, fmtMsShort, fmtTime } from '../utils/format'

const props = defineProps({
  active: { type: Boolean, default: true },
})
const emit = defineEmits(['updated'])

const loading = ref(false)
const calls = ref([])
const range = ref('24h')
const customDay = ref('')
const autoRefresh = ref(true)
const limit = ref(100)
let stopWatch = null
let reloading = false
let queued = false

// 调用详情弹窗：列表只带摘要，点开后才按 id 拉取请求 / 响应内容。
const detailVisible = ref(false)
const detailLoading = ref(false)
const detailError = ref('')
const detail = ref(null)
const detailRow = ref(null)
const detailTab = ref('request')
const showRawResponse = ref(false)

const rows = computed(() =>
  (calls.value || []).map((c) => {
    const cacheRead = c.cache_read_tokens ?? 0
    const cacheWrite = c.cache_write_tokens ?? 0
    const input = c.input_tokens ?? 0
    const cacheTotal = cacheRead + cacheWrite
    // 输入已扣除缓存命中，三项相加才是本次请求的提示总量。
    const promptTotal = input + cacheTotal
    return {
      ...c,
      timeLabel: fmtTime(c.ts),
      modelLabel: c.model || '透传',
      pathLabel: `${c.method || 'GET'} ${c.path || ''}`.trim(),
      upstreamLabel: c.upstream || `${c.method || 'GET'} ${c.path || ''}`.trim() || '—',
      latencyLabel: fmtMsShort(c.latency_ms),
      bytesLabel: fmtBytes(c.bytes),
      tokenIn: fmtInt(input),
      tokenOut: fmtInt(c.output_tokens),
      tokenCache: fmtInt(cacheTotal),
      hasCache: cacheTotal > 0,
      cacheRate: fmtCacheRate(cacheRead, promptTotal),
      // 未命中价格规则的调用显示占位符，避免把「免费」和「没配置」混在一起。
      costLabel: c.priced ? fmtMoney(c.cost, c.currency) : '—',
      // 审计来源：客户端 IP + 命中的访问凭证名称。
      sourceLabel: [c.client_ip, c.key_name].filter(Boolean).join(' · ') || '—',
      sourceTitle: [c.user_agent, c.request_id ? `请求 ID ${c.request_id}` : '']
        .filter(Boolean)
        .join('\n'),
      ok: c.status >= 200 && c.status < 400,
    }
  }),
)

const detailTitle = computed(() => {
  const row = detailRow.value
  if (!row) return '调用详情'
  return `调用详情 · ${row.timeLabel} · ${row.modelLabel}`
})

const requestText = computed(() => {
  const raw = detail.value?.request_body || ''
  if (!raw) return '（没有请求体）'
  // 极端超长请求体（>64 MB）会被截断，JSON 解析失败时直接展示原始文本。
  return prettyJSON(raw) || raw
})

const responseText = computed(() => {
  const raw = detail.value?.response_body || ''
  if (!raw) return '（上游没有返回响应体）'
  if (showRawResponse.value) return raw
  return formatResponseBody(raw)
})

function prettyJSON(raw) {
  const text = String(raw || '').trim()
  if (!text) return ''
  try {
    return JSON.stringify(JSON.parse(text), null, 2)
  } catch {
    return ''
  }
}

// 流式响应把正文拆在很多 data: 帧里，尽量拼回用户看到的文本；
// 解析不出来时退回原始报文，保证详情永远有内容可看。
function extractSseText(raw) {
  let out = ''
  for (const line of raw.split(/\r?\n/)) {
    if (!line.startsWith('data:')) continue
    const payload = line.slice(5).trim()
    if (!payload || payload === '[DONE]') continue
    let obj
    try {
      obj = JSON.parse(payload)
    } catch {
      continue
    }
    if (typeof obj.delta?.text === 'string') out += obj.delta.text
    if (typeof obj.delta === 'string') out += obj.delta
    const choice = obj.choices?.[0]
    if (typeof choice?.delta?.content === 'string') out += choice.delta.content
    if (typeof choice?.message?.content === 'string') out += choice.message.content
    if (typeof obj.response?.output_text === 'string') out += obj.response.output_text
    if (obj.type === 'message' && Array.isArray(obj.content)) {
      out += obj.content
        .filter((b) => b?.type === 'text' && typeof b.text === 'string')
        .map((b) => b.text)
        .join('')
    }
  }
  return out
}

function formatResponseBody(raw) {
  const asJSON = prettyJSON(raw)
  if (asJSON) return asJSON
  const text = extractSseText(raw)
  return text || raw
}

async function openDetail(row) {
  detailRow.value = row
  detailVisible.value = true
  detail.value = null
  detailError.value = ''
  detailTab.value = 'request'
  showRawResponse.value = false
  if (!row?.id) {
    detailError.value = '这条记录没有详情 id（旧版本数据），无法查看内容'
    return
  }
  detailLoading.value = true
  try {
    detail.value = await fetchCallDetail(row.id)
  } catch (e) {
    detailError.value = e.message || '读取详情失败'
  } finally {
    detailLoading.value = false
  }
}

async function load() {
  if (reloading) {
    queued = true
    return
  }
  reloading = true
  loading.value = calls.value.length === 0
  try {
    const params = { limit: limit.value }
    if (range.value === 'custom') {
      if (customDay.value) params.since = customDay.value
    } else if (range.value) {
      params.since = range.value
    }
    calls.value = await fetchCalls(params)
    emit('updated', '更新于 ' + fmtTime(new Date().toISOString()))
  } catch (e) {
    ElMessage.error('加载调用记录失败：' + e.message)
  } finally {
    reloading = false
    loading.value = false
    if (queued) {
      queued = false
      load()
    }
  }
}

function startWatch() {
  stopWatch?.()
  stopWatch = null
  if (!props.active || !autoRefresh.value) return
  // watchStats 内部会在推送不可用时自动回退轮询。
  stopWatch = watchStats(load).close
}

watch([() => props.active, autoRefresh], startWatch)
watch([range, limit], () => {
  if (range.value !== 'custom') load()
})
watch(customDay, () => {
  if (range.value === 'custom') load()
})

onMounted(() => {
  // startWatch 建立连接后会立即触发一次 load，这里不再重复请求。
  startWatch()
  if (!autoRefresh.value) load()
})
onUnmounted(() => {
  stopWatch?.()
  stopWatch = null
})
</script>

<template>
  <div v-loading="loading" class="calls-page">
    <div class="calls-toolbar">
      <InlineSelect
        v-model="range"
        size="small"
        style="width: 108px"
        :options="[
          { label: '全部', value: '' },
          { label: '今天', value: 'today' },
          { label: '昨天', value: 'yesterday' },
          { label: '24 小时', value: '24h' },
          { label: '7 天', value: '7d' },
          { label: '按日', value: 'custom' },
        ]"
      />
      <el-date-picker
        v-if="range === 'custom'"
        v-model="customDay"
        type="date"
        size="small"
        value-format="YYYY-MM-DD"
        placeholder="日期"
        style="width: 128px"
      />
      <InlineSelect
        v-model="limit"
        size="small"
        style="width: 96px"
        :options="[
          { label: '50 条', value: 50 },
          { label: '100 条', value: 100 },
          { label: '200 条', value: 200 },
          { label: '500 条', value: 500 },
        ]"
      />
      <el-switch v-model="autoRefresh" size="small" inline-prompt active-text="实时" inactive-text="手动" />
      <el-button size="small" @click="load">刷新</el-button>
      <span class="muted">{{ rows.length }} 条</span>
    </div>

    <section class="calls-panel">
      <div v-if="!rows.length" class="calls-empty">暂无数据</div>
      <div v-else class="calls-scroll">
        <div class="calls-list-head" aria-hidden="true">
          <span>时间 / 状态 / 厂商 / 时段 / 协议 / 耗时 / 字节</span>
          <span>模型 / 上游</span>
          <span>Token / 缓存 / 费用 / 来源</span>
        </div>
        <article
          v-for="(row, idx) in rows"
          :key="row.id || idx"
          class="call-row call-row--clickable"
          :class="{ 'call-row--alt': idx % 2 === 1 }"
          role="button"
          tabindex="0"
          title="点击查看请求与响应内容"
          @click="openDetail(row)"
          @keydown.enter="openDetail(row)"
        >
          <p class="call-line call-line--meta">
            <time>{{ row.timeLabel }}</time>
            <span class="call-sep">·</span>
            <span class="call-status" :class="{ ok: row.ok, bad: !row.ok }">{{ row.status }}</span>
            <span class="call-sep">·</span>
            <span>{{ row.provider || '—' }}</span>
            <span class="call-sep">·</span>
            <span>{{ row.window || '—' }}</span>
            <span class="call-sep">·</span>
            <span>{{ row.protocol || '—' }}</span>
            <span class="call-sep">·</span>
            <span>{{ row.latencyLabel }}</span>
            <span class="call-sep">·</span>
            <span>{{ row.bytesLabel }}</span>
          </p>
          <p class="call-line call-line--detail">
            <span class="call-label">模型</span>
            <span class="call-val">{{ row.modelLabel }}</span>
            <span class="call-sep">·</span>
            <span class="call-label">上游</span>
            <span class="call-val" :title="row.upstreamLabel">{{ row.upstreamLabel }}</span>
          </p>
          <p class="call-line call-line--detail">
            <span class="call-label">Token</span>
            <span class="call-val">
              {{ row.tokenIn }}/{{ row.tokenOut }}
              <span
                v-if="row.hasCache || row.cacheRate"
                class="call-token-cache"
                title="缓存率 = 缓存读 / (输入 + 缓存读 + 缓存写)"
              >
                <template v-if="row.hasCache"> · 缓存 {{ row.tokenCache }}</template>
                <template v-if="row.cacheRate"> · 缓存率 {{ row.cacheRate }}</template>
              </span>
            </span>
            <span class="call-sep">·</span>
            <span class="call-label">费用</span>
            <span class="call-val">{{ row.costLabel }}</span>
            <span class="call-sep">·</span>
            <span class="call-label">来源</span>
            <span class="call-val" :title="row.sourceTitle">{{ row.sourceLabel }}</span>
            <span class="call-sep">·</span>
            <span class="call-detail-hint">详情 ›</span>
          </p>
        </article>
      </div>
    </section>

    <el-dialog
      v-model="detailVisible"
      class="call-detail-dialog"
      :title="detailTitle"
      width="min(960px, 94vw)"
      align-center
      destroy-on-close
    >
      <div v-loading="detailLoading" class="call-detail-body">
        <p v-if="detailError" class="call-detail-empty">{{ detailError }}</p>
        <el-tabs v-else-if="detail" v-model="detailTab" class="call-detail-tabs">
          <el-tab-pane label="请求内容" name="request">
            <div class="call-detail-pane">
              <div class="call-detail-head">
                <span class="call-detail-meta">{{ detailRow?.method }} {{ detailRow?.path }}</span>
                <span v-if="detail.request_truncated" class="call-detail-warn">
                  内容过长，已截断，仅显示部分内容
                </span>
              </div>
              <pre class="call-detail-pre">{{ requestText }}</pre>
            </div>
          </el-tab-pane>
          <el-tab-pane label="响应内容" name="response">
            <div class="call-detail-pane">
              <div class="call-detail-head">
                <el-switch
                  v-model="showRawResponse"
                  size="small"
                  inline-prompt
                  active-text="原始"
                  inactive-text="文本"
                />
                <span v-if="detail.response_truncated" class="call-detail-warn">
                  内容过长，已截断
                </span>
              </div>
              <pre class="call-detail-pre">{{ responseText }}</pre>
            </div>
          </el-tab-pane>
        </el-tabs>
        <p v-else class="call-detail-empty">正在读取详情…</p>
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { fetchCallDetail, fetchCallFacets, fetchCallPage, watchStats } from '../api'
import InlineSelect from '../components/InlineSelect.vue'
import {
  fmtBytes,
  fmtCacheRate,
  fmtCompact,
  fmtInt,
  fmtMoney,
  fmtMsShort,
  fmtTime,
  pct,
} from '../utils/format'

const props = defineProps({
  active: { type: Boolean, default: true },
})
const emit = defineEmits(['updated'])

const loading = ref(false)
const calls = ref([])
const range = ref('24h')
const customDay = ref('')
const autoRefresh = ref(true)
const page = ref(1)
const pageSize = ref(50)
const total = ref(0)

// 筛选条件：服务端按时间范围过滤后再截取 limit 条。
const statusFilter = ref('')
const providerFilter = ref('')
const modelFilter = ref('')
const protocolFilter = ref('')
const windowFilter = ref('')
const keyFilter = ref('')
const minLatency = ref('')
const keywordInput = ref('')
const keyword = ref('')
// 下拉选项来自当前时间范围内的全部记录，不受已选筛选条件影响。
const facets = ref({ providers: [], models: [], protocols: [], windows: [], keys: [], statuses: [] })

let stopWatch = null
let reloading = false
let queued = false
let keywordTimer = null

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

// 筛选下拉选项：全部 + 当前时间范围内出现过的取值。
function facetOptions(values, allLabel) {
  return [{ label: allLabel, value: '' }, ...(values || []).map((v) => ({ label: v, value: v }))]
}

const statusOptions = computed(() => {
  const opts = [
    { label: '全部状态', value: '' },
    { label: '成功', value: 'ok' },
    { label: '失败', value: 'fail' },
  ]
  // 具体错误码单独列出，便于定位 429 / 502 等异常。
  for (const s of facets.value.statuses || []) {
    if (s < 200 || s >= 400) opts.push({ label: `HTTP ${s}`, value: String(s) })
  }
  return opts
})
const providerOptions = computed(() => facetOptions(facets.value.providers, '全部厂商'))
const modelOptions = computed(() => facetOptions(facets.value.models, '全部模型'))
const protocolOptions = computed(() => facetOptions(facets.value.protocols, '全部协议'))
const windowOptions = computed(() => facetOptions(facets.value.windows, '全部时段'))
const keyOptions = computed(() => facetOptions(facets.value.keys, '全部凭证'))
const latencyOptions = [
  { label: '全部耗时', value: '' },
  { label: '≥ 1 秒', value: 1000 },
  { label: '≥ 5 秒', value: 5000 },
  { label: '≥ 10 秒', value: 10000 },
  { label: '≥ 30 秒', value: 30000 },
]

const hasActiveFilter = computed(
  () =>
    !!(
      statusFilter.value ||
      providerFilter.value ||
      modelFilter.value ||
      protocolFilter.value ||
      windowFilter.value ||
      keyFilter.value ||
      minLatency.value ||
      keyword.value
    ),
)

// 当前列表的汇总，用于筛选后快速判断规模、成功率、耗时与费用。
const summary = computed(() => {
  const list = rows.value
  if (!list.length) return null
  let ok = 0
  let latency = 0
  let input = 0
  let output = 0
  let cacheRead = 0
  let cacheWrite = 0
  let unpriced = 0
  const costs = new Map()
  for (const r of list) {
    if (r.ok) ok++
    latency += r.latency_ms || 0
    input += r.input_tokens || 0
    output += r.output_tokens || 0
    cacheRead += r.cache_read_tokens || 0
    cacheWrite += r.cache_write_tokens || 0
    if (r.priced) {
      const cur = r.currency || ''
      costs.set(cur, (costs.get(cur) || 0) + (r.cost || 0))
    } else {
      unpriced++
    }
  }
  const total = list.length
  const promptTotal = input + cacheRead + cacheWrite
  return {
    total,
    ok,
    failed: total - ok,    okRate: pct(ok, total),
    avgLatency: fmtMsShort(Math.round(latency / total)),
    tokens: fmtCompact(input + output + cacheRead + cacheWrite),
    cacheRate: fmtCacheRate(cacheRead, promptTotal),
    costLabel: [...costs.entries()]
      .map(([cur, amount]) => fmtMoney(amount, cur))
      .join(' + '),
    unpriced,
  }
})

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

function rangeParams() {
  const p = {}
  if (range.value === 'custom') {
    if (customDay.value) p.since = customDay.value
  } else if (range.value) {
    p.since = range.value
  }
  return p
}

function callParams() {
  return {
    ...rangeParams(),
    limit: pageSize.value,
    offset: (page.value - 1) * pageSize.value,
    status: statusFilter.value,
    provider: providerFilter.value,
    model: modelFilter.value,
    protocol: protocolFilter.value,
    window: windowFilter.value,
    key: keyFilter.value,
    min_latency_ms: minLatency.value,
    q: keyword.value,
  }
}

function resetFilters() {
  statusFilter.value = ''
  providerFilter.value = ''
  modelFilter.value = ''
  protocolFilter.value = ''
  windowFilter.value = ''
  keyFilter.value = ''
  minLatency.value = ''
  keywordInput.value = ''
  keyword.value = ''
}

async function load() {
  if (reloading) {
    queued = true
    return
  }
  reloading = true
  loading.value = calls.value.length === 0
  try {
    const [result, facetData] = await Promise.all([
      fetchCallPage(callParams()),
      fetchCallFacets(rangeParams()).catch(() => null),
    ])
    calls.value = result.calls
    total.value = result.total
    if (facetData) facets.value = facetData
    // 数据减少后当前页可能越界，回到最后一页重新加载。
    if (!result.calls.length && result.total > 0 && page.value > 1) {
      page.value = Math.max(1, Math.ceil(result.total / pageSize.value))
      return
    }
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

// 筛选条件变化时回到第一页；分页或每页条数变化时按新页码加载。
function reloadFromFirstPage() {
  if (page.value !== 1) page.value = 1
  else load()
}

function startWatch() {
  stopWatch?.()
  stopWatch = null
  if (!props.active || !autoRefresh.value) return
  // watchStats 内部会在推送不可用时自动回退轮询。
  stopWatch = watchStats(load).close
}

watch([() => props.active, autoRefresh], startWatch)
watch([page, pageSize], ([p, ps], [oldP, oldPs]) => {
  if (ps !== oldPs && p !== 1) {
    page.value = 1
    return
  }
  load()
})
watch([range, statusFilter, providerFilter, modelFilter, protocolFilter, windowFilter, keyFilter, minLatency, keyword], () => {
  reloadFromFirstPage()
})
watch(customDay, () => {
  if (range.value === 'custom') reloadFromFirstPage()
})
// 关键词输入防抖，避免每敲一个字都请求一次。
watch(keywordInput, (v) => {
  clearTimeout(keywordTimer)
  keywordTimer = setTimeout(() => {
    keyword.value = (v || '').trim()
  }, 300)
})

onMounted(() => {
  // startWatch 建立连接后会立即触发一次 load，这里不再重复请求。
  startWatch()
  if (!autoRefresh.value) load()
})
onUnmounted(() => {
  stopWatch?.()
  stopWatch = null
  clearTimeout(keywordTimer)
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
      <el-switch v-model="autoRefresh" size="small" inline-prompt active-text="实时" inactive-text="手动" />
      <el-button size="small" @click="load">刷新</el-button>
    </div>

    <div class="calls-filters">
      <InlineSelect
        v-model="statusFilter"
        size="small"
        style="width: 100px"
        placeholder="状态"
        :options="statusOptions"
      />
      <InlineSelect
        v-model="providerFilter"
        size="small"
        style="width: 112px"
        placeholder="厂商"
        :options="providerOptions"
      />
      <InlineSelect
        v-model="modelFilter"
        size="small"
        style="width: 150px"
        placeholder="模型"
        :options="modelOptions"
      />
      <InlineSelect
        v-model="protocolFilter"
        size="small"
        style="width: 108px"
        placeholder="协议"
        :options="protocolOptions"
      />
      <InlineSelect
        v-model="windowFilter"
        size="small"
        style="width: 108px"
        placeholder="时段"
        :options="windowOptions"
      />
      <InlineSelect
        v-if="keyOptions.length > 1 || keyFilter"
        v-model="keyFilter"
        size="small"
        style="width: 116px"
        placeholder="凭证"
        :options="keyOptions"
      />
      <InlineSelect
        v-model="minLatency"
        size="small"
        style="width: 100px"
        placeholder="耗时"
        :options="latencyOptions"
      />
      <el-input
        v-model="keywordInput"
        size="small"
        clearable
        style="width: 200px"
        placeholder="搜索模型 / 上游 / IP / 请求 ID"
      />
      <el-button v-if="hasActiveFilter" size="small" @click="resetFilters">重置筛选</el-button>
    </div>

    <div v-if="summary" class="calls-summary">
      <span>本页 {{ summary.total }} 条<template v-if="total !== summary.total"> · 共 {{ total }} 条</template></span>
      <span>成功 {{ summary.ok }} · 失败 {{ summary.failed }}（成功率 {{ summary.okRate }}）</span>
      <span>平均耗时 {{ summary.avgLatency }}</span>
      <span>Token {{ summary.tokens }}</span>
      <span v-if="summary.cacheRate">缓存率 {{ summary.cacheRate }}</span>
      <span v-if="summary.costLabel">费用 {{ summary.costLabel }}</span>
      <span v-if="summary.unpriced" class="muted">未计价 {{ summary.unpriced }} 条</span>
    </div>

    <section class="calls-panel">
      <div v-if="!rows.length" class="calls-empty">暂无数据</div>
      <div v-else class="calls-scroll">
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
            <span class="call-label">时间</span>
            <time>{{ row.timeLabel }}</time>
            <span class="call-sep">·</span>
            <span class="call-label">状态</span>
            <span class="call-status" :class="{ ok: row.ok, bad: !row.ok }">{{ row.status }}</span>
            <span class="call-sep">·</span>
            <span class="call-label">厂商</span>
            <span>{{ row.provider || '—' }}</span>
            <span class="call-sep">·</span>
            <span class="call-label">时段</span>
            <span>{{ row.window || '—' }}</span>
            <span class="call-sep">·</span>
            <span class="call-label">协议</span>
            <span>{{ row.protocol || '—' }}</span>
            <span class="call-sep">·</span>
            <span class="call-label">耗时</span>
            <span>{{ row.latencyLabel }}</span>
            <span class="call-sep">·</span>
            <span class="call-label">字节</span>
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
      <div v-if="total > 0" class="calls-pagination">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :page-sizes="[20, 50, 100, 200, 500]"
          :total="total"
          size="small"
          background
          layout="total, sizes, prev, pager, next, jumper"
        />
      </div>
    </section>

    <el-drawer
      v-model="detailVisible"
      class="call-detail-drawer"
      :title="detailTitle"
      direction="rtl"
      size="50%"
      destroy-on-close
    >
      <div v-loading="detailLoading" class="call-detail-body">
        <p v-if="detailError" class="call-detail-empty">{{ detailError }}</p>
        <div v-else-if="detail" class="call-detail-content">
          <div class="settings-tab-bar call-detail-tab-bar" role="tablist" aria-label="调用详情内容">
            <button
              type="button"
              role="tab"
              class="settings-tab"
              :class="{ active: detailTab === 'request' }"
              :aria-selected="detailTab === 'request'"
              @click="detailTab = 'request'"
            >
              <span class="settings-tab-text">请求内容</span>
            </button>
            <button
              type="button"
              role="tab"
              class="settings-tab"
              :class="{ active: detailTab === 'response' }"
              :aria-selected="detailTab === 'response'"
              @click="detailTab = 'response'"
            >
              <span class="settings-tab-text">响应内容</span>
            </button>
          </div>
          <div v-if="detailTab === 'request'" class="call-detail-pane">
            <div class="call-detail-head">
              <span class="call-detail-meta">{{ detailRow?.method }} {{ detailRow?.path }}</span>
              <span v-if="detail.request_truncated" class="call-detail-warn">
                内容过长，已截断，仅显示部分内容
              </span>
            </div>
            <pre class="call-detail-pre">{{ requestText }}</pre>
          </div>
          <div v-else class="call-detail-pane">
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
        </div>
        <p v-else class="call-detail-empty">正在读取详情…</p>
      </div>
    </el-drawer>
  </div>
</template>

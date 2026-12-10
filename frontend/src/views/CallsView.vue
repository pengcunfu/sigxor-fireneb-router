<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { fetchCalls, watchStats } from '../api'
import InlineSelect from '../components/InlineSelect.vue'
import { fmtBytes, fmtCacheRate, fmtInt, fmtMsShort, fmtTime } from '../utils/format'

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
      ok: c.status >= 200 && c.status < 400,
    }
  }),
)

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
          { label: '24 小时', value: '24h' },
          { label: '7 天', value: '7d' },
          { label: '30 天', value: '30d' },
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
          <span>模型 · 上游 · Token</span>
        </div>
        <article v-for="(row, idx) in rows" :key="idx" class="call-row" :class="{ 'call-row--alt': idx % 2 === 1 }">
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
            <span class="call-sep">·</span>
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
          </p>
        </article>
      </div>
    </section>
  </div>
</template>

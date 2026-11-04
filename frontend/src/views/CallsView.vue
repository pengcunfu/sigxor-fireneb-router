<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { fetchCalls } from '../api'
import { fmtBytes, fmtMs, fmtTime } from '../utils/format'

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
let timer = null

const rows = computed(() =>
  (calls.value || []).map((c) => ({
    ...c,
    time: fmtTime(c.ts),
    modelLabel: c.model || '透传',
    pathLabel: `${c.method} ${c.path}`,
    latencyLabel: fmtMs(c.latency_ms),
    bytesLabel: fmtBytes(c.bytes),
    ok: c.status >= 200 && c.status < 400,
  })),
)

async function load() {
  loading.value = true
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
    loading.value = false
  }
}

function schedule() {
  if (timer) clearInterval(timer)
  timer = null
  if (props.active && autoRefresh.value) {
    timer = setInterval(load, 5000)
  }
}

watch([() => props.active, autoRefresh], schedule)
watch([range, limit], () => {
  if (range.value !== 'custom') load()
})
watch(customDay, () => {
  if (range.value === 'custom') load()
})

onMounted(() => {
  load()
  schedule()
})
onUnmounted(() => {
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div v-loading="loading">
    <div style="display: flex; gap: 10px; flex-wrap: wrap; align-items: center; margin-bottom: 16px">
      <el-select v-model="range" style="width: 140px">
        <el-option label="全部" value="" />
        <el-option label="近 24 小时" value="24h" />
        <el-option label="近 7 天" value="7d" />
        <el-option label="近 30 天" value="30d" />
        <el-option label="按日期…" value="custom" />
      </el-select>
      <el-date-picker
        v-if="range === 'custom'"
        v-model="customDay"
        type="date"
        value-format="YYYY-MM-DD"
        placeholder="选择日期"
      />
      <el-select v-model="limit" style="width: 120px">
        <el-option :value="50" label="最近 50 条" />
        <el-option :value="100" label="最近 100 条" />
        <el-option :value="200" label="最近 200 条" />
        <el-option :value="500" label="最近 500 条" />
      </el-select>
      <el-switch v-model="autoRefresh" active-text="自动刷新" />
      <el-button @click="load">刷新</el-button>
      <span class="muted">共 {{ rows.length }} 条</span>
    </div>

    <section class="chart-card full" style="padding-bottom: 14px">
      <el-table :data="rows" size="small" stripe height="calc(100vh - 180px)" empty-text="暂无数据">
        <el-table-column prop="time" label="时间" min-width="160" fixed />
        <el-table-column prop="provider" label="Provider" min-width="100" />
        <el-table-column prop="window" label="时段" min-width="100" />
        <el-table-column prop="modelLabel" label="模型" min-width="120" />
        <el-table-column prop="protocol" label="协议" width="100" />
        <el-table-column prop="pathLabel" label="路径" min-width="180" show-overflow-tooltip />
        <el-table-column label="状态" width="80" align="right">
          <template #default="{ row }">
            <span :style="{ color: row.ok ? 'var(--fn-good)' : 'var(--fn-critical)' }">{{ row.status }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="latencyLabel" label="耗时" width="90" align="right" />
        <el-table-column prop="input_tokens" label="输入" width="80" align="right" />
        <el-table-column prop="output_tokens" label="输出" width="80" align="right" />
        <el-table-column prop="bytesLabel" label="字节" width="90" align="right" />
      </el-table>
    </section>
  </div>
</template>

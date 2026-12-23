<script setup>
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import StatsKpi from '../components/stats/StatsKpi.vue'
import StatsCharts from '../components/stats/StatsCharts.vue'
import InlineSelect from '../components/InlineSelect.vue'
import { fetchStats, watchStats } from '../api'

const props = defineProps({
  active: { type: Boolean, default: true },
})

const loading = ref(false)
const stats = ref(null)
const range = ref('today')
const customDay = ref('')
// 始终实时更新：有数据变更时由服务端推送触发；手动刷新始终可用。
let stopWatch = null
let reloading = false
let queued = false

function params() {
  const p = {}
  if (range.value === 'custom') {
    if (customDay.value) p.since = customDay.value
  } else if (range.value) {
    p.since = range.value
  }
  return p
}

async function load() {
  // 同一时刻只允许一个请求；期间到来的推送合并成一次补拉。
  if (reloading) {
    queued = true
    return
  }
  reloading = true
  // 只有首次加载才铺满屏的骨架，后续刷新静默进行，避免图表闪烁。
  loading.value = stats.value == null
  try {
    stats.value = await fetchStats(params())
  } catch (e) {
    ElMessage.error('加载统计失败：' + e.message)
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
  if (!props.active) return
  // watchStats 内部会在推送不可用时自动回退轮询。
  stopWatch = watchStats(load).close
}

watch(() => props.active, startWatch)
watch(range, (v) => {
  if (v !== 'custom') load()
})
watch(customDay, () => {
  if (range.value === 'custom') load()
})

onMounted(() => {
  // startWatch 建立连接后会立即触发一次 load，这里不再重复请求。
  startWatch()
})
onUnmounted(() => {
  stopWatch?.()
  stopWatch = null
})
</script>

<template>
  <div v-loading="loading" class="stats-page">
    <Teleport defer to="#topbar-actions">
      <div class="stats-toolbar topbar-stats-toolbar">
        <InlineSelect
          v-model="range"
          size="small"
          style="width: 140px"
          :options="[
            { label: '全部', value: '' },
            { label: '今天', value: 'today' },
            { label: '昨天', value: 'yesterday' },
            { label: '近 24 小时', value: '24h' },
            { label: '近 7 天', value: '7d' },
            { label: '近 30 天', value: '30d' },
            { label: '按日期…', value: 'custom' },
          ]"
        />
        <el-date-picker
          v-if="range === 'custom'"
          v-model="customDay"
          type="date"
          value-format="YYYY-MM-DD"
          placeholder="选择日期"
          size="small"
          style="width: 140px"
        />
        <el-button size="small" @click="load">刷新</el-button>
      </div>
    </Teleport>

    <StatsKpi :stats="stats" />
    <StatsCharts :stats="stats" />
  </div>
</template>

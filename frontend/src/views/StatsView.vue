<script setup>
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import StatsKpi from '../components/stats/StatsKpi.vue'
import StatsCharts from '../components/stats/StatsCharts.vue'
import InlineSelect from '../components/InlineSelect.vue'
import { fetchStats } from '../api'
import { fmtTime } from '../utils/format'

const props = defineProps({
  active: { type: Boolean, default: true },
})
const emit = defineEmits(['updated'])

const loading = ref(false)
const stats = ref(null)
const range = ref('')
const customDay = ref('')
const autoRefresh = ref(true)
let timer = null

async function load() {
  loading.value = true
  try {
    const params = {}
    if (range.value === 'custom') {
      if (customDay.value) params.since = customDay.value
    } else if (range.value) {
      params.since = range.value
    }
    stats.value = await fetchStats(params)
    emit('updated', '更新于 ' + fmtTime(new Date().toISOString()))
  } catch (e) {
    ElMessage.error('加载统计失败：' + e.message)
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
watch(range, (v) => {
  if (v !== 'custom') load()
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
  <div v-loading="loading" class="stats-page">
    <div class="stats-toolbar">
      <InlineSelect
        v-model="range"
        style="width: 140px"
        :options="[
          { label: '全部', value: '' },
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
      />
      <el-switch v-model="autoRefresh" active-text="自动刷新" />
      <el-button @click="load">刷新</el-button>
    </div>

    <StatsKpi :stats="stats" />
    <StatsCharts :stats="stats" />
  </div>
</template>

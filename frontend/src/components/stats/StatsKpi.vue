<script setup>
import { computed } from 'vue'
import { fmtBytes, fmtInt, fmtMs, fmtTokens } from '../../utils/format'

const props = defineProps({
  stats: { type: Object, default: null },
})

const tiles = computed(() => {
  const s = props.stats
  if (!s) return []
  const cache = (s.cache_read_tokens ?? 0) + (s.cache_write_tokens ?? 0)
  return [
    { label: '错误率', value: ((s.error_rate ?? 0) * 100).toFixed(1) + '%', cls: s.failed > 0 ? 'bad' : 'good' },
    { label: 'P50 耗时', value: fmtMs(s.median_latency_ms) },
    { label: '平均耗时', value: fmtMs(s.avg_latency_ms) },
    { label: 'P95 耗时', value: fmtMs(s.p95_latency_ms) },
    { label: '最长耗时', value: fmtMs(s.max_latency_ms) },
    { label: '总 token', value: fmtTokens(s.total_tokens) },
    { label: '缓存 token', value: fmtTokens(cache), cls: cache > 0 ? 'good' : '' },
    { label: '响应总量', value: fmtBytes(s.total_bytes) },
  ]
})
</script>

<template>
  <div class="kpi-row">
    <div class="kpi-hero">
      <div class="label">总调用</div>
      <div class="value">{{ stats ? fmtInt(stats.total) : '—' }}</div>
      <div class="sub" v-if="stats">成功 {{ fmtInt(stats.ok) }} · 失败 {{ fmtInt(stats.failed) }}</div>
      <div class="sub" v-else>—</div>
    </div>
    <div class="kpi-tiles">
      <div v-for="t in tiles" :key="t.label" class="kpi-tile">
        <div class="label">{{ t.label }}</div>
        <div class="value" :class="t.cls">{{ t.value }}</div>
      </div>
    </div>
  </div>
</template>

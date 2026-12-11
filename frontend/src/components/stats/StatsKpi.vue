<script setup>
import { computed } from 'vue'
import { fmtBytes, fmtInt, fmtMoney, fmtMs, fmtTokenCN } from '../../utils/format'

const props = defineProps({
  stats: { type: Object, default: null },
})

const cacheTotal = computed(() => {
  const s = props.stats
  if (!s) return 0
  return (s.cache_read_tokens ?? 0) + (s.cache_write_tokens ?? 0)
})

// 至少有一条调用命中价格规则时才认为启用了费用估算。
const priced = computed(() => (props.stats?.priced_calls ?? 0) > 0)
const mixedCurrency = computed(() => (props.stats?.currencies?.length ?? 0) > 1)
const priceLabel = computed(() => {
  const s = props.stats
  if (!s || !s.total) return '—'
  if (!priced.value) return '未配置'
  if (mixedCurrency.value) return '多币种'
  return fmtMoney(s.cost, s.currency)
})
const unpricedCalls = computed(() => props.stats?.unpriced_calls ?? 0)

const tiles = computed(() => {
  const s = props.stats
  if (!s) return []
  return [
    { label: '总调用', value: fmtInt(s.total) },
    {
      label: '成功 / 失败',
      value: `${fmtInt(s.ok)}\u00A0/\u00A0${fmtInt(s.failed)}`,
      cls: s.failed > 0 ? 'bad' : 'good',
    },
    {
      label: '错误率',
      value: ((s.error_rate ?? 0) * 100).toFixed(1) + '%',
      cls: s.failed > 0 ? 'bad' : 'good',
    },
    { label: '平均耗时', value: fmtMs(s.avg_latency_ms) },
    { label: 'P50', value: fmtMs(s.median_latency_ms) },
    { label: 'P95', value: fmtMs(s.p95_latency_ms) },
    { label: '最长', value: fmtMs(s.max_latency_ms) },
    { label: '响应量', value: fmtBytes(s.total_bytes) },
  ]
})
</script>

<template>
  <div class="kpi-panel">
    <section class="kpi-panel-token">
      <div class="label">消耗 Token<span class="kpi-hero-hint">输入 + 输出 + 缓存</span></div>
      <div class="value">{{ stats ? fmtTokenCN(stats.total_tokens) : '—' }}</div>
      <div v-if="stats" class="kpi-token-parts">
        <span><em>输入</em>{{ fmtInt(stats.input_tokens) }}</span>
        <span><em>输出</em>{{ fmtInt(stats.output_tokens) }}</span>
      </div>
      <div v-if="stats && cacheTotal > 0" class="kpi-token-cache">
        缓存读 {{ fmtInt(stats.cache_read_tokens) }} · 缓存写 {{ fmtInt(stats.cache_write_tokens) }}
      </div>
      <div v-else-if="stats" class="kpi-token-cache muted">无缓存 token 上报</div>
      <div v-if="stats" class="kpi-cost">
        <span class="kpi-cost-label">预估费用</span>
        <span class="kpi-cost-value" :class="{ muted: !priced }">{{ priceLabel }}</span>
        <span v-if="mixedCurrency" class="kpi-cost-hint">
          {{ stats.currencies.join(' / ') }} 分别计价
        </span>
        <span v-if="unpricedCalls > 0" class="kpi-cost-hint">
          {{ fmtInt(unpricedCalls) }} 次未配置价格
        </span>
      </div>
    </section>
    <section class="kpi-panel-metrics">
      <div class="kpi-metrics-grid">
        <div v-for="t in tiles" :key="t.label" class="kpi-metric">
          <div class="label">{{ t.label }}</div>
          <div class="value" :class="t.cls">{{ t.value }}</div>
        </div>
      </div>
    </section>
  </div>
</template>

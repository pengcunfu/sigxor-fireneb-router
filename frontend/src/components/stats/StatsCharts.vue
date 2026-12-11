<script setup>
import { computed } from 'vue'
import ChartPanel from '../ChartPanel.vue'
import { fmtInt, fmtMoney, fmtMs, fmtTokens, pct } from '../../utils/format'
import { PAL, lighten } from '../../utils/palette'
import { distOption, hourOption, tipHelpers, tokenOption } from '../../utils/charts'

const props = defineProps({
  stats: { type: Object, default: null },
})

const { tipRow, fmtInt: ti, fmtMs: tm, fmtTokens: tt } = tipHelpers()

const currency = computed(() => props.stats?.currency || 'CNY')

function bucketCost(b) {
  return b.priced_calls > 0 ? fmtMoney(b.cost, currency.value) : '—'
}

function costTip(b) {
  return b.priced_calls > 0 ? tipRow('预估费用', fmtMoney(b.cost, currency.value)) : ''
}

function bucketRows(buckets, total) {
  return (buckets || []).map((b) => ({
    name: b.name,
    count: fmtInt(b.count),
    share: pct(b.count, total),
    ok: fmtInt(b.ok),
    failed: fmtInt(b.failed),
    latency: fmtMs(b.avg_latency_ms),
    tokens: fmtInt((b.input_tokens ?? 0) + (b.output_tokens ?? 0) + (b.cache_read_tokens ?? 0) + (b.cache_write_tokens ?? 0)),
    cost: bucketCost(b),
  }))
}

const bucketCols = [
  { prop: 'name', label: '名称', minWidth: 120 },
  { prop: 'count', label: '次数', align: 'right' },
  { prop: 'share', label: '占比', align: 'right' },
  { prop: 'ok', label: '成功', align: 'right' },
  { prop: 'failed', label: '失败', align: 'right' },
  { prop: 'latency', label: '平均耗时', align: 'right', minWidth: 100 },
  { prop: 'tokens', label: 'token', align: 'right' },
  { prop: 'cost', label: '预估费用', align: 'right', minWidth: 100 },
]

const hourOpt = computed(() => hourOption(props.stats?.by_hour || []))
const tokenOpt = computed(() => tokenOption(props.stats || {}))
const providerOpt = computed(() =>
  distOption(props.stats?.by_provider || [], {
    color: PAL.s1,
    emphasisColor: lighten(PAL.s1, 0.16),
    tipRows: (b) =>
      tipRow('调用次数', ti(b.count)) +
      tipRow('成功', ti(b.ok)) +
      tipRow('失败', ti(b.failed)) +
      tipRow('平均耗时', tm(b.avg_latency_ms)) +
      tipRow('token', tt((b.input_tokens ?? 0) + (b.output_tokens ?? 0) + (b.cache_read_tokens ?? 0) + (b.cache_write_tokens ?? 0))) +
      costTip(b),
  }),
)
const modelOpt = computed(() =>
  distOption(props.stats?.by_model || [], {
    color: PAL.s1,
    emphasisColor: lighten(PAL.s1, 0.16),
    tipRows: (b) =>
      tipRow('调用次数', ti(b.count)) +
      tipRow('成功', ti(b.ok)) +
      tipRow('失败', ti(b.failed)) +
      tipRow('平均耗时', tm(b.avg_latency_ms)) +
      tipRow('token', tt((b.input_tokens ?? 0) + (b.output_tokens ?? 0) + (b.cache_read_tokens ?? 0) + (b.cache_write_tokens ?? 0))) +
      costTip(b),
  }),
)
const protocolOpt = computed(() =>
  distOption(props.stats?.by_protocol || [], {
    color: PAL.s1,
    emphasisColor: lighten(PAL.s1, 0.16),
    tipRows: (b) =>
      tipRow('调用次数', ti(b.count)) +
      tipRow('成功', ti(b.ok)) +
      tipRow('失败', ti(b.failed)) +
      tipRow('平均耗时', tm(b.avg_latency_ms)),
  }),
)
const windowOpt = computed(() =>
  distOption(props.stats?.by_window || [], {
    color: PAL.s1,
    emphasisColor: lighten(PAL.s1, 0.16),
    tipRows: (b) =>
      tipRow('调用次数', ti(b.count)) +
      tipRow('成功', ti(b.ok)) +
      tipRow('失败', ti(b.failed)) +
      tipRow('平均耗时', tm(b.avg_latency_ms)),
  }),
)
const statusOpt = computed(() =>
  distOption(props.stats?.by_status || [], {
    colorOf: (b) => (Number(b.name) >= 400 ? PAL.critical : PAL.s1),
    tipRows: (b) =>
      tipRow('次数', ti(b.count)) +
      tipRow('占比', pct(b.count, props.stats?.total || 0)) +
      tipRow('平均耗时', tm(b.avg_latency_ms)),
  }),
)
const latencyOpt = computed(() =>
  distOption(props.stats?.by_protocol || [], {
    color: PAL.s2,
    emphasisColor: lighten(PAL.s2, 0.16),
    getValue: (b) => b.avg_latency_ms,
    seriesName: '平均耗时',
    labelFormatter: (p) => fmtMs(p.value),
    axisFormatter: (v) => fmtMs(v),
    tipRows: (b) => tipRow('平均耗时', tm(b.avg_latency_ms)) + tipRow('调用次数', ti(b.count)) + tipRow('失败', ti(b.failed)),
  }),
)
const modelTokenOpt = computed(() =>
  distOption(props.stats?.by_model || [], {
    color: PAL.s3,
    emphasisColor: lighten(PAL.s3, 0.16),
    getValue: (b) => (b.input_tokens ?? 0) + (b.output_tokens ?? 0) + (b.cache_read_tokens ?? 0) + (b.cache_write_tokens ?? 0),
    seriesName: 'token',
    labelFormatter: (p) => fmtTokens(p.value),
    tipRows: (b) =>
      tipRow('token', tt((b.input_tokens ?? 0) + (b.output_tokens ?? 0) + (b.cache_read_tokens ?? 0) + (b.cache_write_tokens ?? 0))) +
      tipRow('调用次数', ti(b.count)) +
      tipRow('输入', tt(b.input_tokens)) +
      tipRow('输出', tt(b.output_tokens)),
  }),
)
const failedProviders = computed(() => (props.stats?.by_provider || []).filter((b) => b.failed > 0))
const failureOpt = computed(() =>
  distOption(failedProviders.value, {
    color: PAL.critical,
    emphasisColor: lighten(PAL.critical, 0.16),
    seriesName: '失败次数',
    getValue: (b) => b.failed,
    tipRows: (b) =>
      tipRow('失败次数', ti(b.failed)) + tipRow('该 provider 调用总数', ti(b.count)) + tipRow('失败率', pct(b.failed, b.count)),
  }),
)
const tokenTable = computed(() => {
  const s = props.stats || {}
  const consumed = s.total_tokens ?? 0
  const cacheWhole = (s.cache_read_tokens ?? 0) + (s.cache_write_tokens ?? 0)
  return [
    { name: '输入', tokens: fmtInt(s.input_tokens), share: pct(s.input_tokens ?? 0, consumed) },
    { name: '输出', tokens: fmtInt(s.output_tokens), share: pct(s.output_tokens ?? 0, consumed) },
    {
      name: '缓存读',
      tokens: fmtInt(s.cache_read_tokens),
      share: cacheWhole ? pct(s.cache_read_tokens ?? 0, cacheWhole) : '—',
    },
    {
      name: '缓存写',
      tokens: fmtInt(s.cache_write_tokens),
      share: cacheWhole ? pct(s.cache_write_tokens ?? 0, cacheWhole) : '—',
    },
  ]
})
</script>

<template>
  <div class="chart-grid">
    <ChartPanel
      title="按小时分布"
      hint="调用量与失败数"
      span="full"
      :option="hourOpt"
      :table-columns="bucketCols"
      :table-data="bucketRows(stats?.by_hour, stats?.total)"
    />
    <ChartPanel
      title="Token 构成"
      hint="输入 + 输出 + 缓存（与顶部消耗口径一致）"
      span="half"
      chart-class="token"
      :option="tokenOpt"
      :table-columns="[
        { prop: 'name', label: '项目' },
        { prop: 'tokens', label: 'token', align: 'right' },
        { prop: 'share', label: '占比', align: 'right' },
      ]"
      :table-data="tokenTable"
    />
    <ChartPanel
      title="Token 用量（按模型）"
      span="half"
      :option="modelTokenOpt"
      :table-columns="[
        { prop: 'name', label: '模型' },
        { prop: 'tokens', label: 'token', align: 'right' },
        { prop: 'count', label: '调用次数', align: 'right' },
        { prop: 'cost', label: '预估费用', align: 'right' },
      ]"
      :table-data="(stats?.by_model || []).map((b) => ({
        name: b.name,
        tokens: fmtInt((b.input_tokens ?? 0) + (b.output_tokens ?? 0) + (b.cache_read_tokens ?? 0) + (b.cache_write_tokens ?? 0)),
        count: fmtInt(b.count),
        cost: bucketCost(b),
      }))"
    />
    <ChartPanel
      title="按状态码分布"
      :option="statusOpt"
      :table-columns="[
        { prop: 'name', label: '状态码' },
        { prop: 'count', label: '次数', align: 'right' },
        { prop: 'share', label: '占比', align: 'right' },
        { prop: 'latency', label: '平均耗时', align: 'right' },
      ]"
      :table-data="(stats?.by_status || []).map((b) => ({
        name: b.name,
        count: fmtInt(b.count),
        share: pct(b.count, stats?.total || 0),
        latency: fmtMs(b.avg_latency_ms),
      }))"
    />
    <ChartPanel title="按 provider 分布" :option="providerOpt" :table-columns="bucketCols" :table-data="bucketRows(stats?.by_provider, stats?.total)" />
    <ChartPanel title="按模型分布" :option="modelOpt" :table-columns="bucketCols" :table-data="bucketRows(stats?.by_model, stats?.total)" />
    <ChartPanel title="按协议分布" :option="protocolOpt" :table-columns="bucketCols" :table-data="bucketRows(stats?.by_protocol, stats?.total)" />
    <ChartPanel title="按时段分布" :option="windowOpt" :table-columns="bucketCols" :table-data="bucketRows(stats?.by_window, stats?.total)" />
    <ChartPanel
      title="平均耗时（按协议）"
      :option="latencyOpt"
      :table-columns="[
        { prop: 'name', label: '协议' },
        { prop: 'latency', label: '平均耗时', align: 'right' },
        { prop: 'count', label: '调用次数', align: 'right' },
      ]"
      :table-data="(stats?.by_protocol || []).map((b) => ({ name: b.name, latency: fmtMs(b.avg_latency_ms), count: fmtInt(b.count) }))"
    />
    <ChartPanel
      title="失败调用（按 provider）"
      :option="failureOpt"
      :table-columns="[
        { prop: 'name', label: 'provider' },
        { prop: 'failed', label: '失败次数', align: 'right' },
        { prop: 'rate', label: '失败率', align: 'right' },
      ]"
      :table-data="failedProviders.map((b) => ({ name: b.name, failed: fmtInt(b.failed), rate: pct(b.failed, b.count) }))"
    />
  </div>
</template>

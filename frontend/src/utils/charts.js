import { PAL, FONT, lighten } from './palette'
import { fmtCompact, fmtInt, fmtMs, fmtTokens, pct } from './format'

const TOOLTIP = {
  backgroundColor: PAL.surface,
  borderColor: 'rgba(31,35,41,0.12)',
  borderWidth: 1,
  padding: [10, 12],
  textStyle: { color: PAL.text, fontSize: 13, fontFamily: FONT },
  extraCssText: 'box-shadow:0 8px 24px rgba(31,35,41,.12);border-radius:8px;',
}

const AXIS_LABEL = { color: PAL.muted, fontSize: 12, fontFamily: FONT }

function tipRow(label, value) {
  return `<div style="display:flex;justify-content:space-between;gap:20px"><span style="color:${PAL.text2}">${label}</span><b style="color:${PAL.text}">${value}</b></div>`
}

function tipKey(label, value, color) {
  return `<div style="display:flex;justify-content:space-between;gap:20px"><span><i style="display:inline-block;width:12px;height:2px;border-radius:1px;background:${color};vertical-align:middle;margin-right:6px"></i><span style="color:${PAL.text2}">${label}</span></span><b style="color:${PAL.text}">${value}</b></div>`
}

function tipTitle(name) {
  return `<div style="font-weight:600;color:${PAL.text};margin-bottom:6px">${name}</div>`
}

export function emptyOption(text) {
  return {
    title: {
      text,
      left: 'center',
      top: 'middle',
      textStyle: { color: PAL.muted, fontSize: 13, fontWeight: 'normal', fontFamily: FONT },
    },
    series: [],
  }
}

export function hourOption(buckets) {
  if (!buckets.length) return emptyOption('暂无数据')
  const dates = new Set(buckets.map((b) => b.name.slice(0, 10)))
  const oneDay = dates.size === 1
  const label = (v) => (oneDay ? v.slice(11) : v.slice(5))
  return {
    animationDuration: 300,
    grid: { left: 4, right: 16, top: 34, bottom: 4, containLabel: true },
    legend: {
      data: ['调用量', '失败'],
      top: 0,
      left: 0,
      itemWidth: 14,
      itemHeight: 8,
      itemGap: 18,
      textStyle: { color: PAL.text2, fontSize: 12, fontFamily: FONT },
    },
    tooltip: {
      ...TOOLTIP,
      trigger: 'axis',
      axisPointer: { type: 'line', lineStyle: { color: PAL.axis, width: 1 } },
      formatter: (ps) => {
        if (!ps.length) return ''
        const b = buckets[ps[0].dataIndex] || {}
        return (
          tipTitle(b.name) +
          tipKey('调用量', fmtInt(b.count), PAL.s1) +
          tipKey('失败', fmtInt(b.failed), PAL.critical) +
          tipRow('成功', fmtInt(b.ok)) +
          tipRow('平均耗时', fmtMs(b.avg_latency_ms)) +
          tipRow('token', fmtTokens((b.input_tokens ?? 0) + (b.output_tokens ?? 0) + (b.cache_read_tokens ?? 0) + (b.cache_write_tokens ?? 0)))
        )
      },
    },
    xAxis: {
      type: 'category',
      boundaryGap: false,
      data: buckets.map((b) => b.name),
      axisLine: { lineStyle: { color: PAL.axis, width: 1 } },
      axisTick: { show: false },
      axisLabel: { ...AXIS_LABEL, fontSize: 11, hideOverlap: true, formatter: label },
    },
    yAxis: {
      type: 'value',
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { ...AXIS_LABEL, formatter: fmtCompact },
      splitLine: { lineStyle: { color: PAL.grid, width: 1 } },
    },
    series: [
      {
        name: '调用量',
        type: 'line',
        showSymbol: buckets.length < 3,
        symbolSize: 8,
        lineStyle: { width: 2, color: PAL.s1 },
        itemStyle: { color: PAL.s1 },
        areaStyle: { color: PAL.s1, opacity: 0.16 },
        data: buckets.map((b) => b.count),
      },
      {
        name: '失败',
        type: 'line',
        showSymbol: buckets.length < 3,
        symbolSize: 8,
        lineStyle: { width: 2, color: PAL.critical },
        itemStyle: { color: PAL.critical },
        data: buckets.map((b) => b.failed),
      },
    ],
  }
}

export function tokenOption(s) {
  const items = [
    { name: '输入', value: s.input_tokens ?? 0, color: PAL.s1 },
    { name: '输出', value: s.output_tokens ?? 0, color: PAL.s2 },
    { name: '缓存读', value: s.cache_read_tokens ?? 0, color: PAL.s3 },
    { name: '缓存写', value: s.cache_write_tokens ?? 0, color: PAL.s4 },
  ]
  const total = items.reduce((a, b) => a + b.value, 0)
  if (!total) return emptyOption('暂无 token 用量')
  return {
    animationDuration: 300,
    grid: { left: 0, right: 0, top: 2, bottom: 58 },
    legend: {
      bottom: 0,
      left: 0,
      itemWidth: 10,
      itemHeight: 10,
      itemGap: 14,
      textStyle: { color: PAL.text2, fontSize: 12, fontFamily: FONT },
      formatter: (name) => {
        const it = items.find((x) => x.name === name)
        return `${name}  ${fmtInt(it.value)}（${pct(it.value, total)}）`
      },
    },
    tooltip: {
      ...TOOLTIP,
      trigger: 'item',
      formatter: (p) => tipTitle(p.name) + tipRow('token', fmtInt(p.value)) + tipRow('占比', pct(p.value, total)),
    },
    xAxis: { type: 'value', show: false, min: 0, max: total },
    yAxis: { type: 'category', show: false, data: [''] },
    series: items.map((it, i) => ({
      name: it.name,
      type: 'bar',
      stack: 'token',
      barWidth: '100%',
      itemStyle: {
        color: it.color,
        borderColor: PAL.surface,
        borderWidth: 1,
        borderRadius: i === 0 ? [4, 0, 0, 4] : i === items.length - 1 ? [0, 4, 4, 0] : 0,
      },
      data: [it.value],
    })),
  }
}

export function distOption(buckets, opts = {}) {
  if (!buckets.length) return emptyOption('暂无数据')
  const color = opts.color || PAL.s1
  const getValue = opts.getValue || ((b) => b.count)
  return {
    animationDuration: 300,
    grid: { left: 4, right: 88, top: 8, bottom: 4, containLabel: true },
    tooltip: {
      ...TOOLTIP,
      trigger: 'item',
      formatter: (p) => {
        const b = buckets.find((x) => x.name === p.name) || {}
        return tipTitle(p.name) + (opts.tipRows ? opts.tipRows(b) : tipRow('调用次数', fmtInt(b.count)))
      },
    },
    xAxis: {
      type: 'value',
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { ...AXIS_LABEL, formatter: opts.axisFormatter || fmtCompact },
      splitLine: { lineStyle: { color: PAL.grid, width: 1 } },
    },
    yAxis: {
      type: 'category',
      inverse: true,
      data: buckets.map((b) => b.name),
      axisLine: { lineStyle: { color: PAL.axis, width: 1 } },
      axisTick: { show: false },
      axisLabel: { ...AXIS_LABEL, width: 116, overflow: 'truncate' },
    },
    series: [
      {
        type: 'bar',
        name: opts.seriesName || '调用次数',
        barMaxWidth: 18,
        itemStyle: { borderRadius: [0, 4, 4, 0] },
        emphasis: opts.emphasisColor ? { itemStyle: { color: opts.emphasisColor } } : {},
        label: {
          show: true,
          position: 'right',
          color: PAL.text2,
          fontSize: 12,
          fontFamily: FONT,
          formatter: (p) => (opts.labelFormatter ? opts.labelFormatter(p) : fmtInt(p.value)),
        },
        data: buckets.map((b) => ({
          value: getValue(b),
          name: b.name,
          itemStyle: { color: opts.colorOf ? opts.colorOf(b) : color },
        })),
      },
    ],
  }
}

export function tipHelpers() {
  return { tipRow, tipKey, tipTitle, lighten, PAL, fmtInt, fmtMs, fmtTokens, pct }
}

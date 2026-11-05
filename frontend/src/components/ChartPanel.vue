<script setup>
import { computed, ref } from 'vue'
import VChart from 'vue-echarts'
import { use } from 'echarts/core'
import { BarChart, LineChart } from 'echarts/charts'
import {
  GridComponent,
  TooltipComponent,
  LegendComponent,
  TitleComponent,
  AriaComponent,
} from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'

use([
  BarChart,
  LineChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  TitleComponent,
  AriaComponent,
  CanvasRenderer,
])

const props = defineProps({
  title: { type: String, required: true },
  hint: { type: String, default: '' },
  span: { type: String, default: '' }, // '', 'half', 'full'
  option: { type: Object, default: () => ({}) },
  tableColumns: { type: Array, default: () => [] },
  tableData: { type: Array, default: () => [] },
  chartClass: { type: String, default: '' },
  chartHeight: { type: [String, Number], default: '' },
})

const showTable = ref(false)
const cardClass = computed(() => ['chart-card', props.span].filter(Boolean).join(' '))
const boxStyle = computed(() => (props.chartHeight ? { height: typeof props.chartHeight === 'number' ? props.chartHeight + 'px' : props.chartHeight } : {}))
</script>

<template>
  <section :class="cardClass">
    <div class="head">
      <h2>{{ title }}</h2>
      <span v-if="hint" class="hint">{{ hint }}</span>
      <div class="actions">
        <el-button text size="small" @click="showTable = !showTable">
          {{ showTable ? '图表' : '表格' }}
        </el-button>
      </div>
    </div>
    <VChart
      v-show="!showTable"
      class="chart-box"
      :class="chartClass"
      :style="boxStyle"
      :option="option"
      autoresize
    />
    <el-table
      v-show="showTable"
      :data="tableData"
      size="small"
      stripe
      max-height="320"
      empty-text="暂无数据"
      style="width: 100%"
    >
      <el-table-column
        v-for="col in tableColumns"
        :key="col.prop"
        :prop="col.prop"
        :label="col.label"
        :min-width="col.minWidth || 90"
        :align="col.align || 'left'"
      />
    </el-table>
  </section>
</template>

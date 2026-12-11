<script setup>
import { computed } from 'vue'
import InlineSelect from '../InlineSelect.vue'

const props = defineProps({
  draft: { type: Object, required: true },
})

const providerOptions = computed(() => [
  { label: '任意厂商', value: '*' },
  ...Object.keys(props.draft.providers || {})
    .sort()
    .map((name) => ({ label: name, value: name })),
])

const CURRENCY_OPTIONS = [
  { label: '人民币 CNY', value: 'CNY' },
  { label: '美元 USD', value: 'USD' },
]

function addRule() {
  props.draft.pricing.rules.push({
    provider: '*',
    model: '*',
    input: 0,
    output: 0,
    cache_read: 0,
    cache_write: 0,
  })
}

function removeRule(idx) {
  props.draft.pricing.rules.splice(idx, 1)
}

function normalizeModel(row) {
  if (!String(row.model || '').trim()) row.model = '*'
}
</script>

<template>
  <section class="settings-section settings-section--flat">
    <div class="settings-section-head">
      <div>
        <h2>价格</h2>
        <p class="desc">
          单价按每 100 万 token 填写，用于统计面板的预估费用。规则按顺序匹配，第一条命中为准；厂商与模型都可写
          * 通配。未命中任何规则的调用会显示为「未配置」，不计入费用合计。
        </p>
      </div>
      <el-button type="primary" size="small" @click="addRule">添加规则</el-button>
    </div>

    <div class="pricing-currency">
      <span class="muted">币种</span>
      <InlineSelect v-model="draft.pricing.currency" style="width: 160px" :options="CURRENCY_OPTIONS" />
      <span class="muted">跨币种厂商请先换算成同一种货币再填写</span>
    </div>

    <el-table
      :data="draft.pricing.rules"
      size="small"
      class="settings-table"
      empty-text="未配置价格，统计面板不显示费用"
    >
      <el-table-column label="厂商" min-width="150">
        <template #default="{ row }">
          <InlineSelect v-model="row.provider" size="small" style="width: 100%" :options="providerOptions" />
        </template>
      </el-table-column>
      <el-table-column label="上游模型" min-width="150">
        <template #default="{ row }">
          <el-input v-model="row.model" size="small" placeholder="* 表示全部" @change="normalizeModel(row)" />
        </template>
      </el-table-column>
      <el-table-column label="输入" width="104" align="right">
        <template #default="{ row }">
          <el-input-number
            v-model="row.input"
            size="small"
            :min="0"
            :precision="4"
            :controls="false"
            style="width: 100%"
          />
        </template>
      </el-table-column>
      <el-table-column label="输出" width="104" align="right">
        <template #default="{ row }">
          <el-input-number
            v-model="row.output"
            size="small"
            :min="0"
            :precision="4"
            :controls="false"
            style="width: 100%"
          />
        </template>
      </el-table-column>
      <el-table-column label="缓存读" width="104" align="right">
        <template #default="{ row }">
          <el-input-number
            v-model="row.cache_read"
            size="small"
            :min="0"
            :precision="4"
            :controls="false"
            style="width: 100%"
          />
        </template>
      </el-table-column>
      <el-table-column label="缓存写" width="104" align="right">
        <template #default="{ row }">
          <el-input-number
            v-model="row.cache_write"
            size="small"
            :min="0"
            :precision="4"
            :controls="false"
            style="width: 100%"
          />
        </template>
      </el-table-column>
      <el-table-column label="" width="64" align="right">
        <template #default="{ $index }">
          <el-button type="danger" link size="small" @click="removeRule($index)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>
  </section>
</template>

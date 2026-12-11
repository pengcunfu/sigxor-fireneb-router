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

const UNIT_OPTIONS = [
  { label: '每 1K token', value: 1000 },
  { label: '每 1M token', value: 1000000 },
]

const PRICE_FIELDS = [
  { key: 'input', label: '输入' },
  { key: 'output', label: '输出' },
  { key: 'cache_read', label: '缓存读' },
  { key: 'cache_write', label: '缓存写' },
]

// 上游模型下拉的候选值：厂商默认模型、各协议端点覆盖模型、
// 以及 models 映射里指向该厂商的上游模型与客户端模型名。
function modelOptions(row) {
  const names = new Set(['*'])
  const provider = row.provider || '*'
  const providers =
    provider === '*' ? Object.keys(props.draft.providers || {}) : [provider]

  for (const pname of providers) {
    const p = props.draft.providers[pname]
    if (!p) continue
    if (p.model) names.add(p.model)
    Object.values(p.protocols || {}).forEach((ep) => {
      if (ep && typeof ep === 'object' && ep.model) names.add(ep.model)
    })
    Object.entries(props.draft.models || {}).forEach(([clientName, route]) => {
      if (!route || route.provider !== pname) return
      names.add(clientName)
      if (route.model) names.add(route.model)
    })
  }
  return [...names].sort((a, b) => (a === '*' ? -1 : b === '*' ? 1 : a.localeCompare(b)))
}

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

function onProviderChange(row) {
  if (!row.provider) row.provider = '*'
  normalizeModel(row)
}
</script>

<template>
  <section class="settings-section settings-section--flat">
    <div class="settings-section-head">
      <div>
        <h2>价格</h2>
        <p class="desc">
          单价按所选计价单位填写，用于统计面板的预估费用。规则按顺序匹配，第一条命中为准；厂商与模型都可写
          * 通配。未命中任何规则的调用会显示为「未配置」，不计入费用合计。
        </p>
      </div>
      <el-button type="primary" size="small" @click="addRule">添加规则</el-button>
    </div>

    <div class="pricing-meta">
      <div class="pricing-meta-field">
        <span class="pricing-meta-label">币种</span>
        <InlineSelect v-model="draft.pricing.currency" style="width: 150px" :options="CURRENCY_OPTIONS" />
      </div>
      <div class="pricing-meta-field">
        <span class="pricing-meta-label">计价单位</span>
        <InlineSelect v-model="draft.pricing.unit" style="width: 150px" :options="UNIT_OPTIONS" />
      </div>
      <span class="muted">跨币种厂商请先换算成同一种货币再填写</span>
    </div>

    <div v-if="!draft.pricing.rules.length" class="settings-empty pricing-empty">
      未配置价格，统计面板不显示费用
    </div>
    <div v-else class="pricing-rules">
      <div v-for="(row, idx) in draft.pricing.rules" :key="idx" class="pricing-rule">
        <div class="pricing-rule-head">
          <span class="pricing-rule-index">规则 {{ idx + 1 }}</span>
          <el-button type="danger" link size="small" @click="removeRule(idx)">删除</el-button>
        </div>
        <el-form label-position="top" size="small" class="settings-form-compact">
          <el-row :gutter="10">
            <el-col :xs="24" :sm="10">
              <el-form-item label="厂商">
                <InlineSelect
                  v-model="row.provider"
                  size="small"
                  style="width: 100%"
                  :options="providerOptions"
                  @change="onProviderChange(row)"
                />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="14">
              <el-form-item label="上游模型">
                <el-select
                  v-model="row.model"
                  size="small"
                  filterable
                  allow-create
                  default-first-option
                  clearable
                  placeholder="* 表示全部模型"
                  style="width: 100%"
                  @change="normalizeModel(row)"
                >
                  <el-option
                    v-for="m in modelOptions(row)"
                    :key="m"
                    :label="m === '*' ? '*（全部模型）' : m"
                    :value="m"
                  />
                </el-select>
              </el-form-item>
            </el-col>
          </el-row>
          <div class="pricing-prices">
            <el-form-item v-for="f in PRICE_FIELDS" :key="f.key" :label="f.label">
              <el-input-number
                v-model="row[f.key]"
                size="small"
                :min="0"
                :precision="4"
                :step="0.1"
                :controls="false"
                style="width: 100%"
              />
            </el-form-item>
          </div>
        </el-form>
      </div>
    </div>
  </section>
</template>

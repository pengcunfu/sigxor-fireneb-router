<script setup>
import { computed, ref, watch } from 'vue'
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
  { key: 'input', label: '输入', placeholder: '0' },
  { key: 'output', label: '输出', placeholder: '0' },
  { key: 'cache_read', label: '缓存读', placeholder: '0' },
  { key: 'cache_write', label: '缓存写', placeholder: '留空 = 输出价' },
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
    provider: activeProvider.value || '*',
    model: '*',
    windows: [],
    currency: 'CNY',
    unit: 1000000,
    holidays: [],
    input: 0,
    output: 0,
    cache_read: 0,
    // cache_write 留空表示按输出价计费；显式填 0 才表示免费。
  })
  // 新增规则默认展开，方便直接填写。
  const row = props.draft.pricing.rules[props.draft.pricing.rules.length - 1]
  openRules.value = { ...openRules.value, [ruleUid(row)]: true }
}

function addWindow(row) {
  row.windows ||= []
  row.windows.push({ start: '', end: '' })
}

function removeWindow(row, idx) {
  row.windows.splice(idx, 1)
}

const WEEKDAY_NAMES = { 1: '一', 2: '二', 3: '三', 4: '四', 5: '五', 6: '六', 7: '日' }

// 面板只提供「仅工作日」开关；手工配置的其他星期组合也能正确显示。
function isWorkdays(w) {
  const days = w.days || []
  return days.length === 5 && [1, 2, 3, 4, 5].every((d) => days.includes(d))
}

function setWorkdays(w, checked) {
  if (checked) w.days = [1, 2, 3, 4, 5]
  else delete w.days
}

function dayLabel(days) {
  if (!Array.isArray(days) || !days.length) return ''
  if (isWorkdays({ days })) return '工作日'
  return '周' + days.map((d) => WEEKDAY_NAMES[d] || d).join('、')
}

// 规则头部摘要：多个时段用顿号连接，未配置时段显示「全天」。
function windowSummary(row) {
  const ws = (row.windows || []).filter((w) => w.start && w.end)
  if (!ws.length) return '全天'
  return ws
    .map((w) => `${w.start}-${w.end}${w.days?.length ? `（${dayLabel(w.days)}）` : ''}`)
    .join('、')
}

function removeRule(idx) {
  props.draft.pricing.rules.splice(idx, 1)
}

// 按「厂商 + 模型」分组展示。不同厂商 / 模型之间不会互相匹配，
// 因此分组只影响显示；组内顺序仍决定同一模型的分时规则命中先后。
const ruleGroups = computed(() => {
  const groups = new Map()
  for (const row of props.draft.pricing.rules || []) {
    const provider = row.provider || '*'
    const model = row.model || '*'
    const key = provider + '\u0000' + model
    let group = groups.get(key)
    if (!group) {
      group = { key, provider, model, rows: [] }
      groups.set(key, group)
    }
    group.rows.push(row)
  }
  return [...groups.values()].sort((a, b) => {
    const ap = a.provider === '*' ? 1 : 0
    const bp = b.provider === '*' ? 1 : 0
    if (ap !== bp) return ap - bp
    const byProvider = a.provider.localeCompare(b.provider)
    if (byProvider) return byProvider
    const am = a.model === '*' ? 1 : 0
    const bm = b.model === '*' ? 1 : 0
    if (am !== bm) return am - bm
    return a.model.localeCompare(b.model)
  })
})

function providerLabel(provider) {
  return provider === '*' ? '任意厂商' : provider
}

function modelLabel(model) {
  return model === '*' ? '全部模型' : model
}

// 厂商 tab：配置里所有厂商都占一个 tab，即使暂时没有价格规则；
// 「任意厂商」规则单独占最后一个 tab。tab 内只显示该厂商的模型分组。
const providerTabs = computed(() => {
  const tabs = new Map()
  const ensure = (provider) => {
    let tab = tabs.get(provider)
    if (!tab) {
      tab = { provider, label: providerLabel(provider), groups: [], count: 0 }
      tabs.set(provider, tab)
    }
    return tab
  }
  for (const name of Object.keys(props.draft.providers || {})) ensure(name)
  for (const group of ruleGroups.value) {
    const tab = ensure(group.provider)
    tab.groups.push(group)
    tab.count += group.rows.length
  }
  return [...tabs.values()].sort((a, b) => {
    const ap = a.provider === '*' ? 1 : 0
    const bp = b.provider === '*' ? 1 : 0
    if (ap !== bp) return ap - bp
    return a.provider.localeCompare(b.provider)
  })
})

const activeProvider = ref('')

// 当前 tab 被删除或重命名后，自动落到第一个可用厂商。
watch(
  providerTabs,
  (tabs) => {
    if (!tabs.length) {
      activeProvider.value = ''
      return
    }
    if (!tabs.some((tab) => tab.provider === activeProvider.value)) {
      activeProvider.value = tabs[0].provider
    }
  },
  { immediate: true },
)

function ruleIndex(row) {
  return props.draft.pricing.rules.indexOf(row)
}

// 规则默认折叠。用对象身份生成稳定 id，移动、删除或改厂商后仍能保持展开状态；
// id 只存在于组件内存，不会写进配置。
const ruleIds = new WeakMap()
let ruleIdSeq = 0
const openRules = ref({})

function ruleUid(row) {
  let id = ruleIds.get(row)
  if (!id) {
    id = 'rule-' + ++ruleIdSeq
    ruleIds.set(row, id)
  }
  return id
}

function isRuleOpen(row) {
  return !!openRules.value[ruleUid(row)]
}

function toggleRule(row) {
  const id = ruleUid(row)
  openRules.value = { ...openRules.value, [id]: !openRules.value[id] }
}

// 折叠头的一行简写预览：价格、币种单位、时段与节假日数量。
function priceText(value) {
  const n = Number(value)
  return Number.isFinite(n) && n > 0 ? String(n) : '0'
}

function unitText(unit) {
  const n = Number(unit)
  if (n === 1000) return '1K'
  if (!n || n === 1000000) return '1M'
  return String(n)
}

function rulePreview(row) {
  const parts = [
    `输入${priceText(row.input)}`,
    `输出${priceText(row.output)}`,
    `缓存读${priceText(row.cache_read)}`,
    `缓存写${row.cache_write === undefined || row.cache_write === '' ? '按输出' : priceText(row.cache_write)}`,
    `${row.currency || 'CNY'}/${unitText(row.unit)}`,
    windowSummary(row),
  ]
  if (row.holidays?.length) parts.push(`节假日${row.holidays.length}天`)
  return parts.join(' · ')
}

// 规则按顺序匹配，组内上移 / 下移用于把高峰规则放到空闲规则之前。
function moveInGroup(group, pos, delta) {
  const target = pos + delta
  if (target < 0 || target >= group.rows.length) return
  const rules = props.draft.pricing.rules
  const current = rules.indexOf(group.rows[pos])
  const other = rules.indexOf(group.rows[target])
  if (current < 0 || other < 0) return
  ;[rules[current], rules[other]] = [rules[other], rules[current]]
}

function normalizeModel(row) {
  if (!String(row.model || '').trim()) row.model = '*'
}

// 价格输入用普通文本框，避免数字控件强制补齐小数位；
// 失焦时转回数字，非法或负数按 0 处理，与后端校验保持一致。
// 缓存写留空时保持为空，交给后端按输出价计费。
function normalizePrice(row, key) {
  const raw = String(row[key] ?? '').trim()
  if (key === 'cache_write' && raw === '') {
    row[key] = undefined
    return
  }
  const n = Number(raw)
  row[key] = Number.isFinite(n) && n > 0 ? n : 0
}

function onProviderChange(row) {
  if (!row.provider) row.provider = '*'
  normalizeModel(row)
  // 规则换厂商后，跟随它切换到新的 tab，避免看起来像被删掉了。
  activeProvider.value = row.provider
}
</script>

<template>
  <section class="settings-section settings-section--flat">
    <div class="settings-section-head">
      <div>
        <h2>价格</h2>
        <p class="desc">
          每条规则可单独设置币种、计价单位与节假日。规则按顺序匹配，第一条命中为准；厂商与模型都可写
          * 通配。高峰与空闲时段分开定价时，把空闲时段规则写在前面、高峰规则不填时段放在后面兜底。
        </p>
      </div>
      <el-button type="primary" size="small" @click="addRule">添加规则</el-button>
    </div>

    <div v-if="!providerTabs.length" class="settings-empty pricing-empty">
      暂无可配置的厂商，先在「上游厂商」里添加
    </div>
    <el-tabs v-else v-model="activeProvider" class="pricing-provider-tabs">
      <el-tab-pane v-for="tab in providerTabs" :key="tab.provider" :name="tab.provider">
        <template #label>
          <span class="pricing-tab-label">{{ tab.label }}</span>
          <span v-if="tab.count" class="pricing-tab-count">{{ tab.count }}</span>
        </template>
        <div v-if="!tab.groups.length" class="settings-empty pricing-empty">
          该厂商还没有价格规则，点击右上角「添加规则」
        </div>
        <div v-else class="pricing-groups">
          <section v-for="group in tab.groups" :key="group.key" class="pricing-group">
            <div class="pricing-group-head">
              <span class="pricing-group-title">{{ modelLabel(group.model) }}</span>
              <span class="muted">{{ group.rows.length }} 条规则</span>
            </div>
            <div class="pricing-rules">
          <div
            v-for="(row, pos) in group.rows"
            :key="ruleIndex(row)"
            class="pricing-rule"
            :class="{ open: isRuleOpen(row) }"
          >
            <div
              class="pricing-rule-head"
              role="button"
              tabindex="0"
              @click="toggleRule(row)"
              @keydown.enter="toggleRule(row)"
              @keydown.space.prevent="toggleRule(row)"
            >
              <span class="pricing-rule-toggle">{{ isRuleOpen(row) ? '▾' : '▸' }}</span>
              <span class="pricing-rule-index">{{ pos + 1 }}</span>
              <span class="pricing-rule-preview" :title="rulePreview(row)">
                {{ rulePreview(row) }}
              </span>
              <div class="pricing-rule-actions" @click.stop>
                <el-button
                  link
                  size="small"
                  :disabled="pos === 0"
                  @click="moveInGroup(group, pos, -1)"
                >
                  上移
                </el-button>
                <el-button
                  link
                  size="small"
                  :disabled="pos === group.rows.length - 1"
                  @click="moveInGroup(group, pos, 1)"
                >
                  下移
                </el-button>
                <el-button type="danger" link size="small" @click="removeRule(ruleIndex(row))">
                  删除
                </el-button>
              </div>
            </div>
            <el-form v-show="isRuleOpen(row)" label-position="top" size="small" class="settings-form-compact">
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
          <el-row :gutter="10">
            <el-col :xs="24" :sm="12">
              <el-form-item label="币种">
                <InlineSelect
                  v-model="row.currency"
                  size="small"
                  style="width: 100%"
                  :options="CURRENCY_OPTIONS"
                />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12">
              <el-form-item label="计价单位">
                <InlineSelect
                  v-model="row.unit"
                  size="small"
                  style="width: 100%"
                  :options="UNIT_OPTIONS"
                />
              </el-form-item>
            </el-col>
          </el-row>
          <el-form-item label="节假日（可选，这些日期按空闲价）">
            <el-date-picker
              v-model="row.holidays"
              type="dates"
              size="small"
              value-format="YYYY-MM-DD"
              placeholder="选择节假日"
              style="width: 100%"
            />
          </el-form-item>
          <el-form-item label="生效时段（可选，本地时间）">
            <div class="pricing-windows">
              <div v-for="(w, wi) in row.windows || []" :key="wi" class="pricing-window">
                <el-time-picker
                  v-model="w.start"
                  size="small"
                  format="HH:mm"
                  value-format="HH:mm"
                  placeholder="开始"
                  style="width: 104px"
                />
                <span class="muted">至</span>
                <el-time-picker
                  v-model="w.end"
                  size="small"
                  format="HH:mm"
                  value-format="HH:mm"
                  placeholder="结束"
                  style="width: 104px"
                />
                <el-checkbox
                  :model-value="isWorkdays(w)"
                  size="small"
                  @update:model-value="(v) => setWorkdays(w, v)"
                >
                  仅工作日
                </el-checkbox>
                <el-button type="danger" link size="small" @click="removeWindow(row, wi)">删除</el-button>
              </div>
              <div class="pricing-window-add">
                <el-button link size="small" @click="addWindow(row)">添加时段</el-button>
                <span class="muted pricing-window-hint">
                  不添加表示全天；勾选「仅工作日」后只在周一至周五生效；结束早于开始表示跨天
                </span>
              </div>
            </div>
          </el-form-item>
          <div class="pricing-prices">
            <el-form-item v-for="f in PRICE_FIELDS" :key="f.key" :label="f.label">
              <el-input
                v-model="row[f.key]"
                size="small"
                inputmode="decimal"
                :placeholder="f.placeholder"
                @change="normalizePrice(row, f.key)"
              />
            </el-form-item>
          </div>
        </el-form>
          </div>
        </div>
      </section>
        </div>
      </el-tab-pane>
    </el-tabs>
  </section>
</template>

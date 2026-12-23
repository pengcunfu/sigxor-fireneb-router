<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import InlineSelect from '../components/InlineSelect.vue'
import { fetchPricing, revealPricingFile, savePricing } from '../api'

const loading = ref(false)
const saving = ref(false)
const revealing = ref(false)
const revision = ref(0)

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
  { key: 'multiplier', label: '倍率', placeholder: '1 = 原价' },
]

const draft = reactive({ rules: [] })

function normalizeRule(r) {
  const rule = { ...r }
  delete rule.start
  delete rule.end
  delete rule.provider
  delete rule.model
  rule.name = String(r.name || '')
  rule.windows = Array.isArray(r.windows)
    ? r.windows.map((w) => ({ start: '', end: '', ...w }))
    : []
  if (!rule.windows.length && r.start && r.end) {
    rule.windows = [{ start: r.start, end: r.end }]
  }
  rule.currency = String(r.currency || 'CNY').trim() || 'CNY'
  rule.unit = Number(r.unit) > 0 ? Number(r.unit) : 1000000
  rule.holidays = Array.isArray(r.holidays) ? r.holidays.filter(Boolean) : []
  const mul = Number(r.multiplier)
  rule.multiplier = r.multiplier !== undefined && r.multiplier !== null && r.multiplier !== '' && Number.isFinite(mul) && mul >= 0 ? mul : 1
  return rule
}

function applyData(data) {
  const rules = Array.isArray(data?.rules) ? data.rules : []
  draft.rules.splice(0, draft.rules.length, ...rules.map(normalizeRule))
  revision.value += 1
}

async function load() {
  loading.value = true
  try {
    applyData(await fetchPricing())
  } catch (e) {
    ElMessage.error('加载计费规则失败：' + e.message)
  } finally {
    loading.value = false
  }
}

function collect() {
  const num = (v) => {
    const n = Number(v)
    return Number.isFinite(n) && n > 0 ? n : 0
  }
  const rules = draft.rules.map((r) => {
    const rule = {
      name: String(r.name || '').trim(),
      currency: String(r.currency || 'CNY').trim() || 'CNY',
      unit: Number(r.unit) > 0 ? Number(r.unit) : 1000000,
      input: num(r.input),
      output: num(r.output),
      cache_read: num(r.cache_read),
    }
    // 缓存写留空表示按输出价计费；显式填 0 才表示免费。
    if (r.cache_write !== undefined && r.cache_write !== null && String(r.cache_write).trim() !== '') {
      rule.cache_write = num(r.cache_write)
    }
    const mul = Number(r.multiplier)
    const multiplier = Number.isFinite(mul) && mul >= 0 ? mul : 1
    if (multiplier !== 1) rule.multiplier = multiplier
    const holidays = (Array.isArray(r.holidays) ? r.holidays : [])
      .map((d) => String(d || '').trim())
      .filter(Boolean)
    if (holidays.length) rule.holidays = holidays
    const windows = (Array.isArray(r.windows) ? r.windows : [])
      .map((w) => {
        const win = {
          start: String(w?.start || '').trim(),
          end: String(w?.end || '').trim(),
        }
        const days = Array.isArray(w?.days)
          ? [...new Set(w.days.map(Number))]
              .filter((d) => Number.isInteger(d) && d >= 1 && d <= 7)
              .sort((a, b) => a - b)
          : []
        if (days.length) win.days = days
        return win
      })
      .filter((w) => w.start || w.end)
    if (windows.length) rule.windows = windows
    return rule
  })
  return { rules }
}

async function save() {
  if (draft.rules.some((r) => !String(r.name || '').trim())) {
    ElMessage.error('请为每条计费规则填写名称')
    return
  }
  saving.value = true
  try {
    await savePricing(collect())
    ElMessage.success('已保存，计费规则立即生效')
    await load()
  } catch (e) {
    ElMessage.error('保存失败：' + e.message)
  } finally {
    saving.value = false
  }
}

async function revealPricing() {
  revealing.value = true
  try {
    await revealPricingFile()
  } catch (e) {
    ElMessage.error('无法打开计费规则位置：' + e.message)
  } finally {
    revealing.value = false
  }
}

function addRule() {
  draft.rules.push({
    name: '',
    windows: [],
    currency: 'CNY',
    unit: 1000000,
    holidays: [],
    input: 0,
    output: 0,
    cache_read: 0,
    multiplier: 1,
  })
  const row = draft.rules[draft.rules.length - 1]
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

function windowSummary(row) {
  const ws = (row.windows || []).filter((w) => w.start && w.end)
  if (!ws.length) return '全天'
  return ws
    .map((w) => `${w.start}-${w.end}${w.days?.length ? `（${dayLabel(w.days)}）` : ''}`)
    .join('、')
}

function removeRule(idx) {
  draft.rules.splice(idx, 1)
}

// 按规则名称分组展示；同名规则按顺序匹配，用于高峰 / 空闲分时定价。
const ruleGroups = computed(() => {
  const groups = new Map()
  for (const row of draft.rules || []) {
    const name = String(row.name || '').trim()
    const key = name.toLowerCase()
    let group = groups.get(key)
    if (!group) {
      group = { key, name, rows: [] }
      groups.set(key, group)
    }
    group.rows.push(row)
  }
  return [...groups.values()].sort((a, b) => a.name.localeCompare(b.name))
})

function groupLabel(group) {
  return group.name || '未命名规则'
}

function ruleIndex(row) {
  return draft.rules.indexOf(row)
}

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
  const mul = Number(row.multiplier)
  if (Number.isFinite(mul) && mul >= 0 && mul !== 1) parts.push(`倍率×${mul}`)
  return parts.join(' · ')
}

function moveInGroup(group, pos, delta) {
  const target = pos + delta
  if (target < 0 || target >= group.rows.length) return
  const rules = draft.rules
  const current = rules.indexOf(group.rows[pos])
  const other = rules.indexOf(group.rows[target])
  if (current < 0 || other < 0) return
  ;[rules[current], rules[other]] = [rules[other], rules[current]]
}

function normalizePrice(row, key) {
  const raw = String(row[key] ?? '').trim()
  if (key === 'cache_write' && raw === '') {
    row[key] = undefined
    return
  }
  if (key === 'multiplier') {
    if (raw === '') {
      row.multiplier = 1
      return
    }
    const n = Number(raw)
    row.multiplier = Number.isFinite(n) && n >= 0 ? n : 1
    return
  }
  const n = Number(raw)
  row[key] = Number.isFinite(n) && n > 0 ? n : 0
}

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="settings-page">
    <section :key="revision" class="settings-tabs">
      <div class="settings-toolbar">
        <div>
          <h2 class="pricing-page-title">计费规则</h2>
        </div>
        <span class="spacer" />
        <div class="settings-bar-actions">
          <el-button size="small" text :loading="revealing" @click="revealPricing">打开计费规则位置</el-button>
          <el-button size="small" :loading="loading" @click="load">重新加载</el-button>
          <el-button type="primary" size="small" :loading="saving" @click="save">保存</el-button>
        </div>
      </div>
      <div class="settings-tab-panels">
        <section class="settings-section settings-section--flat">
          <div class="settings-section-head">
            <div>
              <p class="desc">
                计费规则独立保存在 pricing.json。模型在「上游厂商」页的模型映射里按名称选择计费规则即可。
                同名规则可按不同时段配置多条，按顺序匹配、第一条命中为准；高峰与空闲分开定价时，
                把空闲时段规则写在前面、全天规则写在后面兜底。倍率用于中转站折扣或加价，最终费用 =
                按单价计算的费用 × 倍率，留空或填 1 表示原价。
              </p>
            </div>
            <el-button type="primary" size="small" @click="addRule">添加规则</el-button>
          </div>

          <div v-if="!ruleGroups.length" class="settings-empty pricing-empty">
            还没有计费规则，点击右上角「添加规则」
          </div>
          <div v-else class="pricing-groups">
            <section v-for="group in ruleGroups" :key="group.key || '__unnamed'" class="pricing-group">
              <div class="pricing-group-head">
                <span class="pricing-group-title">{{ groupLabel(group) }}</span>
                <span class="muted">{{ group.rows.length }} 条规则</span>
              </div>
              <div class="pricing-rules">
                <div
                  v-for="(row, pos) in group.rows"
                  :key="ruleUid(row)"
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
                  <el-form
                    v-show="isRuleOpen(row)"
                    label-position="top"
                    size="small"
                    class="settings-form-compact"
                  >
                    <el-form-item label="规则名称（模型按名称引用）">
                      <el-input v-model="row.name" size="small" placeholder="例如 deepseek-flash" />
                    </el-form-item>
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
                          <el-button type="danger" link size="small" @click="removeWindow(row, wi)">
                            删除
                          </el-button>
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
        </section>
      </div>
    </section>
  </div>
</template>

<style scoped>
.pricing-page-title {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
}
</style>

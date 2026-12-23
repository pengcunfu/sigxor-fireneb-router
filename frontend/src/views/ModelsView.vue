<script setup>
import { computed, onMounted } from 'vue'

const props = defineProps({
  state: {
    type: Object,
    default: () => ({ current: '', models: [], window: {}, auto_model: 'auto' }),
  },
  loading: { type: Boolean, default: false },
})
const emit = defineEmits(['change', 'refresh'])

const current = computed(() => props.state.current || '')
const models = computed(() => props.state.models || [])
const win = computed(() => props.state.window || {})

const routeText = computed(() => {
  if (current.value) {
    return `当前路由：默认模型 ${current.value} —— auto 请求直连该模型，客户端显式写死的模型名不受影响。`
  }
  return `当前路由：按时段自动路由 → ${win.value.name || '空闲'}（${win.value.provider || '-'}）。auto 请求按当前时段选上游。`
})

const autoCard = computed(() => ({
  name: '按时段自动路由',
  desc: win.value.name
    ? `当前命中：${win.value.name}（${win.value.provider || '-'}）`
    : '当前空闲，按配置的默认厂商路由',
}))

function choose(val) {
  if (props.loading) return
  if (current.value === (val || '')) return
  emit('change', val)
}

onMounted(() => emit('refresh'))
</script>

<template>
  <div class="models-page">
    <p class="route-info">{{ routeText }}</p>

    <div class="models-head">
      <div>
        <h3>选择默认模型</h3>
        <p class="models-hint">
          点击卡片立即生效，会改写 config.json；客户端显式写死的模型名不受影响。
          计费规则在「上游厂商」页的模型映射里绑定。
        </p>
      </div>
      <span class="muted">共 {{ models.length }} 个模型</span>
    </div>

    <div v-loading="loading" class="model-grid">
      <button
        type="button"
        class="model-card model-card--auto"
        :class="{ active: !current }"
        :disabled="loading"
        @click="choose('')"
      >
        <div class="model-card-top">
          <span class="model-card-name">{{ autoCard.name }}</span>
          <span v-if="!current" class="model-card-badge">当前</span>
        </div>
        <p class="model-card-desc">{{ autoCard.desc }}</p>
        <div class="model-card-tags">
          <span class="model-tag">auto</span>
          <span v-if="state.auto_model" class="model-tag">别名 {{ state.auto_model }}</span>
        </div>
      </button>

      <div
        v-for="m in models"
        :key="m.name"
        class="model-card"
        :class="{ active: current === m.name }"
        role="button"
        tabindex="0"
        :aria-disabled="loading"
        @click="choose(m.name)"
        @keydown.enter="choose(m.name)"
        @keydown.space.prevent="choose(m.name)"
      >
        <div class="model-card-top">
          <span class="model-card-name" :title="m.name">{{ m.name }}</span>
          <span v-if="current === m.name" class="model-card-badge">当前</span>
        </div>
        <p class="model-card-desc" :title="m.upstream_model || ''">
          上游模型：{{ m.upstream_model || '继承厂商默认' }}
        </p>
        <div class="model-card-tags">
          <span class="model-tag model-tag--provider">{{ m.provider || '-' }}</span>
          <span v-for="p in m.protocols || []" :key="p" class="model-tag">{{ p }}</span>
        </div>
      </div>

      <p v-if="!loading && !models.length" class="models-empty">
        暂无模型，请先在「设置」里添加厂商与模型。
      </p>
    </div>
  </div>
</template>

<style scoped>
.models-page {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
}

.models-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 12px;
}

.models-head h3 {
  margin: 0 0 4px;
  font-size: 15px;
  font-weight: 600;
}

.models-hint {
  margin: 0;
  font-size: 12px;
  color: var(--fn-muted);
}

.model-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 10px;
  min-height: 80px;
}

.model-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 14px;
  text-align: left;
  font: inherit;
  color: var(--fn-text);
  background: var(--fn-surface);
  border: 1px solid var(--fn-border);
  border-radius: 8px;
  box-shadow: 0 1px 2px rgba(31, 35, 41, 0.04);
  cursor: pointer;
  transition: border-color 0.15s, box-shadow 0.15s, background 0.15s;
}

.model-card:hover:not(:disabled):not([aria-disabled='true']) {
  border-color: var(--fn-s1);
  box-shadow: 0 2px 8px rgba(51, 112, 255, 0.12);
}

.model-card:disabled,
.model-card[aria-disabled='true'] {
  cursor: default;
  opacity: 0.7;
}

.model-card:focus-visible {
  outline: 2px solid var(--fn-s1);
  outline-offset: 2px;
}

.model-card.active {
  border-color: var(--fn-s1);
  background: rgba(51, 112, 255, 0.04);
  box-shadow: 0 0 0 1px var(--fn-s1) inset;
}

.model-card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.model-card-name {
  min-width: 0;
  font-size: 14px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.model-card-badge {
  flex-shrink: 0;
  padding: 1px 6px;
  font-size: 11px;
  line-height: 16px;
  color: var(--fn-s1);
  background: rgba(51, 112, 255, 0.1);
  border-radius: 999px;
}

.model-card-desc {
  margin: 0;
  font-size: 12px;
  color: var(--fn-text-2);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.model-card-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.model-tag {
  padding: 1px 6px;
  font-size: 11px;
  line-height: 16px;
  color: var(--fn-text-2);
  background: var(--fn-surface-2);
  border: 1px solid var(--fn-border);
  border-radius: 4px;
}

.model-tag--provider {
  color: var(--fn-s1);
  background: rgba(51, 112, 255, 0.08);
  border-color: transparent;
}

.models-empty {
  grid-column: 1 / -1;
  margin: 0;
  padding: 24px 0;
  text-align: center;
  font-size: 13px;
  color: var(--fn-muted);
}
</style>

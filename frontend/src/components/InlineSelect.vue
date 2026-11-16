<script setup>
import { computed, onBeforeUnmount, ref } from 'vue'

const props = defineProps({
  modelValue: { type: [String, Number], default: '' },
  options: { type: Array, default: () => [] },
  placeholder: { type: String, default: '请选择' },
  clearable: { type: Boolean, default: false },
  disabled: { type: Boolean, default: false },
  size: { type: String, default: 'default' },
})
const emit = defineEmits(['update:modelValue', 'change'])

const btnRef = ref(null)
const open = ref(false)
const pos = ref({ top: 0, left: 0, width: 0 })

const isEmpty = computed(
  () => props.modelValue === '' || props.modelValue === null || props.modelValue === undefined,
)
const selected = computed(() => props.options.find((o) => o.value === props.modelValue))
const displayLabel = computed(() => {
  if (selected.value) return selected.value.label
  return isEmpty.value ? props.placeholder : String(props.modelValue)
})

const listStyle = computed(() => ({
  top: `${pos.value.top}px`,
  left: `${pos.value.left}px`,
  width: `${pos.value.width}px`,
}))

function onKey(e) {
  if (e.key === 'Escape') close()
}

function close() {
  if (!open.value) return
  open.value = false
  window.removeEventListener('scroll', close, true)
  window.removeEventListener('resize', close)
  window.removeEventListener('keydown', onKey)
}

function toggle() {
  if (props.disabled) return
  if (open.value) {
    close()
    return
  }
  const r = btnRef.value?.getBoundingClientRect()
  if (!r) return
  pos.value = { top: r.bottom + 4, left: r.left, width: r.width }
  open.value = true
  window.addEventListener('scroll', close, true)
  window.addEventListener('resize', close)
  window.addEventListener('keydown', onKey)
}

function choose(opt) {
  emit('update:modelValue', opt.value)
  emit('change', opt.value)
  close()
}

function clear() {
  emit('update:modelValue', '')
  emit('change', '')
  close()
}

onBeforeUnmount(close)
</script>

<template>
  <div class="inline-select" :class="{ 'is-small': size === 'small' }">
    <button ref="btnRef" type="button" class="inline-select-btn" :disabled="disabled" @click="toggle">
      <span class="inline-select-label" :class="{ 'is-placeholder': isEmpty }">{{ displayLabel }}</span>
      <span v-if="clearable && !isEmpty" class="inline-select-clear" title="清空" @click.stop="clear">×</span>
      <span class="inline-select-arrow">▾</span>
    </button>
    <div v-if="open" class="inline-select-mask" @click="close" />
    <ul v-if="open" class="inline-select-list" :style="listStyle">
      <li
        v-for="opt in options"
        :key="String(opt.value)"
        :class="{ active: opt.value === modelValue }"
        @click="choose(opt)"
      >
        {{ opt.label }}
      </li>
    </ul>
  </div>
</template>

<style scoped>
.inline-select {
  position: relative;
  width: 100%;
  font-size: 14px;
}

.inline-select-btn {
  width: 100%;
  height: 32px;
  padding: 0 10px;
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--fn-text, #303133);
  background: var(--fn-surface, #fff);
  border: 1px solid var(--fn-border, #dcdfe6);
  border-radius: 6px;
  font: inherit;
  text-align: left;
  cursor: pointer;
}

.inline-select-btn:disabled {
  cursor: default;
  opacity: 0.6;
}

.inline-select.is-small .inline-select-btn {
  height: 24px;
  padding: 0 8px;
  font-size: 12px;
}

.inline-select-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inline-select-label.is-placeholder {
  color: var(--fn-muted, #909399);
}

.inline-select-clear {
  flex-shrink: 0;
  font-size: 14px;
  line-height: 1;
  color: var(--fn-muted, #909399);
}

.inline-select-arrow {
  flex-shrink: 0;
  font-size: 12px;
  color: var(--fn-muted, #909399);
}

.inline-select-mask {
  position: fixed;
  inset: 0;
  z-index: 2999;
}

.inline-select-list {
  position: fixed;
  z-index: 3000;
  margin: 0;
  padding: 4px 0;
  max-height: 280px;
  overflow-y: auto;
  list-style: none;
  background: var(--fn-surface, #fff);
  border: 1px solid var(--fn-border, #dcdfe6);
  border-radius: 6px;
  box-shadow: 0 6px 18px rgba(31, 35, 41, 0.14);
}

.inline-select-list li {
  padding: 7px 10px;
  cursor: pointer;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inline-select-list li:hover {
  background: var(--fn-surface-2, #f5f7fa);
}

.inline-select-list li.active {
  color: #409eff;
  font-weight: 600;
}

.inline-select.is-small .inline-select-list li {
  padding: 5px 8px;
  font-size: 12px;
}
</style>

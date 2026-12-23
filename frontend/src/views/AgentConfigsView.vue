<script setup>
import { computed, onMounted, ref } from 'vue'
import { fetchAgentConfigs } from '../api'
import AgentConfigView from './AgentConfigView.vue'

// 接入工具统一入口：按后端返回的 targets 动态生成 Tab，后续新增客户端无需改这里。
const targets = ref([])
const target = ref('')
const loading = ref(true)
const loadError = ref('')

const currentName = computed(() => {
  const hit = targets.value.find((t) => t.id === target.value)
  return hit?.name || hit?.id || ''
})

onMounted(async () => {
  try {
    const data = await fetchAgentConfigs()
    targets.value = data?.targets || []
    if (targets.value.length) target.value = targets.value[0].id
    else loadError.value = '没有可接入的客户端'
  } catch (e) {
    loadError.value = e.message || '加载接入工具失败'
  } finally {
    loading.value = false
  }
})
</script>

<template>
  <div class="agent-configs-page">
    <div class="agent-configs-tabbar">
      <div class="settings-tab-bar" role="tablist" aria-label="接入工具">
        <button
          v-for="t in targets"
          :key="t.id"
          type="button"
          role="tab"
          class="settings-tab"
          :class="{ active: target === t.id }"
          :aria-selected="target === t.id"
          @click="target = t.id"
        >
          <span class="settings-tab-text">{{ t.name || t.id }}</span>
        </button>
      </div>
    </div>
    <div v-if="loading" class="settings-empty">正在加载…</div>
    <AgentConfigView v-else-if="target" :key="target" :target="target" :label="currentName" />
    <div v-else-if="loadError" class="settings-empty">{{ loadError }}</div>
  </div>
</template>

<style scoped>
.agent-configs-page {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
}

.agent-configs-tabbar {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  padding: 8px var(--fn-page-pad-x) 0;
}
</style>

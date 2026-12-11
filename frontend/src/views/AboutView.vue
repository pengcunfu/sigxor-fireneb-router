<script setup>
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { fetchAbout } from '../api'

defineProps({
  version: { type: String, default: 'dev' },
})

const info = ref(null)
const loading = ref(true)

async function load() {
  loading.value = true
  try {
    info.value = await fetchAbout()
  } catch (e) {
    ElMessage.error('加载信息失败：' + e.message)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="about-page">
    <section class="about-card">
      <h3>{{ info?.name || 'Fireneb Router' }}</h3>
      <p class="about-tagline">{{ info?.tagline || '本地多协议代理' }}</p>
      <p class="about-desc">
        按时段自动切换上游，也支持在请求里指定模型直连。同一端口提供 Anthropic Messages、OpenAI Chat Completions 与
        Responses 等协议透传。
      </p>
      <div class="about-version-row">
        <span class="label">版本</span>
        <code class="version">{{ version }}</code>
        <span class="label">发布日期</span>
        <code class="version">{{ info?.release_date || '—' }}</code>
      </div>
    </section>
  </div>
</template>

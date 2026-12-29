<script setup>
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { fetchAbout, fetchChangelog } from '../api'
import { parseChangelog } from '../utils/changelog'

defineProps({
  version: { type: String, default: 'dev' },
})

const info = ref(null)
const loading = ref(true)

const releases = ref([])
const openReleases = ref([])
const changelogLoading = ref(true)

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

async function loadChangelog() {
  changelogLoading.value = true
  try {
    releases.value = parseChangelog(await fetchChangelog())
    openReleases.value = releases.value.length ? [releases.value[0].version] : []
  } catch {
    // 旧后端没有更新日志接口时静默降级，不影响「关于」页其他信息。
    releases.value = []
  } finally {
    changelogLoading.value = false
  }
}

onMounted(() => {
  load()
  loadChangelog()
})

// 桌面壳优先用系统浏览器打开外链，Web 版退回新标签页。
function openExternal(url) {
  if (!url) return
  if (window.runtime?.BrowserOpenURL) {
    window.runtime.BrowserOpenURL(url)
    return
  }
  window.open(url, '_blank', 'noopener')
}
</script>

<template>
  <div class="about-page">
    <section v-loading="loading" class="about-card">
      <h3>{{ info?.name || 'SigXorRouter 燧岚路由' }}</h3>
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
      <div class="about-contact-row">
        <span class="label">官网</span>
        <a :href="info?.website" @click.prevent="openExternal(info?.website)">
          {{ info?.website }}
        </a>
        <span class="label">邮箱</span>
        <a :href="`mailto:${info?.email}`" @click.prevent="openExternal(`mailto:${info?.email}`)">
          {{ info?.email }}
        </a>
      </div>
    </section>

    <section v-loading="changelogLoading" class="about-card about-changelog">
      <div class="about-changelog-head">
        <h3>更新日志</h3>
        <span class="about-changelog-hint">随当前版本内嵌</span>
      </div>
      <p v-if="!changelogLoading && !releases.length" class="about-desc muted">暂无更新日志</p>
      <el-collapse v-else v-model="openReleases" class="changelog-collapse">
        <el-collapse-item v-for="(rel, idx) in releases" :key="rel.version" :name="rel.version">
          <template #title>
            <div class="changelog-title">
              <span class="changelog-version">{{ rel.version }}</span>
              <span v-if="rel.date" class="changelog-date">{{ rel.date }}</span>
              <span v-if="idx === 0" class="changelog-badge">最新</span>
            </div>
          </template>
          <div v-for="(sec, si) in rel.sections" :key="si" class="changelog-section">
            <h4 v-if="sec.title">{{ sec.title }}</h4>
            <ul class="changelog-items">
              <li v-for="(item, ii) in sec.items" :key="ii" class="changelog-item">
                <template v-for="(tok, ti) in item" :key="ti">
                  <strong v-if="tok.type === 'bold'">{{ tok.text }}</strong>
                  <code v-else-if="tok.type === 'code'">{{ tok.text }}</code>
                  <span v-else>{{ tok.text }}</span>
                </template>
              </li>
            </ul>
          </div>
          <p v-if="!rel.sections.length" class="about-desc muted">该版本暂无条目</p>
        </el-collapse-item>
      </el-collapse>
    </section>
  </div>
</template>

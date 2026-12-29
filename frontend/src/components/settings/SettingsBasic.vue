<script setup>
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import InlineSelect from '../InlineSelect.vue'
import { fetchAutostart, setAutostart } from '../../api'

const props = defineProps({
  draft: { type: Object, required: true },
})

const providerNames = computed(() => Object.keys(props.draft.providers || {}).sort())
const modelNames = computed(() =>
  Object.keys(props.draft.models || {})
    .filter((k) => !String(k).startsWith('__draft_'))
    .sort(),
)

// 开机自启是系统状态而非配置文件字段，切换后立即写入注册表，不走底部「保存」。
const autostart = ref({ supported: false, enabled: false })
const autostartLoading = ref(false)
const autostartSaving = ref(false)

async function loadAutostart() {
  autostartLoading.value = true
  try {
    autostart.value = await fetchAutostart()
  } catch {
    autostart.value = { supported: false, enabled: false }
  } finally {
    autostartLoading.value = false
  }
}

async function toggleAutostart(enabled) {
  autostartSaving.value = true
  try {
    autostart.value = await setAutostart(enabled)
    ElMessage.success(enabled ? '已开启开机自启，登录后将后台运行' : '已关闭开机自启')
  } catch (e) {
    ElMessage.error('设置开机自启失败：' + e.message)
    await loadAutostart()
  } finally {
    autostartSaving.value = false
  }
}

onMounted(loadAutostart)
</script>

<template>
  <section class="settings-section settings-section--flat">
    <h2>基础设置</h2>
    <p class="desc">下方「监听 / 日志 / 统计文件」修改后需重启进程；其余项保存后立即生效。</p>

    <div class="settings-subblock">
      <h3>进程与文件</h3>
      <el-form label-position="top" size="small" class="settings-form-compact">
        <el-row :gutter="10">
          <el-col :xs="24" :sm="8">
            <el-form-item label="监听地址 listen">
              <el-input v-model="draft.listen" placeholder="127.0.0.1:4169" />
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-form-item label="日志文件（按日）">
              <el-input v-model="draft.log_file" placeholder="fireneb-router.log → 每日 .YYYY-MM-DD.log" />
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-form-item label="统计库（SQLite）">
              <el-input v-model="draft.stats_file" placeholder="fireneb-router-stats.db" />
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-form-item label="日志保留天数">
              <el-input-number
                v-model="draft.log_retention_days"
                :min="-1"
                :max="3650"
                :step="1"
                controls-position="right"
                style="width: 100%"
              />
              <span class="desc">只作用于按日运行日志文件；-1 表示永久保留，默认 7 天。</span>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-form-item label="调用记录保留天数">
              <el-input-number
                v-model="draft.stats_retention_days"
                :min="-1"
                :max="3650"
                :step="1"
                controls-position="right"
                style="width: 100%"
              />
              <span class="desc">统计库里的调用记录；0 或 -1 表示永久保留（默认）。</span>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-form-item label="调用详情保留天数">
              <el-input-number
                v-model="draft.payload_retention_days"
                :min="-1"
                :max="3650"
                :step="1"
                controls-position="right"
                style="width: 100%"
              />
              <span class="desc">请求 / 响应内容；-1 表示永久保留，默认 7 天。</span>
            </el-form-item>
          </el-col>
        </el-row>
      </el-form>
    </div>

    <div class="settings-subblock">
      <h3>默认路由</h3>
      <el-form label-position="top" size="small" class="settings-form-compact">
        <el-row :gutter="10">
          <el-col :xs="24" :sm="8">
            <el-form-item label="默认厂商">
              <InlineSelect
                v-model="draft.default_provider"
                style="width: 100%"
                placeholder="未命中时段时使用"
                :options="providerNames.map((n) => ({ label: n, value: n }))"
              />
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-form-item label="auto 模型名">
              <el-input v-model="draft.auto_model" placeholder="auto" />
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-form-item label="默认直连模型">
              <InlineSelect
                v-model="draft.default_model"
                clearable
                placeholder="留空 = 按时段路由"
                style="width: 100%"
                :options="modelNames.map((n) => ({ label: n, value: n }))"
              />
            </el-form-item>
          </el-col>
        </el-row>
      </el-form>
    </div>
    <div class="settings-subblock">
      <h3>开机自启</h3>
      <div class="settings-toggle-row">
        <el-switch
          :model-value="autostart.enabled"
          :loading="autostartLoading || autostartSaving"
          :disabled="!autostart.supported || autostartSaving"
          @change="toggleAutostart"
        />
        <div class="settings-toggle-text">
          <p class="desc">登录 Windows 后自动在后台启动（不弹窗），可从托盘图标打开面板；切换后立即生效。</p>
          <p v-if="!autostart.supported" class="desc">
            当前平台或运行方式不支持开机自启，请在 Windows 桌面版中设置。
          </p>
        </div>
      </div>
    </div>
  </section>
</template>

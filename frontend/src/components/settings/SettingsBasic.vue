<script setup>
import { computed } from 'vue'
import InlineSelect from '../InlineSelect.vue'

const props = defineProps({
  draft: { type: Object, required: true },
})

const providerNames = computed(() => Object.keys(props.draft.providers || {}).sort())
const modelNames = computed(() =>
  Object.keys(props.draft.models || {})
    .filter((k) => !String(k).startsWith('__draft_'))
    .sort(),
)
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
  </section>
</template>

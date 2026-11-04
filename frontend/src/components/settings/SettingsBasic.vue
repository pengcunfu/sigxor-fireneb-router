<script setup>
import { computed } from 'vue'

const props = defineProps({
  draft: { type: Object, required: true },
})

const providerNames = computed(() => Object.keys(props.draft.providers || {}).sort())
const modelNames = computed(() => Object.keys(props.draft.models || {}).sort())
</script>

<template>
  <section class="settings-section">
    <h2>基础设置</h2>
    <p class="desc">监听地址与日志路径改动后需重启；其余字段保存即生效。</p>
    <el-form label-position="top">
      <el-row :gutter="16">
        <el-col :xs="24" :sm="12" :md="8">
          <el-form-item label="listen">
            <el-input v-model="draft.listen" />
            <div class="muted">改动需重启</div>
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12" :md="8">
          <el-form-item label="log_file">
            <el-input v-model="draft.log_file" />
            <div class="muted">改动需重启</div>
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12" :md="8">
          <el-form-item label="stats_file">
            <el-input v-model="draft.stats_file" />
            <div class="muted">改动需重启</div>
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12" :md="8">
          <el-form-item label="default_provider">
            <el-select v-model="draft.default_provider" style="width: 100%">
              <el-option v-for="n in providerNames" :key="n" :label="n" :value="n" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12" :md="8">
          <el-form-item label="auto_model">
            <el-input v-model="draft.auto_model" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12" :md="8">
          <el-form-item label="default_model">
            <el-select v-model="draft.default_model" clearable placeholder="按时段自动路由" style="width: 100%">
              <el-option v-for="n in modelNames" :key="n" :label="n" :value="n" />
            </el-select>
          </el-form-item>
        </el-col>
      </el-row>
    </el-form>
  </section>
</template>

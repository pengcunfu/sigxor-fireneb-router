<script setup>
import { computed } from 'vue'
import { ElMessage } from 'element-plus'

const PROTOS = ['chat', 'anthropic', 'responses']

const props = defineProps({
  draft: { type: Object, required: true },
})

const providerNames = computed(() => Object.keys(props.draft.providers || {}))

function addProvider() {
  let i = 1
  let name = 'provider-' + i
  while (props.draft.providers[name]) {
    i++
    name = 'provider-' + i
  }
  props.draft.providers[name] = {
    api_key: '',
    model: '',
    override_model: true,
    protocols: { chat: { base_url: 'https://' } },
  }
  if (!props.draft.default_provider) props.draft.default_provider = name
}

function removeProvider(name) {
  delete props.draft.providers[name]
  const left = Object.keys(props.draft.providers)
  if (props.draft.default_provider === name) props.draft.default_provider = left[0] || ''
  Object.values(props.draft.models || {}).forEach((m) => {
    if (m && m.provider === name) m.provider = props.draft.default_provider
  })
  ;(props.draft.windows || []).forEach((w) => {
    if (w && w.provider === name) w.provider = props.draft.default_provider
  })
}

function renameProvider(oldName, newName) {
  newName = (newName || '').trim()
  if (!newName || newName === oldName) return
  if (props.draft.providers[newName]) {
    ElMessage.error('provider 名称已存在：' + newName)
    return
  }
  props.draft.providers[newName] = props.draft.providers[oldName]
  delete props.draft.providers[oldName]
  if (props.draft.default_provider === oldName) props.draft.default_provider = newName
  Object.values(props.draft.models || {}).forEach((m) => {
    if (m && m.provider === oldName) m.provider = newName
  })
  ;(props.draft.windows || []).forEach((w) => {
    if (w && w.provider === oldName) w.provider = newName
  })
}

function toggleProto(pname, proto, enabled) {
  const p = props.draft.providers[pname]
  if (!p) return
  p.protocols ||= {}
  if (enabled) {
    if (!p.protocols[proto]) p.protocols[proto] = { base_url: '' }
  } else {
    delete p.protocols[proto]
  }
}
</script>

<template>
  <section class="settings-section">
    <div style="display: flex; align-items: center; gap: 12px; margin-bottom: 4px">
      <h2 style="margin: 0">Providers</h2>
      <span class="spacer" />
      <el-button @click="addProvider">添加 provider</el-button>
    </div>
    <p class="desc">每个厂商可配置 chat / anthropic / responses 三种协议端点；端点字段留空时回退到 provider 默认值。</p>

    <div v-if="!providerNames.length" class="muted" style="padding: 20px; text-align: center">暂无 provider，请添加</div>

    <div v-for="name in providerNames" :key="name" class="provider-card">
      <el-form label-position="top">
        <el-row :gutter="12">
          <el-col :xs="24" :sm="12" :md="6">
            <el-form-item label="名称">
              <el-input :model-value="name" @change="(v) => renameProvider(name, v)" />
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="12" :md="6">
            <el-form-item label="api_key">
              <el-input v-model="draft.providers[name].api_key" show-password />
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="12" :md="5">
            <el-form-item label="model">
              <el-input v-model="draft.providers[name].model" />
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="12" :md="4">
            <el-form-item label="auth_header">
              <el-select v-model="draft.providers[name].auth_header" clearable placeholder="默认 bearer" style="width: 100%">
                <el-option label="bearer" value="bearer" />
                <el-option label="x-api-key" value="x-api-key" />
                <el-option label="both" value="both" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :sm="12" :md="3">
            <el-form-item label=" ">
              <div style="display: flex; gap: 8px; align-items: center; height: 32px">
                <el-checkbox v-model="draft.providers[name].override_model">override</el-checkbox>
                <el-button type="danger" link @click="removeProvider(name)">删除</el-button>
              </div>
            </el-form-item>
          </el-col>
        </el-row>
      </el-form>

      <div
        v-for="proto in PROTOS"
        :key="proto"
        class="proto-block"
        :class="{ disabled: !draft.providers[name].protocols?.[proto] }"
      >
        <div style="display: flex; align-items: center; gap: 10px; margin-bottom: 8px">
          <el-checkbox
            :model-value="!!draft.providers[name].protocols?.[proto]"
            @change="(v) => toggleProto(name, proto, v)"
          >
            {{ proto }}
          </el-checkbox>
        </div>
        <el-form v-if="draft.providers[name].protocols?.[proto]" label-position="top">
          <el-row :gutter="12">
            <el-col :xs="24" :sm="12" :md="8">
              <el-form-item label="base_url">
                <el-input v-model="draft.providers[name].protocols[proto].base_url" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :md="6">
              <el-form-item label="api_key（可选覆盖）">
                <el-input v-model="draft.providers[name].protocols[proto].api_key" show-password />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :md="5">
              <el-form-item label="model（可选覆盖）">
                <el-input v-model="draft.providers[name].protocols[proto].model" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :md="5">
              <el-form-item label="auth_header">
                <el-select
                  v-model="draft.providers[name].protocols[proto].auth_header"
                  clearable
                  placeholder="继承"
                  style="width: 100%"
                >
                  <el-option label="bearer" value="bearer" />
                  <el-option label="x-api-key" value="x-api-key" />
                  <el-option label="both" value="both" />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :md="4">
              <el-form-item label=" ">
                <el-checkbox v-model="draft.providers[name].protocols[proto].override_model">override_model</el-checkbox>
              </el-form-item>
            </el-col>
          </el-row>
        </el-form>
      </div>
    </div>
  </section>
</template>

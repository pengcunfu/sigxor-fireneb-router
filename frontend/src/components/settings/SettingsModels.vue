<script setup>
import { computed } from 'vue'
import { ElMessage } from 'element-plus'

const props = defineProps({
  draft: { type: Object, required: true },
})

const providerNames = computed(() => Object.keys(props.draft.providers || {}).sort())
const modelRows = computed(() =>
  Object.keys(props.draft.models || {}).map((name) => ({
    name,
    provider: props.draft.models[name]?.provider || '',
    model: props.draft.models[name]?.model || '',
  })),
)

function addModel() {
  props.draft.models ||= {}
  const p = providerNames.value[0] || ''
  let i = 1
  let name = 'model-' + i
  while (props.draft.models[name]) {
    i++
    name = 'model-' + i
  }
  props.draft.models[name] = { provider: p }
}

function updateModelRow(oldName, field, value) {
  if (field === 'name') {
    const next = (value || '').trim()
    if (!next || next === oldName) return
    if (props.draft.models[next]) {
      ElMessage.error('模型名已存在：' + next)
      return
    }
    props.draft.models[next] = props.draft.models[oldName]
    delete props.draft.models[oldName]
    if (props.draft.default_model === oldName) props.draft.default_model = next
    return
  }
  const row = props.draft.models[oldName]
  if (!row) return
  if (field === 'provider') row.provider = value
  if (field === 'model') {
    if (value) row.model = value
    else delete row.model
  }
}

function removeModel(name) {
  delete props.draft.models[name]
  if (props.draft.default_model === name) props.draft.default_model = ''
}
</script>

<template>
  <section class="settings-section">
    <div style="display: flex; align-items: center; gap: 12px; margin-bottom: 4px">
      <h2 style="margin: 0">Models</h2>
      <span class="spacer" />
      <el-button @click="addModel">添加模型</el-button>
    </div>
    <p class="desc">客户端模型名到 provider 的直连映射。名称不能与 auto / auto_model 冲突。</p>
    <el-table :data="modelRows" size="small" empty-text="暂无模型映射">
      <el-table-column label="客户端模型名" min-width="160">
        <template #default="{ row }">
          <el-input :model-value="row.name" @change="(v) => updateModelRow(row.name, 'name', v)" />
        </template>
      </el-table-column>
      <el-table-column label="Provider" min-width="140">
        <template #default="{ row }">
          <el-select :model-value="row.provider" style="width: 100%" @change="(v) => updateModelRow(row.name, 'provider', v)">
            <el-option v-for="n in providerNames" :key="n" :label="n" :value="n" />
          </el-select>
        </template>
      </el-table-column>
      <el-table-column label="上游模型（可选）" min-width="160">
        <template #default="{ row }">
          <el-input :model-value="row.model" placeholder="可选" @change="(v) => updateModelRow(row.name, 'model', v)" />
        </template>
      </el-table-column>
      <el-table-column label="" width="80">
        <template #default="{ row }">
          <el-button type="danger" link @click="removeModel(row.name)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>
  </section>
</template>

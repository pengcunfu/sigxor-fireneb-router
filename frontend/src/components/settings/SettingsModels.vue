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
  <section class="settings-section settings-section--flat">
    <div class="settings-section-head">
      <div>
        <h2>模型映射</h2>
        <p class="desc">客户端写死的模型名会直连到对应厂商；留空上游模型则使用厂商默认模型。</p>
      </div>
      <el-button type="primary" size="small" @click="addModel">添加映射</el-button>
    </div>

    <el-table :data="modelRows" size="small" class="settings-table" empty-text="暂无映射（仅 auto / 时段路由生效）">
      <el-table-column label="客户端模型名" min-width="140">
        <template #default="{ row }">
          <el-input
            size="small"
            :model-value="row.name"
            @change="(v) => updateModelRow(row.name, 'name', v)"
          />
        </template>
      </el-table-column>
      <el-table-column label="厂商" width="140">
        <template #default="{ row }">
          <el-select
            size="small"
            :model-value="row.provider"
            style="width: 100%"
            @change="(v) => updateModelRow(row.name, 'provider', v)"
          >
            <el-option v-for="n in providerNames" :key="n" :label="n" :value="n" />
          </el-select>
        </template>
      </el-table-column>
      <el-table-column label="上游模型（可选）" min-width="140">
        <template #default="{ row }">
          <el-input
            size="small"
            :model-value="row.model"
            placeholder="继承厂商默认"
            @change="(v) => updateModelRow(row.name, 'model', v)"
          />
        </template>
      </el-table-column>
      <el-table-column label="" width="64" align="right">
        <template #default="{ row }">
          <el-button type="danger" link size="small" @click="removeModel(row.name)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>
  </section>
</template>

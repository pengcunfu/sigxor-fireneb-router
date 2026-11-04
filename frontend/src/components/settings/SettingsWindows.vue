<script setup>
import { computed } from 'vue'

const props = defineProps({
  draft: { type: Object, required: true },
})

const providerNames = computed(() => Object.keys(props.draft.providers || {}).sort())

function addWindow() {
  props.draft.windows ||= []
  props.draft.windows.push({
    name: '新时段',
    start: '09:00',
    end: '18:00',
    provider: props.draft.default_provider || providerNames.value[0] || '',
  })
}

function removeWindow(idx) {
  props.draft.windows.splice(idx, 1)
}
</script>

<template>
  <section class="settings-section">
    <div style="display: flex; align-items: center; gap: 12px; margin-bottom: 4px">
      <h2 style="margin: 0">时段 Windows</h2>
      <span class="spacer" />
      <el-button @click="addWindow">添加时段</el-button>
    </div>
    <p class="desc">命中时段时走指定 provider；未命中则用 default_provider。结束早于开始表示跨天。</p>
    <el-table :data="draft.windows" size="small" empty-text="暂无时段（全部走 default_provider）">
      <el-table-column label="名称" min-width="120">
        <template #default="{ row }">
          <el-input v-model="row.name" />
        </template>
      </el-table-column>
      <el-table-column label="开始" width="120">
        <template #default="{ row }">
          <el-input v-model="row.start" placeholder="HH:MM" />
        </template>
      </el-table-column>
      <el-table-column label="结束" width="120">
        <template #default="{ row }">
          <el-input v-model="row.end" placeholder="HH:MM" />
        </template>
      </el-table-column>
      <el-table-column label="Provider" min-width="140">
        <template #default="{ row }">
          <el-select v-model="row.provider" style="width: 100%">
            <el-option v-for="n in providerNames" :key="n" :label="n" :value="n" />
          </el-select>
        </template>
      </el-table-column>
      <el-table-column label="" width="80">
        <template #default="{ $index }">
          <el-button type="danger" link @click="removeWindow($index)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>
  </section>
</template>

<script setup>
import { computed } from 'vue'
import InlineSelect from '../InlineSelect.vue'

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
  <section class="settings-section settings-section--flat">
    <div class="settings-section-head">
      <div>
        <h2>时段路由</h2>
        <p class="desc">在时间段内将 auto 请求路由到指定厂商；结束时间早于开始表示跨天。</p>
      </div>
      <el-button type="primary" size="small" @click="addWindow">添加时段</el-button>
    </div>

    <el-table :data="draft.windows" size="small" class="settings-table" empty-text="未配置时段（全部走默认厂商）">
      <el-table-column label="名称" min-width="100">
        <template #default="{ row }">
          <el-input v-model="row.name" size="small" />
        </template>
      </el-table-column>
      <el-table-column label="开始" width="100">
        <template #default="{ row }">
          <el-input v-model="row.start" size="small" placeholder="09:00" />
        </template>
      </el-table-column>
      <el-table-column label="结束" width="100">
        <template #default="{ row }">
          <el-input v-model="row.end" size="small" placeholder="18:00" />
        </template>
      </el-table-column>
      <el-table-column label="厂商" min-width="120">
        <template #default="{ row }">
          <InlineSelect
            v-model="row.provider"
            size="small"
            style="width: 100%"
            :options="providerNames.map((n) => ({ label: n, value: n }))"
          />
        </template>
      </el-table-column>
      <el-table-column label="" width="64" align="right">
        <template #default="{ $index }">
          <el-button type="danger" link size="small" @click="removeWindow($index)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>
  </section>
</template>

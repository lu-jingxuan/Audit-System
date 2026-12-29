<script setup lang="ts">
import { computed, ref } from 'vue'
import { BuildingOffice, CircleCheck, ListCheck, Search, Close } from '../icons/keyline'
import WorkbenchTabs from './WorkbenchTabs.vue'
import WorkbenchToolbar from './WorkbenchToolbar.vue'
import AppSelect from './AppSelect.vue'
import type { WorkbenchModule } from './workbenchSamples'

const { module, hideToolbar } = defineProps<{ module: WorkbenchModule; hideToolbar?: boolean }>()
const period = defineModel<string>('period', { required: true })
const activeIndex = ref(0)
const query = ref('')
const status = ref('')
const selectedCode = ref('')
const activeView = computed(() => module.views[activeIndex.value])
const statuses = computed(() => [...new Set(activeView.value.records.map(record => record.status))])
const statusOptions = computed(() => [{ value: '', label: '全部状态' }, ...statuses.value.map(item => ({ label: item, value: item }))])
const records = computed(() => {
  const term = query.value.trim().toLocaleLowerCase()
  return activeView.value.records.filter(record =>
    (!status.value || record.status === status.value) &&
    [record.name, record.code, record.scope].some(value => value.toLocaleLowerCase().includes(term)),
  )
})
const selected = computed(() => records.value.find(record => record.code === selectedCode.value) ?? records.value[0])

function switchView(index: number) {
  activeIndex.value = index
  query.value = ''
  status.value = ''
  selectedCode.value = ''
}

function statusTone(value: string) {
  if (['已连接', '已完成', '已通过', '已回函', '已归档', '可查阅'].includes(value)) return 'positive'
  if (value.startsWith('待')) return 'waiting'
  return ''
}
</script>

<template>
  <div class="org-page">
    <section class="org-workbench" :aria-label="module.label + '工作区'">
      <WorkbenchToolbar v-if="!hideToolbar" v-model="period">
        <WorkbenchTabs :active="activeIndex" :aria-label="module.label + '功能'">
          <button v-for="(item, index) in module.views" :key="item.label" class="org-tab" :aria-pressed="activeIndex === index" @click="switchView(index)">
            <component :is="item.icon" :size="15" />{{ item.label }}
          </button>
        </WorkbenchTabs>
      </WorkbenchToolbar>
      <div class="org-layout">
        <section class="org-list" :aria-label="activeView.label">
          <header class="org-list-heading"><div><h2>{{ activeView.label }}</h2></div></header>
          <div class="org-controls">
            <div class="org-search">
              <Search :size="16" />
              <input v-model="query" aria-label="搜索记录" placeholder="搜索名称、编号或组织">
              <button v-if="query" class="icon-button" aria-label="清除搜索" @click="query = ''"><Close :size="14" /></button>
            </div>
            <AppSelect v-model="status" label="筛选状态" :options="statusOptions" />
          </div>
          <div class="org-table-scroll">
            <table class="org-table">
              <thead><tr><th scope="col">名称</th><th scope="col">所属组织</th><th scope="col">状态</th></tr></thead>
              <tbody>
                <tr v-for="record in records" :key="record.code" :class="{ chosen: selected?.code === record.code }">
                  <td>
                    <button class="org-entity-button" :aria-pressed="selected?.code === record.code" @click="selectedCode = record.code">
                      <span class="org-icon org-entity-icon violet"><component :is="activeView.icon" :size="16" /></span>
                      <span class="org-entity-name">{{ record.name }}<small>{{ record.code }}</small></span>
                    </button>
                  </td>
                  <td>{{ record.scope }}</td>
                  <td><span class="org-status" :class="statusTone(record.status)">{{ record.status }}</span></td>
                </tr>
                <tr v-if="!records.length"><td colspan="3" class="org-empty">未找到符合条件的记录。</td></tr>
              </tbody>
            </table>
          </div>
          <footer class="org-list-footer">显示 {{ records.length }} 条记录</footer>
        </section>

        <aside class="org-details" aria-label="记录详情">
          <template v-if="selected">
            <header class="org-details-header">
              <span class="org-icon violet"><component :is="activeView.icon" :size="18" /></span>
              <div><span class="org-detail-caption">{{ activeView.label }} · {{ selected.code }}</span><h3>{{ selected.name }}</h3></div>
            </header>
            <dl>
              <div><dt><BuildingOffice :size="16" />所属组织</dt><dd>{{ selected.scope }}</dd></div>
              <div><dt><CircleCheck :size="16" />状态</dt><dd><span class="org-status" :class="statusTone(selected.status)">{{ selected.status }}</span></dd></div>
              <div v-for="[label, value] in selected.details" :key="label"><dt><ListCheck :size="16" />{{ label }}</dt><dd>{{ value }}</dd></div>
            </dl>
          </template>
          <p v-else class="org-empty">选择一条记录查看详情。</p>
        </aside>
      </div>
    </section>
  </div>
</template>

<style src="./workbench.css"></style>


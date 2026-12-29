<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ArrowDownToLine } from '../../icons/keyline'
import AppSelect from '../../components/AppSelect.vue'
import WorkbenchTabs from '../../components/WorkbenchTabs.vue'
import CarryoverImport from './CarryoverImport.vue'
import type { CarryoverLinesPage, CarryoverRun, CarryoverTotalsPage } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number }>()
const runs = ref<CarryoverRun[]>([])
const runId = ref(0)
const tabs = ['核对汇总', '指定匹配', 'FIFO估算', '本年待核', '上年未衔接'] as const
type View = typeof tabs[number]
const view = ref<View>('核对汇总')
const differencesOnly = ref(false)
const totals = ref<CarryoverTotalsPage>()
const lines = ref<CarryoverLinesPage>()
const offset = ref(0)
const importing = ref(false)
const busy = ref(false)
const importer = ref<InstanceType<typeof CarryoverImport>>()
const controlsBusy = computed(() => busy.value || Boolean(importer.value?.busy))
const notice = ref('')
const error = ref('')
const pageSize = 100
const selected = computed(() => runs.value.find(run => run.id === runId.value))
const options = computed(() => runs.value.map(run => ({
  value: run.id, label: '#' + run.id + ' · ' + run.unitName + ' · ' + run.ledger + ' · ' + run.fileName,
})))
const page = computed(() => view.value === '核对汇总' ? totals.value : lines.value)

async function run(task: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await task()
  } catch (failure) {
    const message = failure instanceof Error ? failure.message : String(failure)
    error.value = /[\u4e00-\u9fff]/.test(message) ? message : '期初衔接操作失败，请重试。'
  } finally {
    busy.value = false
  }
}

async function fetchPage(from: number) {
  if (!runId.value) return
  const { ListCarryoverTotals, ListCarryoverLines } = await import('../../../bindings/audit-system/backend/app/workbench')
  if (view.value === '核对汇总') totals.value = await ListCarryoverTotals(props.projectId, runId.value, differencesOnly.value, from)
  else lines.value = await ListCarryoverLines(props.projectId, runId.value, view.value, from)
  offset.value = from
}

function loadRuns(preferred = 0) {
  return run(async () => {
    const { ListOpeningCarryovers } = await import('../../../bindings/audit-system/backend/app/workbench')
    runs.value = await ListOpeningCarryovers(props.projectId)
    runId.value = runs.value.find(record => record.id === (preferred || runId.value))?.id ?? runs.value[0]?.id ?? 0
    if (!runId.value) importing.value = true
    totals.value = undefined
    lines.value = undefined
    await fetchPage(0)
  })
}

function refreshPage() {
  totals.value = undefined
  lines.value = undefined
  return run(() => fetchPage(0))
}

function chooseRun(id: number) {
  runId.value = id
  notice.value = ''
  return refreshPage()
}

function chooseView(next: View) {
  view.value = next
  return refreshPage()
}

function pageBy(step: number) {
  return run(() => fetchPage(offset.value + step * pageSize))
}

function saved(id: number) {
  importing.value = false
  view.value = '核对汇总'
  differencesOnly.value = false
  return loadRuns(id)
}

function exportLines(category: '指定匹配' | 'FIFO估算') {
  return run(async () => {
    notice.value = ''
    const { ExportOpeningCarryover } = await import('../../../bindings/audit-system/backend/app/workbench')
    const count = await ExportOpeningCarryover(props.projectId, runId.value, category)
    if (count) notice.value = '已导出 ' + count + ' 条' + category + '明细。'
  })
}

onMounted(() => loadRuns())
</script>

<template>
  <div class="org-workbench">
    <section class="panel carryover-panel" aria-label="上年往来衔接">
      <header class="carryover-header">
        <div><h2>上年往来衔接</h2><p>核对上年期末与本年期初，按已确认的单据关系匹配。</p></div>
        <button class="button" type="button" :disabled="controlsBusy" :aria-expanded="importing" @click="importing = !importing">{{ importing ? '收起导入' : '导入两期明细' }}</button>
      </header>
      <CarryoverImport v-show="importing" ref="importer" :project-id="projectId" @saved="saved" />
      <div v-if="selected" class="carryover-toolbar">
        <AppSelect :model-value="runId" label="已保存衔接记录" :options="options" :disabled="controlsBusy" @update:model-value="chooseRun" />
        <button class="button" type="button" :disabled="controlsBusy || !selected.confirmed" @click="exportLines('指定匹配')"><ArrowDownToLine :size="14" />导出指定匹配</button>
        <button class="button" type="button" :disabled="controlsBusy || !selected.estimated" @click="exportLines('FIFO估算')"><ArrowDownToLine :size="14" />导出 FIFO 估算</button>
      </div>
      <p v-if="notice" class="carryover-note" role="status">{{ notice }}</p>
      <p v-if="error" class="carryover-note carryover-error" role="alert">{{ error }} <button class="button" type="button" :disabled="controlsBusy" @click="loadRuns()">重新加载</button></p>
      <p v-else-if="busy" class="carryover-note" role="status">正在读取衔接结果…</p>
      <p v-else-if="!selected" class="carryover-note">还没有已保存的期初衔接记录。</p>
    </section>
    <section v-if="selected" class="panel carryover-panel" aria-label="期初衔接结果">
      <header class="carryover-header">
        <div><h3>{{ selected.auditYear }} 年期初衔接</h3>
          <p>{{ selected.unitName }} · {{ selected.ledger }} · {{ selected.basis }} · {{ selected.layer }} · {{ selected.fileName }}</p>
        </div>
        <span class="carryover-difference">{{ selected.mismatches }} 组期初不符</span>
      </header>
      <p v-if="selected.fifo" class="carryover-note">FIFO 确认依据：{{ selected.assumption }}</p>
      <div class="carryover-toolbar">
        <WorkbenchTabs :active="view" aria-label="衔接结果类别">
          <button v-for="item in tabs" :key="item" class="org-tab" type="button" :aria-pressed="view === item" :disabled="controlsBusy" @click="chooseView(item)">{{ item }}</button>
        </WorkbenchTabs>
        <label v-if="view === '核对汇总'" class="carryover-choice"><input v-model="differencesOnly" type="checkbox" :disabled="controlsBusy" @change="refreshPage">仅显示期初不符</label>
      </div>
      <div v-if="view === '核对汇总' && totals?.records.length" class="table-scroll"><table>
        <thead><tr><th>往来</th><th>科目</th><th>客商</th><th>币种</th><th>上年期末</th><th>本年期初</th><th>期初差额</th><th>指定匹配</th><th>FIFO 估算</th><th>本年待核</th><th>上年未衔接</th></tr></thead>
        <tbody><tr v-for="row in totals.records" :key="[row.kind, row.account, row.code, row.currency, row.reverse].join('/')">
          <td>{{ row.kind }}<span v-if="row.reverse"> · 反向</span></td><td>{{ row.account }}</td><td>{{ row.name }} · {{ row.code }}</td><td>{{ row.currency }}</td>
          <td>{{ row.previous }}</td><td>{{ row.opening }}</td><td :class="{ 'carryover-error': row.difference !== '0.00' }">{{ row.difference }}</td>
          <td>{{ row.confirmed }}</td><td>{{ row.estimated }}</td><td>{{ row.pending }}</td><td>{{ row.unused }}</td>
        </tr></tbody>
      </table></div>
      <div v-else-if="view !== '核对汇总' && lines?.records.length" class="table-scroll"><table>
        <thead><tr><th>往来</th><th>科目</th><th>客商</th><th>币种</th><th>上年单据</th><th>本年单据</th><th>原始日期</th><th>金额</th></tr></thead>
        <tbody><tr v-for="row in lines.records" :key="[row.previousLine, row.openingLine].join('/')">
          <td>{{ row.kind }}<span v-if="row.reverse"> · 反向</span></td><td>{{ row.account }}</td><td>{{ row.name }} · {{ row.code }}</td><td>{{ row.currency }}</td>
          <td>{{ row.previousNumber ? row.previousNumber + ' · 行 ' + row.previousLine : '—' }}</td>
          <td>{{ row.openingNumber ? row.openingNumber + ' · 行 ' + row.openingLine : '—' }}</td>
          <td>{{ row.originalDate || '待核日期' }}</td><td>{{ row.amount }}</td>
        </tr></tbody>
      </table></div>
      <p v-else-if="page && !busy" class="carryover-note">当前类别没有记录。</p>
      <footer v-if="page && (offset || page.hasMore)" class="carryover-toolbar">
        <button class="button" type="button" :disabled="controlsBusy || offset === 0" @click="pageBy(-1)">上一页</button>
        <button class="button" type="button" :disabled="controlsBusy || !page.hasMore" @click="pageBy(1)">下一页</button>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.carryover-panel { min-width: 0; }
.carryover-header { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; padding: 12px 18px; }
.carryover-header p { margin-top: 4px; color: var(--muted); font-size: 12px; }
.carryover-toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; padding: 8px 18px; }
.carryover-note { margin: 0; padding: 8px 18px; color: var(--muted); font-size: 12px; overflow-wrap: anywhere; }
.carryover-error { color: #a12d32; }
.carryover-difference, .carryover-choice { color: var(--text-secondary); font-size: 12px; }
.carryover-choice { display: flex; gap: 5px; align-items: center; }
.carryover-choice input { accent-color: var(--accent); }
</style>

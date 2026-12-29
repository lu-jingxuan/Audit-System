<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { CloudDownload, ClipboardCheck, Database } from '../../icons/keyline'
import WorkbenchTabs from '../../components/WorkbenchTabs.vue'
import VoucherCSVCheck from './VoucherCSVCheck.vue'
import BalanceImport from './BalanceImport.vue'
import type { VoucherBatch, VoucherCheckPage } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number }>()
const emit = defineEmits<{ openBatch: [id: number]; openBalances: [id: number] }>()
const tabs = [
  { id: 'sources', label: '数据源及账套', icon: Database },
  { id: 'balances', label: '科目余额导入', icon: Database },
  { id: 'batches', label: '批量取数任务', icon: CloudDownload },
  { id: 'checks', label: '数据完整性检查', icon: ClipboardCheck },
] as const
const tab = ref<typeof tabs[number]['id']>('sources')
const batches = ref<VoucherBatch[]>([])
const checks = ref<VoucherCheckPage>({ records: [], hasMore: false })
const activeCheck = ref<number>()
const offset = ref(0)
const loadingBatches = ref(false)
const loadingChecks = ref(false)
const batchError = ref('')
const checkError = ref('')
const selectedCheck = computed(() => checks.value.records.find(record => record.id === activeCheck.value))

function localTime(value: string) {
  return new Date(value).toLocaleString('zh-CN')
}

async function loadBatches() {
  if (loadingBatches.value) return
  loadingBatches.value = true
  batchError.value = ''
  try {
    const { ListVoucherBatches } = await import('../../../bindings/audit-system/backend/app/workbench')
    batches.value = await ListVoucherBatches(props.projectId)
  } catch (error) {
    console.error('Cannot load intake batches', error)
    batchError.value = '入库批次读取失败，请重试。'
  } finally {
    loadingBatches.value = false
  }
}

async function loadChecks(start = 0) {
  if (loadingChecks.value) return
  loadingChecks.value = true
  checkError.value = ''
  try {
    const { ListVoucherChecks } = await import('../../../bindings/audit-system/backend/app/workbench')
    checks.value = await ListVoucherChecks(props.projectId, start)
    offset.value = start
    activeCheck.value = checks.value.records[0]?.id
  } catch (error) {
    console.error('Cannot load voucher checks', error)
    checkError.value = '校验记录读取失败，请重试。'
  } finally {
    loadingChecks.value = false
  }
}

watch(tab, value => {
  if (value === 'batches') void loadBatches()
  if (value === 'checks') void loadChecks()
})
</script>

<template>
  <div class="org-workbench intake-workbench">
    <WorkbenchTabs class="org-toolbar" :active="tab" aria-label="集团取数功能">
      <button v-for="item in tabs" :key="item.id" type="button" class="org-tab" :aria-pressed="tab === item.id" @click="tab = item.id">
        <component :is="item.icon" :size="15" />{{ item.label }}
      </button>
    </WorkbenchTabs>
    <BalanceImport v-show="tab === 'balances'" :project-id="projectId" @open-balances="emit('openBalances', $event)" />
    <VoucherCSVCheck v-show="tab === 'sources'" :project-id="projectId" @open-batch="emit('openBatch', $event)" />

    <section v-if="tab === 'batches'" class="org-list" aria-label="批量取数任务">
      <header class="org-list-heading"><div><h2>批量取数任务</h2><p>查看已确认入库的文件批次。</p></div></header>
      <p v-if="loadingBatches" class="intake-note" role="status">正在加载批次…</p>
      <div v-else-if="batchError" class="intake-note"><p role="alert">{{ batchError }}</p><button type="button" class="button" @click="loadBatches">重试</button></div>
      <p v-else-if="!batches.length" class="org-empty">还没有已入库的批次。</p>
      <div v-else class="org-table-scroll">
        <table class="org-table">
          <thead><tr><th scope="col">批次</th><th scope="col">文件</th><th scope="col">单位与账簿</th><th scope="col">分录数</th><th scope="col">状态</th><th scope="col">导入时间</th><th scope="col">操作</th></tr></thead>
          <tbody><tr v-for="batch in batches" :key="batch.id">
            <td>#{{ batch.id }}</td><td class="intake-wrap">{{ batch.fileName }}</td>
            <td>{{ batch.unitName }} · {{ batch.ledgerCode }}</td><td>{{ batch.rows }}</td>
            <td><span class="org-status positive">已入库</span></td><td>{{ localTime(batch.approvedAt) }}</td>
            <td><button type="button" class="button" @click="emit('openBatch', batch.id)">查看入库批次</button></td>
          </tr></tbody>
        </table>
      </div>
    </section>

    <section v-if="tab === 'checks'" class="org-list" aria-label="数据完整性检查">
      <header class="org-list-heading"><div><h2>数据完整性检查</h2><p>按文件回查凭证校验结果。</p></div></header>
      <p v-if="loadingChecks" class="intake-note" role="status">正在加载校验结果…</p>
      <div v-else-if="checkError" class="intake-note"><p role="alert">{{ checkError }}</p><button type="button" class="button" @click="loadChecks(offset)">重试</button></div>
      <p v-else-if="!checks.records.length" class="org-empty">还没有可回查的校验记录。</p>
      <template v-else>
        <div class="org-table-scroll">
          <table class="org-table">
            <thead><tr><th scope="col">文件</th><th scope="col">单位与账簿</th><th scope="col">校验时间</th><th scope="col">结果</th><th scope="col">通过</th><th scope="col">异常</th><th scope="col">待分配</th></tr></thead>
            <tbody><tr v-for="record in checks.records" :key="record.id" :class="{ chosen: record.id === activeCheck }">
              <td><button type="button" class="org-entity-button" :aria-pressed="record.id === activeCheck" @click="activeCheck = record.id">{{ record.fileName }}</button></td>
              <td>{{ record.unitName }} · {{ record.ledgerCode }}</td><td>{{ localTime(record.checkedAt) }}</td>
              <td><span class="org-status" :class="record.problem || record.report.failedRows ? 'waiting' : 'positive'">{{ record.problem ? '检查未完成' : record.report.failedRows ? '有异常' : '通过' }}</span></td>
              <td>{{ record.report.passedRows }}</td><td>{{ record.report.failedRows }}</td><td>{{ record.report.unassignedRows }}</td>
            </tr></tbody>
          </table>
        </div>
        <footer class="intake-note intake-paging">
          <span>第 {{ offset / 20 + 1 }} 页</span>
          <button type="button" class="button" :disabled="offset === 0" @click="loadChecks(offset - 20)">上一页</button>
          <button type="button" class="button" :disabled="!checks.hasMore" @click="loadChecks(offset + 20)">下一页</button>
        </footer>
        <div v-if="selectedCheck" class="intake-detail">
          <header><h3>校验详情</h3><p>{{ selectedCheck.fileName }} · {{ selectedCheck.sourceRef }}</p></header>
          <p v-if="selectedCheck.problem" class="intake-note" role="status">{{ selectedCheck.problem }}</p>
          <template v-else>
            <p class="intake-note">借方合计 {{ selectedCheck.report.debitTotal }} · 贷方合计 {{ selectedCheck.report.creditTotal }}</p>
            <p v-if="selectedCheck.report.duplicateFile" class="intake-note">本文件此前已校验。</p>
            <div v-if="selectedCheck.report.issues.length" class="table-scroll">
              <table class="org-table">
                <thead><tr><th scope="col">文件行号</th><th scope="col">凭证编号</th><th scope="col">原因</th></tr></thead>
                <tbody><tr v-for="(issue, index) in selectedCheck.report.issues" :key="index">
                  <td>{{ issue.line }}</td><td>{{ issue.voucher || '—' }}</td><td class="intake-wrap">{{ issue.reason }}</td>
                </tr></tbody>
              </table>
            </div>
            <p v-if="selectedCheck.report.omittedIssues" class="intake-note">另有 {{ selectedCheck.report.omittedIssues }} 条核对提示，当前展示前 200 条。</p>
          </template>
        </div>
      </template>
    </section>
  </div>
</template>

<style scoped>
.intake-note { padding: 9px 16px; font-size: 12px; color: var(--muted); }
.intake-paging { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; }
.intake-wrap { white-space: normal; overflow-wrap: anywhere; }
.intake-detail { border-top: 1px solid var(--line); }
.intake-detail header { padding: 10px 16px 0; }
.intake-detail header p { margin-top: 3px; font-size: 12px; color: var(--muted); }
</style>

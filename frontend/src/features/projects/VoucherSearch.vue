<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import AppSelect from '../../components/AppSelect.vue'
import VoucherDetailDialog from './VoucherDetailDialog.vue'
import type { Unit } from '../../../bindings/audit-system/backend/internal/organization/models'
import type { VoucherFilter, VoucherMatch, VoucherSearchResult } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; voucherRevision?: number }>()
function emptyFilter(): VoucherFilter {
  return { unitId: 0, ledgerCode: '', startDate: '', endDate: '', accountCode: '', voucherNo: '', summary: '', amountFrom: '', amountTo: '' }
}
const draft = ref<VoucherFilter>(emptyFilter())
const applied = ref<VoucherFilter>()
const units = ref<Unit[]>([])
const result = ref<VoucherSearchResult>()
const offset = ref(0)
const searching = ref(false)
const unitsError = ref(false)
const errorMessage = ref('')
const detailDialog = ref<InstanceType<typeof VoucherDetailDialog>>()
const unitOptions = computed(() => [
  { value: 0, label: '全部单位' },
  ...units.value.map(unit => ({ value: unit.id, label: unit.name + ' · ' + unit.code })),
])

async function loadUnits() {
  unitsError.value = false
  try {
    const { ListOrganizationUnits } = await import('../../../bindings/audit-system/backend/app/workbench')
    units.value = await ListOrganizationUnits(props.projectId)
  } catch (error) {
    console.error('Cannot load voucher search units', error)
    unitsError.value = true
  }
}

watch(() => props.voucherRevision, () => {
  result.value = undefined
  offset.value = 0
  errorMessage.value = ''
})

async function run(start: number) {
  if (searching.value || !applied.value) return
  const revision = props.voucherRevision
  searching.value = true
  errorMessage.value = ''
  try {
    const { SearchVouchers } = await import('../../../bindings/audit-system/backend/app/workbench')
    const next = await SearchVouchers(props.projectId, applied.value, start)
    if (revision !== props.voucherRevision) return
    result.value = next
    offset.value = start
  } catch (error) {
    if (revision !== props.voucherRevision) return
    const message = error instanceof Error ? error.message : String(error)
    errorMessage.value = /[\u4e00-\u9fff]/.test(message) ? message : '凭证查询失败，请重试。'
  } finally {
    searching.value = false
  }
}

function submit() {
  if (searching.value) return
  applied.value = { ...draft.value }
  result.value = undefined
  offset.value = 0
  void run(0)
}
function clear() {
  draft.value = emptyFilter()
  submit()
}
function openVoucher(row: VoucherMatch, event: MouseEvent) {
  void detailDialog.value?.open(row, row, event)
}
onMounted(loadUnits)
</script>

<template>
  <section class="panel voucher-search-panel">
    <header><h2>凭证组合筛选</h2><p>查询已入库的凭证分录。</p></header>
    <form class="voucher-search-form" @submit.prevent="submit">
      <div class="voucher-search-field"><span>单位</span><AppSelect v-model="draft.unitId" label="筛选单位" :options="unitOptions" :disabled="searching || unitsError" full-width /></div>
      <label>账簿<input v-model.trim="draft.ledgerCode" :disabled="searching"></label>
      <label>开始日期<input v-model="draft.startDate" type="date" :disabled="searching"></label>
      <label>结束日期<input v-model="draft.endDate" type="date" :min="draft.startDate || undefined" :disabled="searching"></label>
      <label>科目编码<input v-model.trim="draft.accountCode" :disabled="searching"></label>
      <label>凭证号<input v-model.trim="draft.voucherNo" :disabled="searching"></label>
      <label>摘要<input v-model.trim="draft.summary" :disabled="searching"></label>
      <label>最低金额<input v-model.trim="draft.amountFrom" inputmode="decimal" :disabled="searching"></label>
      <label>最高金额<input v-model.trim="draft.amountTo" inputmode="decimal" :disabled="searching"></label>
      <div class="voucher-search-buttons">
        <button type="button" class="button" :disabled="searching" @click="clear">清空</button>
        <button type="submit" class="button strong" :disabled="searching">{{ searching ? '正在查询…' : '查询凭证' }}</button>
      </div>
      <p class="voucher-search-hint">金额以分录借贷金额绝对值中的较大者为准。</p>
    </form>
    <div v-if="unitsError" class="voucher-search-messages"><span role="alert">单位列表读取失败。</span><button type="button" class="button" @click="loadUnits">重试单位列表</button></div>
    <p v-if="errorMessage" role="alert" class="voucher-search-messages voucher-search-error">{{ errorMessage }}</p>
    <template v-if="result">
      <p class="voucher-search-messages" role="status">共命中 {{ result.total }} 条分录。</p>
      <template v-if="result.total">
        <div class="table-scroll voucher-search-summary" aria-label="全部命中分录的合计">
          <table>
            <caption>全部命中分录按单位、账簿、口径及层级合计，金额沿用导入原值。</caption>
            <thead><tr><th scope="col">单位</th><th scope="col">账簿口径</th><th scope="col">条数</th><th scope="col">借方合计</th><th scope="col">贷方合计</th></tr></thead>
            <tbody>
              <tr v-for="(item, index) in result.summary" :key="index">
                <td>{{ item.unitName }}</td><td>{{ item.ledgerCode }} · {{ item.basis }} · {{ item.layer }}</td>
                <td>{{ item.rows }}</td><td>{{ item.debitTotal }}</td><td>{{ item.creditTotal }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="table-scroll" aria-label="凭证查询明细">
          <table>
            <thead><tr><th scope="col">单位</th><th scope="col">账簿</th><th scope="col">日期</th><th scope="col">凭证号</th><th scope="col">科目</th><th scope="col">摘要</th><th scope="col">借方</th><th scope="col">贷方</th></tr></thead>
            <tbody>
              <tr v-for="row in result.rows" :key="row.batchId + '-' + row.fileLine">
                <td>{{ row.unitName }}</td><td>{{ row.ledgerCode }}</td><td>{{ row.voucherDate }}</td>
                <td><button type="button" :disabled="searching" :aria-label="'查看整张凭证 ' + row.voucherNo + ' · ' + row.unitName + ' · 行 ' + row.fileLine" class="voucher-search-link" @click="openVoucher(row, $event)">{{ row.voucherNo }}</button></td>
                <td>{{ row.accountCode }}</td><td class="voucher-search-text">{{ row.summary || '—' }}</td><td>{{ row.debit }}</td><td>{{ row.credit }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <footer class="voucher-search-messages voucher-search-buttons">
          <span>{{ offset + 1 }}–{{ offset + result.rows.length }} / {{ result.total }} 条</span>
          <button type="button" class="button" :disabled="offset === 0 || searching" @click="run(offset - 100)">上一页</button>
          <button type="button" class="button" :disabled="offset + 100 >= result.total || searching" @click="run(offset + 100)">下一页</button>
        </footer>
      </template>
    </template>
    <VoucherDetailDialog ref="detailDialog" :project-id="projectId" />
  </section>
</template>

<style scoped>
.voucher-search-panel > header, .voucher-search-form, .voucher-search-messages { padding: 9px 15px; }
.voucher-search-panel > header p, .voucher-search-messages, .voucher-search-hint { color: var(--muted); font-size: 12px; }
.voucher-search-form { display: grid; grid-template-columns: repeat(auto-fit, minmax(135px, 1fr)); gap: 8px 10px; }
.voucher-search-form label, .voucher-search-field { display: grid; gap: 4px; min-width: 0; color: var(--text-secondary); font-size: 12px; }
.voucher-search-form input { min-width: 0; width: 100%; min-height: 31px; box-sizing: border-box; padding: 5px 7px; border: 1px solid var(--line); border-radius: 6px; color: var(--text); background: var(--surface); font: inherit; }
.voucher-search-buttons { display: flex; flex-wrap: wrap; align-items: center; align-self: end; gap: 7px; }
.voucher-search-hint { grid-column: 1 / -1; }
.voucher-search-error { color: #a12d32; }
.voucher-search-summary { margin: 0 15px 9px; border: 1px solid var(--line); border-radius: 6px; }
.voucher-search-summary caption { padding: 6px 10px; color: var(--muted); font-size: 12px; text-align: left; white-space: normal; }
.voucher-search-link { padding: 0; border: 0; background: transparent; color: var(--accent); font: inherit; }
.voucher-search-link:hover { text-decoration: underline; }
.voucher-search-text { white-space: normal; overflow-wrap: anywhere; }
</style>

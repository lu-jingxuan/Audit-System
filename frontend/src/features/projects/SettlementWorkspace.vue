<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue'
import AppSelect from '../../components/AppSelect.vue'
import SettlementImport from './SettlementImport.vue'
import type { SettlementAllocation, SettlementHistory, SettlementPage, SettlementScope } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number }>()
const scopes = ref<SettlementScope[]>([])
const scopeId = ref(0)
const paymentId = ref(0)
const payments = ref<SettlementPage>()
const documents = ref<SettlementPage>()
const history = ref<SettlementHistory>()
const paymentOffset = ref(0)
const documentOffset = ref(0)
const historyOffset = ref(0)
const draft = ref<Record<number, string>>({})
const note = ref('')
const importing = ref(false)
const busy = ref(false)
const notice = ref('')
const error = ref('')
const allocationError = ref('')
const importer = ref<InstanceType<typeof SettlementImport>>()
const controlsBusy = computed(() => busy.value || Boolean(importer.value?.busy))
const reverseDialog = ref<HTMLDialogElement>()
const reverseTitle = useId()
const reverseTarget = ref<SettlementAllocation>()
const reverseReason = ref('')
const reverseError = ref('')
const pageSize = 100

const options = computed(() => scopes.value.map(scope => ({
  value: scope.id,
  label: scope.unitName + ' · ' + scope.ledger + ' · ' + scope.basis + ' · ' + scope.layer + ' (' + scope.startDate + ' 至 ' + scope.endDate + ')',
})))
const selected = computed(() => payments.value?.records.find(payment => payment.id === paymentId.value))
const entries = computed(() => Object.entries(draft.value).filter(([, amount]) => amount.trim())
  .map(([id, amount]) => ({ documentId: Number(id), amount: amount.trim() })))
const hasDraft = computed(() => entries.value.length > 0 || Boolean(note.value.trim()))

function message(failure: unknown) {
  const text = failure instanceof Error ? failure.message : String(failure)
  return /[\u4e00-\u9fff]/.test(text) ? text : '核销操作失败，请重试。'
}

async function run(task: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await task()
  } catch (failure) {
    error.value = message(failure)
  } finally {
    busy.value = false
  }
}

async function hydrate() {
  if (!scopeId.value) return
  const { ListSettlementItems, ListSettlementHistory } = await import('../../../bindings/audit-system/backend/app/workbench')
  const [paymentPage, documentPage, log] = await Promise.all([
    ListSettlementItems(props.projectId, scopeId.value, '收付款', 0, paymentOffset.value),
    ListSettlementItems(props.projectId, scopeId.value, '单据', paymentId.value, documentOffset.value),
    paymentId.value ? ListSettlementHistory(props.projectId, paymentId.value, historyOffset.value) : undefined,
  ])
  payments.value = paymentPage
  documents.value = documentPage
  history.value = log
}

function resetSelection(id: number) {
  scopeId.value = id
  paymentId.value = 0
  paymentOffset.value = 0
  documentOffset.value = 0
  historyOffset.value = 0
  payments.value = undefined
  documents.value = undefined
  history.value = undefined
}

function loadScopes(preferred = 0) {
  return run(async () => {
    const { ListSettlementScopes } = await import('../../../bindings/audit-system/backend/app/workbench')
    scopes.value = await ListSettlementScopes(props.projectId)
    resetSelection(scopes.value.find(scope => scope.id === (preferred || scopeId.value))?.id ?? scopes.value[0]?.id ?? 0)
    if (!scopeId.value) importing.value = true
    await hydrate()
  })
}

function refresh() {
  if (scopeId.value) return run(hydrate)
  return loadScopes()
}

function chooseScope(id: number) {
  return run(async () => {
    notice.value = ''
    resetSelection(id)
    await hydrate()
  })
}

function choosePayment(id: number) {
  return run(async () => {
    paymentId.value = id
    documentOffset.value = 0
    historyOffset.value = 0
    documents.value = undefined
    history.value = undefined
    notice.value = ''
    await hydrate()
  })
}

function pagePayments(offset: number) {
  return run(async () => {
    paymentOffset.value = offset
    paymentId.value = 0
    documentOffset.value = 0
    historyOffset.value = 0
    await hydrate()
  })
}

function pageDocuments(offset: number) {
  return run(async () => {
    documentOffset.value = offset
    await hydrate()
  })
}

function pageHistory(offset: number) {
  return run(async () => {
    historyOffset.value = offset
    await hydrate()
  })
}

function clearDraft() {
  draft.value = {}
  note.value = ''
  error.value = ''
  allocationError.value = ''
}

function saveAllocation() {
  if (!paymentId.value || !entries.value.length) return
  return run(async () => {
    notice.value = ''
    allocationError.value = ''
    try {
      const { AllocateSettlement } = await import('../../../bindings/audit-system/backend/app/workbench')
      await AllocateSettlement(props.projectId, paymentId.value, entries.value, note.value)
    } catch (failure) {
      allocationError.value = message(failure)
      return
    }
    clearDraft()
    historyOffset.value = 0
    notice.value = '核销已登记，款项和单据余额已更新。'
    await hydrate()
  })
}

function requestReverse(record: SettlementAllocation) {
  reverseTarget.value = record
  reverseReason.value = ''
  reverseError.value = ''
  reverseDialog.value?.showModal()
}

async function reverse() {
  const target = reverseTarget.value
  if (!target || !reverseReason.value.trim()) return
  await run(async () => {
    reverseError.value = ''
    notice.value = ''
    try {
      const { ReverseSettlement } = await import('../../../bindings/audit-system/backend/app/workbench')
      await ReverseSettlement(props.projectId, target.id, reverseReason.value)
    } catch (failure) {
      reverseError.value = message(failure)
      return
    }
    reverseDialog.value?.close()
    notice.value = '核销已冲回，款项和单据余额已恢复。'
    await hydrate()
  })
}

async function imported(id: number) {
  importing.value = false
  await loadScopes(id)
}

onMounted(() => loadScopes())
</script>

<template>
  <div class="org-workbench">
    <section class="panel settlement-panel" aria-label="逐笔核销">
      <header class="settlement-header">
        <div><h2>逐笔核销</h2><p>选中收付款，把金额分配到对应单据。</p></div>
        <button class="button" type="button" :disabled="controlsBusy || hasDraft" :aria-expanded="importing" @click="importing = !importing">{{ importing ? '收起导入' : '导入核销资料' }}</button>
      </header>
      <SettlementImport v-show="importing" ref="importer" :project-id="projectId" @saved="imported" />
      <div v-if="scopes.length" class="settlement-toolbar">
        <AppSelect :model-value="scopeId" label="核销账套期间" :options="options" :disabled="controlsBusy || hasDraft" @update:model-value="chooseScope" />
      </div>
      <p v-if="notice" class="settlement-note" role="status">{{ notice }}</p>
      <p v-if="error" class="settlement-note settlement-error" role="alert">{{ error }} <button class="button" type="button" :disabled="controlsBusy" @click="refresh">刷新资料</button></p>
      <p v-if="busy" class="settlement-note" role="status">正在处理核销资料…</p>
      <p v-else-if="!scopeId && !error" class="settlement-note">请先导入未结单据和收付款明细。</p>
    </section>

    <section v-if="payments" class="panel settlement-panel" aria-label="收付款">
      <header class="settlement-header">
        <h3>收付款</h3>
        <button v-if="selected" type="button" class="button" :disabled="controlsBusy || hasDraft" @click="choosePayment(0)">查看全部单据</button>
      </header>
      <div v-if="payments.records.length" class="table-scroll"><table>
        <thead><tr><th>流水号</th><th>日期</th><th>方向</th><th>客商</th><th>科目</th><th>币种</th><th>原可分配金额</th><th>剩余可分配</th><th>操作</th></tr></thead>
        <tbody><tr v-for="row in payments.records" :key="row.id" :class="{ 'settlement-selected': row.id === paymentId }">
          <td :title="row.fileName + ' · 第 ' + row.fileLine + ' 行'">{{ row.number }}</td><td>{{ row.date }}</td><td>{{ row.kind === '应收' ? '收款' : '付款' }}</td>
          <td>{{ row.partyName }} · {{ row.partyCode }}</td><td>{{ row.account }}</td><td>{{ row.currency }}</td><td>{{ row.amount }}</td><td>{{ row.available }}</td>
          <td><button type="button" class="button" :aria-pressed="row.id === paymentId" :disabled="controlsBusy || hasDraft" @click="choosePayment(row.id)">{{ row.id === paymentId ? '当前款项' : '选择款项' }}</button></td>
        </tr></tbody>
      </table></div>
      <p v-else class="settlement-note">该账套期间暂无收付款记录。</p>
      <footer v-if="paymentOffset || payments.hasMore" class="settlement-toolbar">
        <button class="button" type="button" :disabled="controlsBusy || hasDraft || paymentOffset === 0" @click="pagePayments(paymentOffset - pageSize)">上一页</button>
        <button class="button" type="button" :disabled="controlsBusy || hasDraft || !payments.hasMore" @click="pagePayments(paymentOffset + pageSize)">下一页</button>
      </footer>
    </section>

    <section v-if="documents" class="panel settlement-panel" aria-label="单据余额">
      <header class="settlement-header">
        <div><h3>单据余额</h3><p v-if="selected">{{ selected.number }} · 剩余可分配 {{ selected.available }} {{ selected.currency }}</p></div>
      </header>
      <form @submit.prevent="saveAllocation">
        <div v-if="documents.records.length" class="table-scroll"><table>
          <thead><tr><th>单据编号</th><th>日期</th><th>往来</th><th>客商</th><th>科目</th><th>币种</th><th>原未清额</th><th>剩余未清额</th><th v-if="selected">本次分配</th></tr></thead>
          <tbody><tr v-for="row in documents.records" :key="row.id">
            <td :title="row.fileName + ' · 第 ' + row.fileLine + ' 行'">{{ row.number }}</td><td>{{ row.date }}</td><td>{{ row.kind }}</td>
            <td>{{ row.partyName }} · {{ row.partyCode }}</td><td>{{ row.account }}</td><td>{{ row.currency }}</td><td>{{ row.amount }}</td><td>{{ row.available }}</td>
            <td v-if="selected"><input v-model="draft[row.id]" inputmode="decimal" placeholder="0.00" :aria-label="'分配金额 ' + row.number + ' ' + row.date" :disabled="controlsBusy || row.available === '0.00' || selected.available === '0.00'"></td>
          </tr></tbody>
        </table></div>
        <p v-else class="settlement-note">{{ selected ? '该款项没有符合条件的单据。' : '该账套期间暂无单据。' }}</p>
        <div v-if="documentOffset || documents.hasMore" class="settlement-toolbar">
          <button class="button" type="button" :disabled="controlsBusy || documentOffset === 0" @click="pageDocuments(documentOffset - pageSize)">上一页</button>
          <button class="button" type="button" :disabled="controlsBusy || !documents.hasMore" @click="pageDocuments(documentOffset + pageSize)">下一页</button>
        </div>
        <div v-if="selected && documents.records.length" class="settlement-toolbar">
          <label class="settlement-inline-field">核销备注<input v-model="note" :disabled="controlsBusy"></label>
          <button class="button strong" type="submit" :disabled="controlsBusy || entries.length === 0">登记核销<span v-if="entries.length">（{{ entries.length }} 张）</span></button>
          <button v-if="hasDraft" class="button" type="button" :disabled="controlsBusy" @click="clearDraft">清空分配</button>
        </div>
        <p v-if="allocationError" class="settlement-note settlement-error" role="alert">{{ allocationError }}</p>
      </form>
    </section>

    <section v-if="selected && history" class="panel settlement-panel" aria-label="核销记录">
      <header class="settlement-header"><h3>核销记录 · {{ selected.number }}</h3></header>
      <div v-if="history.records.length" class="table-scroll"><table>
        <thead><tr><th>单据</th><th>分配金额</th><th>登记时间</th><th>核销备注</th><th>状态</th><th>操作</th></tr></thead>
        <tbody><tr v-for="record in history.records" :key="record.id">
          <td>{{ record.documentNumber }} · {{ record.documentDate }}</td><td>{{ record.amount }} {{ selected.currency }}</td>
          <td>{{ new Date(record.createdAt).toLocaleString('zh-CN') }}</td><td>{{ record.note || '—' }}</td>
          <td>{{ record.reversedAt ? '已冲回 · ' + record.reversalReason : '已核销' }}</td>
          <td><button v-if="!record.reversedAt" class="button" type="button" :disabled="controlsBusy || hasDraft" @click="requestReverse(record)">冲回</button></td>
        </tr></tbody>
      </table></div>
      <p v-else class="settlement-note">这笔款项暂无核销记录。</p>
      <footer v-if="historyOffset || history.hasMore" class="settlement-toolbar">
        <button class="button" type="button" :disabled="controlsBusy || historyOffset === 0" @click="pageHistory(historyOffset - pageSize)">上一页</button>
        <button class="button" type="button" :disabled="controlsBusy || !history.hasMore" @click="pageHistory(historyOffset + pageSize)">下一页</button>
      </footer>
    </section>

    <dialog ref="reverseDialog" class="settlement-dialog" :aria-labelledby="reverseTitle" @cancel="busy && $event.preventDefault()" @keydown.esc.stop>
      <form @submit.prevent="reverse">
        <h3 :id="reverseTitle">冲回核销</h3>
        <p v-if="reverseTarget">{{ reverseTarget.documentNumber }} · {{ reverseTarget.amount }} {{ selected?.currency }}</p>
        <label>冲回原因<input v-model="reverseReason" :disabled="controlsBusy" required autofocus></label>
        <p v-if="reverseError" class="settlement-error" role="alert">{{ reverseError }}</p>
        <div class="settlement-dialog-actions">
          <button class="button" type="button" :disabled="controlsBusy" @click="reverseDialog?.close()">取消</button>
          <button class="button strong" type="submit" :disabled="controlsBusy || !reverseReason.trim()">确认冲回</button>
        </div>
      </form>
    </dialog>
  </div>
</template>

<style scoped>
.settlement-panel { min-width: 0; }
.settlement-header { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; padding: 12px 18px; }
.settlement-header p { margin-top: 4px; color: var(--muted); font-size: 12px; }
.settlement-toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; padding: 8px 18px; }
.settlement-note { margin: 0; padding: 8px 18px; color: var(--muted); font-size: 12px; }
.settlement-error { color: #a12d32; }
.settlement-selected { background: var(--accent-soft); }
.settlement-inline-field { display: flex; align-items: center; gap: 6px; color: var(--text-secondary); font-size: 12px; }
.settlement-panel input, .settlement-dialog input { box-sizing: border-box; min-width: 0; min-height: 30px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.settlement-panel td input { width: 105px; }
.settlement-dialog { width: min(400px, calc(100vw - 32px)); padding: 0; border: 1px solid var(--line); border-radius: 9px; background: var(--surface); color: var(--text); box-shadow: 0 10px 32px #18263735; }
.settlement-dialog::backdrop { background: #18263755; }
.settlement-dialog form { display: grid; gap: 9px; padding: 16px; }
.settlement-dialog label { display: grid; gap: 5px; font-size: 12px; }
.settlement-dialog-actions { display: flex; justify-content: flex-end; gap: 7px; }
</style>

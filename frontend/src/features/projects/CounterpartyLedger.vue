<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue'
import { Close } from '../../icons/keyline'
import AppSelect from '../../components/AppSelect.vue'
import CounterpartyImport from './CounterpartyImport.vue'
import type { CounterpartyBatch, CounterpartyLinePage, CounterpartyPage, CounterpartySummary } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number }>()
const batches = ref<CounterpartyBatch[]>([])
const batchId = ref(0)
const kind = ref('')
const flag = ref('')
const summary = ref<CounterpartyPage>()
const offset = ref(0)
const loading = ref(false)
const error = ref('')
const importing = ref(false)
const detailDialog = ref<HTMLDialogElement>()
const detailTitleId = useId()
const detail = ref<{ group: CounterpartySummary; source: CounterpartyBatch }>()
const detailPage = ref<CounterpartyLinePage>()
const detailOffset = ref(0)
const detailLoading = ref(false)
const detailError = ref('')
const pageSize = 100
let detailRequest = 0

const kinds = [{ value: '', label: '全部往来' }, { value: '应收', label: '应收' }, { value: '应付', label: '应付' }]
const flags = [{ value: '', label: '全部状态' }, { value: 'reverse', label: '反向余额' }, { value: 'name', label: '同名异码' }]
const selected = computed(() => batches.value.find(batch => batch.id === batchId.value))
const options = computed(() => batches.value.map(batch => ({
  value: batch.id, label: '#' + batch.id + ' · ' + batch.unitName + ' · ' + batch.fileName,
})))

async function loadBatches(preferred = 0) {
  loading.value = true
  error.value = ''
  try {
    const { ListCounterpartyBatches } = await import('../../../bindings/audit-system/backend/app/workbench')
    batches.value = await ListCounterpartyBatches(props.projectId)
    batchId.value = batches.value.find(batch => batch.id === (preferred || batchId.value))?.id ?? batches.value[0]?.id ?? 0
    if (!batchId.value) importing.value = true
  } catch (failure) {
    displayError(failure)
  } finally {
    loading.value = false
  }
  if (!error.value && batchId.value) await resetPage()
}

function displayError(failure: unknown) {
  const message = failure instanceof Error ? failure.message : String(failure)
  error.value = /[\u4e00-\u9fff]/.test(message) ? message : '往来明细读取失败，请重试。'
}

async function load(offsetToRead: number) {
  if (!batchId.value || loading.value) return
  loading.value = true
  error.value = ''
  try {
    const { ListCounterpartySummary } = await import('../../../bindings/audit-system/backend/app/workbench')
    summary.value = await ListCounterpartySummary(props.projectId, batchId.value, kind.value, flag.value, offsetToRead)
    offset.value = offsetToRead
  } catch (failure) {
    displayError(failure)
  } finally {
    loading.value = false
  }
}

function resetPage() {
  summary.value = undefined
  offset.value = 0
  return load(0)
}

async function imported(id: number) {
  importing.value = false
  kind.value = ''
  flag.value = ''
  await loadBatches(id)
}

function openDetail(group: CounterpartySummary) {
  if (!selected.value || detailDialog.value?.open) return
  detail.value = { group, source: selected.value }
  detailPage.value = undefined
  detailOffset.value = 0
  detailDialog.value?.showModal()
  void loadDetail(0)
}

async function loadDetail(offsetToRead: number) {
  const current = detail.value
  if (!current) return
  const request = ++detailRequest
  detailLoading.value = true
  detailError.value = ''
  try {
    const { ListCounterpartySource } = await import('../../../bindings/audit-system/backend/app/workbench')
    const result = await ListCounterpartySource(props.projectId, current.source.id, current.group.id, offsetToRead)
    if (request !== detailRequest) return
    detailPage.value = result
    detailOffset.value = offsetToRead
  } catch {
    if (request === detailRequest) detailError.value = '来源明细读取失败，请重试。'
  } finally {
    if (request === detailRequest) detailLoading.value = false
  }
}

onMounted(() => loadBatches())
</script>

<template>
  <div class="org-workbench">
    <section class="panel counterparty-panel" aria-label="往来明细">
      <header class="counterparty-header">
        <div><h2>往来明细</h2><p>应收与应付分别汇总，金额按原币列示。</p></div>
        <button type="button" class="button" :aria-expanded="importing" @click="importing = !importing">{{ importing ? '收起导入' : '导入往来明细' }}</button>
      </header>
      <CounterpartyImport v-show="importing" :project-id="projectId" @saved="imported" />

      <div v-if="batches.length" class="counterparty-toolbar">
        <AppSelect v-model="batchId" label="往来批次" :options="options" :disabled="loading" @update:model-value="resetPage" />
        <AppSelect v-model="kind" label="往来类型" :options="kinds" :disabled="loading" @update:model-value="resetPage" />
        <AppSelect v-model="flag" label="往来提示筛选" :options="flags" :disabled="loading" @update:model-value="resetPage" />
      </div>
      <p v-if="error" class="counterparty-note counterparty-error" role="alert">{{ error }} <button type="button" class="button" @click="loadBatches()">重新加载</button></p>
      <p v-else-if="loading" class="counterparty-note" role="status">正在读取往来明细…</p>
      <p v-else-if="!selected" class="counterparty-note">还没有已导入的往来明细。</p>
      <template v-if="selected">
        <p class="counterparty-note">{{ selected.unitName }} · {{ selected.ledger }} · {{ selected.basis }} · {{ selected.layer }} · {{ selected.startDate }} 至 {{ selected.endDate }} · {{ selected.rows }} 条来源明细</p>
        <div v-if="summary?.records.length" class="table-scroll">
          <table aria-label="客商往来汇总">
            <thead><tr><th>往来类型</th><th>科目编码</th><th>客商编码</th><th>客商名称</th><th>币种</th><th>期初余额</th><th>本期借方</th><th>本期贷方</th><th>期末余额</th><th>复算净额</th><th>提示</th><th>操作</th></tr></thead>
            <tbody>
              <tr v-for="row in summary.records" :key="row.id">
                <td>{{ row.kind }}</td><td>{{ row.account }}</td><td>{{ row.code }}</td><td>{{ row.name }}</td><td>{{ row.currency }}</td>
                <td class="counterparty-amount">{{ row.opening }}</td><td class="counterparty-amount">{{ row.debit }}</td><td class="counterparty-amount">{{ row.credit }}</td>
                <td class="counterparty-amount">{{ row.closing }}</td><td class="counterparty-amount">{{ row.net }}</td>
                <td><span v-if="row.reverse" class="org-status waiting">反向余额</span> <span v-if="row.sharedName" class="org-status waiting">同名异码</span><span v-if="!row.reverse && !row.sharedName">—</span></td>
                <td><button type="button" class="button" :disabled="loading" :aria-label="'查看来源 ' + row.code + ' ' + row.kind + ' ' + row.account + ' ' + row.currency" @click="openDetail(row)">查看来源</button></td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-else-if="summary" class="counterparty-note">当前筛选下没有记录。</p>
        <footer v-if="summary && (offset || summary.hasMore)" class="counterparty-toolbar">
          <button class="button" type="button" :disabled="loading || offset === 0" @click="load(offset - pageSize)">上一页</button>
          <button class="button" type="button" :disabled="loading || !summary.hasMore" @click="load(offset + pageSize)">下一页</button>
          <span>第 {{ offset + 1 }}–{{ offset + summary.records.length }} 条</span>
        </footer>
        <details class="counterparty-reconciliation">
          <summary>按科目和币种核对列报净额</summary>
          <p class="counterparty-note">余额以应收借方、应付贷方为正。复算净额为期末余额加调整净额、减应收坏账准备。列报净额来自所导入文件。</p>
          <div class="table-scroll">
            <table aria-label="往来列报核对">
              <thead><tr><th>往来类型</th><th>科目编码</th><th>币种</th><th>期末余额</th><th>其中反向余额</th><th>调整净额</th><th>坏账准备</th><th>复算净额</th><th>列报净额</th><th>复算减列报</th></tr></thead>
              <tbody><tr v-for="row in selected.accounts" :key="row.kind + '/' + row.account + '/' + row.currency">
                <td>{{ row.kind }}</td><td>{{ row.account }}</td><td>{{ row.currency }}</td><td>{{ row.closing }}</td><td>{{ row.reverseClosing || '0.00' }}</td><td>{{ row.adjustment }}</td><td>{{ row.kind === '应收' ? row.allowance : '—' }}</td><td>{{ row.net }}</td>
                <td>{{ row.reported || '—' }}</td><td :class="{ 'counterparty-error': row.difference && row.difference !== '0.00' }">{{ row.difference || '待核对' }}</td>
              </tr></tbody>
            </table>
          </div>
        </details>
      </template>
    </section>

    <dialog ref="detailDialog" class="counterparty-dialog" :aria-labelledby="detailTitleId" @close="detailRequest++" @keydown.esc.stop @click.self="detailDialog?.close()">
      <header class="counterparty-header">
        <div><h2 :id="detailTitleId">来源明细 · {{ detail?.group.name }}</h2><p v-if="detail">{{ detail.source.fileName }} · {{ detail.group.kind }} · {{ detail.group.account }} · {{ detail.group.code }} · {{ detail.group.currency }}</p></div>
        <button class="icon-button" type="button" aria-label="关闭来源明细" autofocus @click="detailDialog?.close()"><Close :size="18" /></button>
      </header>
      <p v-if="detailLoading" class="counterparty-note" role="status">正在读取来源明细…</p>
      <p v-else-if="detailError" class="counterparty-note counterparty-error" role="alert">{{ detailError }} <button type="button" class="button" @click="loadDetail(detailOffset)">重试</button></p>
      <template v-else-if="detailPage">
        <div class="table-scroll">
          <table aria-label="往来文件行">
            <thead><tr><th>文件行号</th><th>原客商名称</th><th>期初余额</th><th>本期借方</th><th>本期贷方</th><th>期末余额</th><th>调整净额</th><th>坏账准备</th><th>列报净额</th></tr></thead>
            <tbody><tr v-for="row in detailPage.records" :key="row.fileLine"><td>{{ row.fileLine }}</td><td>{{ row.name }}</td><td>{{ row.opening }}</td><td>{{ row.debit }}</td><td>{{ row.credit }}</td><td>{{ row.closing }}</td><td>{{ row.adjustment }}</td><td>{{ row.allowance }}</td><td>{{ row.reported || '—' }}</td></tr></tbody>
          </table>
        </div>
        <footer v-if="detailOffset || detailPage.hasMore" class="counterparty-toolbar">
          <button class="button" type="button" :disabled="detailOffset === 0" @click="loadDetail(detailOffset - pageSize)">上一页</button>
          <button class="button" type="button" :disabled="!detailPage.hasMore" @click="loadDetail(detailOffset + pageSize)">下一页</button>
        </footer>
      </template>
    </dialog>
  </div>
</template>

<style scoped>
.counterparty-panel { min-width: 0; }
.counterparty-header { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; padding: 12px 18px; }
.counterparty-header p { margin-top: 4px; color: var(--muted); font-size: 12px; }
.counterparty-toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; padding: 8px 18px; }
.counterparty-note { padding: 8px 18px; color: var(--muted); font-size: 12px; }
.counterparty-error { color: #a12d32; }
.counterparty-amount { text-align: right; font-variant-numeric: tabular-nums; }
.counterparty-reconciliation { border-top: 1px solid var(--line); }
.counterparty-reconciliation summary { padding: 11px 18px; cursor: pointer; font-size: 12px; font-weight: 600; }
.counterparty-dialog { width: min(940px, calc(100vw - 32px)); max-height: calc(100dvh - 45px); padding: 0; border: 1px solid var(--line); border-radius: 9px; background: var(--surface); color: var(--text); box-shadow: 0 10px 32px #18263735; }
.counterparty-dialog::backdrop { background: #18263755; }
</style>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppSelect from '../../components/AppSelect.vue'
import { Close } from '../../icons/keyline'
import type { VoucherBatch, VoucherDetail, VoucherLine } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; initialBatchId?: number; initialLine?: VoucherLine }>()
const batches = ref<VoucherBatch[]>([])
const batchId = ref(0)
const lines = ref<VoucherLine[]>([])
const offset = ref(0)
const loading = ref(false)
const errorMessage = ref('')
const batchOptions = computed(() => batches.value.map(batch => ({
  value: batch.id, label: '#' + batch.id + ' · ' + batch.unitName + ' · ' + batch.fileName,
})))
const selected = computed(() => batches.value.find(batch => batch.id === batchId.value))

async function loadBatches() {
  loading.value = true
  errorMessage.value = ''
  try {
    const { ListVoucherBatches } = await import('../../../bindings/audit-system/backend/app/workbench')
    batches.value = await ListVoucherBatches(props.projectId)
    batchId.value = batches.value.find(batch => batch.id === (batchId.value || props.initialBatchId))?.id ?? batches.value[0]?.id ?? 0
    offset.value = 0
  } catch (error) {
    console.error('Cannot load voucher batches', error)
    errorMessage.value = '凭证批次加载失败，请重试。'
  } finally {
    loading.value = false
  }
  if (!errorMessage.value && batchId.value) await loadLines(0)
}

async function chooseBatch(id: number) {
  batchId.value = id
  lines.value = []
  offset.value = 0
  await loadLines(0)
}

async function loadLines(pageOffset: number) {
  if (!batchId.value || loading.value) return
  loading.value = true
  errorMessage.value = ''
  try {
    const { ListVoucherLines } = await import('../../../bindings/audit-system/backend/app/workbench')
    lines.value = await ListVoucherLines(props.projectId, batchId.value, pageOffset)
    offset.value = pageOffset
  } catch (error) {
    console.error('Cannot load voucher lines', error)
    errorMessage.value = '凭证明细加载失败，请重试。'
  } finally {
    loading.value = false
  }
}

const dialog = ref<HTMLDialogElement>()
const detail = ref<VoucherDetail>()
const detailLine = ref<VoucherLine>()
const detailLoading = ref(false)
const detailError = ref('')
let detailRequest = 0
let detailTrigger: HTMLButtonElement | null = null

async function openDetail(line: VoucherLine, event?: MouseEvent) {
  if (!dialog.value || dialog.value.open) return
  const target = event?.currentTarget
  detailTrigger = target instanceof HTMLButtonElement ? target : target instanceof HTMLElement ? target.querySelector('button') : null
  detailLine.value = line
  detail.value = undefined
  detailError.value = ''
  detailLoading.value = true
  const request = ++detailRequest
  dialog.value.showModal()
  try {
    const { GetVoucherDetail } = await import('../../../bindings/audit-system/backend/app/workbench')
    const record = await GetVoucherDetail(props.projectId, batchId.value, line.fileLine)
    if (request === detailRequest) detail.value = record
  } catch (error) {
    if (request !== detailRequest) return
    console.error('Cannot load full voucher', error)
    detailError.value = '整张凭证读取失败，请关闭后重试。'
  } finally {
    if (request === detailRequest) detailLoading.value = false
  }
}

function closeDetail() {
  detailRequest++
  detailTrigger?.focus({ preventScroll: true })
  detailTrigger = null
}

onMounted(async () => {
  await loadBatches()
  if (props.initialLine && props.initialBatchId === batchId.value && !errorMessage.value) {
    await openDetail(props.initialLine)
  }
})
</script>

<template>
  <section class="panel voucher-read" aria-labelledby="voucher-ledger-title">
    <header class="section-heading voucher-heading">
      <div><h2 id="voucher-ledger-title">凭证明细</h2><p>查看已确认导入的分录及文件来源。</p></div>
      <AppSelect v-if="batches.length" :model-value="batchId" label="凭证批次" :options="batchOptions" :disabled="loading" @update:model-value="chooseBatch" />
    </header>
    <div v-if="errorMessage" class="voucher-note">
      <p role="alert">{{ errorMessage }}</p>
      <button type="button" class="button" @click="loadBatches">重试</button>
    </div>
    <p v-else-if="loading" class="voucher-note" role="status">正在读取凭证…</p>
    <template v-else-if="selected">
      <dl class="voucher-meta">
        <div><dt>单位</dt><dd>{{ selected.unitName }}</dd></div>
        <div><dt>账簿与口径</dt><dd>{{ selected.ledgerCode }} · {{ selected.basis }} · {{ selected.layer }}</dd></div>
        <div><dt>来源</dt><dd>{{ selected.sourceRef }} · {{ selected.fileName }}</dd></div>
        <div><dt>导入依据</dt><dd>{{ selected.approvalReason }}</dd></div>
        <div><dt>借方合计</dt><dd>{{ selected.debitTotal }}</dd></div>
        <div><dt>贷方合计</dt><dd>{{ selected.creditTotal }}</dd></div>
      </dl>
      <div class="table-scroll">
        <table>
          <thead><tr><th scope="col">日期</th><th scope="col">凭证编号</th><th scope="col">分录序号</th><th scope="col">科目编码</th><th scope="col">摘要</th><th scope="col">借方</th><th scope="col">贷方</th><th scope="col">文件行号</th></tr></thead>
          <tbody><tr v-for="line in lines" :key="line.fileLine" class="voucher-entry" @click="openDetail(line, $event)">
            <td>{{ line.voucherDate }}</td><td><button type="button" class="voucher-link" :aria-label="'查看整张凭证 ' + line.voucherNo + ' · ' + line.voucherDate + ' · 行 ' + line.fileLine" @click.stop="openDetail(line, $event)">{{ line.voucherNo }}</button></td><td>{{ line.ordinal }}</td><td>{{ line.accountCode }}</td>
            <td class="voucher-summary">{{ line.summary || '—' }}</td><td>{{ line.debit }}</td><td>{{ line.credit }}</td><td>{{ line.fileLine }}</td>
          </tr></tbody>
        </table>
      </div>
      <footer class="voucher-heading voucher-note">
        <span>{{ offset + 1 }}–{{ offset + lines.length }} / {{ selected.rows }} 条</span>
        <div class="voucher-buttons">
          <button type="button" class="button" :disabled="offset === 0" @click="loadLines(offset - 100)">上一页</button>
          <button type="button" class="button" :disabled="offset + 100 >= selected.rows" @click="loadLines(offset + 100)">下一页</button>
        </div>
      </footer>
    </template>
    <p v-else class="voucher-note">还没有已入库的凭证。可在「集团取数」校验并确认导入。</p>
    <dialog ref="dialog" class="voucher-detail-dialog" aria-labelledby="voucher-detail-title" @close="closeDetail" @click.self="dialog?.close()">
      <div class="voucher-detail-content">
        <header class="voucher-heading voucher-detail-header">
          <div>
            <h2 id="voucher-detail-title">整张凭证 · {{ detailLine?.voucherNo }}</h2>
            <p>{{ detailLine?.voucherDate }} · {{ selected?.unitName }} · {{ selected?.ledgerCode }} · 批次 #{{ batchId }}</p>
          </div>
          <button type="button" class="icon-button" aria-label="关闭凭证详情" autofocus @click="dialog?.close()"><Close :size="18" /></button>
        </header>
        <p v-if="detailLoading" class="voucher-note" role="status">正在读取整张凭证…</p>
        <p v-else-if="detailError" class="voucher-note" role="alert">{{ detailError }}</p>
        <template v-else-if="detail">
          <dl class="voucher-meta">
            <div><dt>分录数</dt><dd>{{ detail.lines.length }}</dd></div>
            <div><dt>借方合计</dt><dd>{{ detail.debitTotal }}</dd></div>
            <div><dt>贷方合计</dt><dd>{{ detail.creditTotal }}</dd></div>
            <div><dt>来源文件</dt><dd>{{ selected?.fileName }}</dd></div>
          </dl>
          <div class="table-scroll">
            <table>
              <thead><tr><th scope="col">分录序号</th><th scope="col">科目编码</th><th scope="col">摘要</th><th scope="col">借方</th><th scope="col">贷方</th><th scope="col">文件行号</th></tr></thead>
              <tbody><tr v-for="line in detail.lines" :key="line.fileLine" :class="{ 'voucher-detail-anchor': line.fileLine === detailLine?.fileLine }">
                <td>{{ line.ordinal }}</td><td>{{ line.accountCode }}</td><td class="voucher-summary">{{ line.summary || '—' }}</td>
                <td>{{ line.debit }}</td><td>{{ line.credit }}</td><td>{{ line.fileLine }}</td>
              </tr></tbody>
            </table>
          </div>
        </template>
      </div>
    </dialog>
  </section>
</template>

<style scoped>
.voucher-heading { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; }
.voucher-read > header, .voucher-note, .voucher-meta { padding: 11px 15px; }
.voucher-read > header p, .voucher-note, .voucher-meta dt { font-size: 12px; color: var(--muted); }
.voucher-meta { display: flex; flex-wrap: wrap; gap: 8px 16px; margin: 0; }
.voucher-meta dd { margin: 3px 0 0; font-size: 12px; color: var(--text); overflow-wrap: anywhere; }
.voucher-summary { white-space: normal; min-width: 80px; }
.voucher-buttons { display: flex; gap: 6px; }
.voucher-entry { cursor: pointer; }
.voucher-link { padding: 0; border: 0; background: transparent; color: var(--accent); font: inherit; }
.voucher-link:hover { text-decoration: underline; }
.voucher-detail-dialog { width: min(760px, calc(100vw - 32px)); max-height: calc(100dvh - 45px); padding: 0; border: 1px solid var(--line); border-radius: 9px; background: var(--surface); color: var(--text); box-shadow: 0 10px 32px #18263735; }
.voucher-detail-dialog::backdrop { background: #18263755; }
.voucher-detail-header { padding: 12px 15px; border-bottom: 1px solid var(--line); }
.voucher-detail-header p { margin-top: 3px; color: var(--muted); font-size: 12px; }
.voucher-detail-anchor { background: var(--accent-soft); }
</style>

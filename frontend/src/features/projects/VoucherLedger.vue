<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import DeleteRecordButton from '../../components/DeleteRecordButton.vue'
import AppSelect from '../../components/AppSelect.vue'
import VoucherDetailDialog from './VoucherDetailDialog.vue'
import type { VoucherBatch, VoucherLine } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; initialBatchId?: number; initialLine?: VoucherLine }>()
const emit = defineEmits<{ deleted: [id: number] }>()
const batches = ref<VoucherBatch[]>([])
const batchId = ref(0)
const lines = ref<VoucherLine[]>([])
const offset = ref(0)
const loading = ref(false)
const errorMessage = ref('')
const notice = ref('')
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
  notice.value = ''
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

async function deleteBatch(id: number) {
  notice.value = ''
  const { DeleteVoucherBatch } = await import('../../../bindings/audit-system/backend/app/workbench')
  await DeleteVoucherBatch(props.projectId, id)
  batches.value = batches.value.filter(batch => batch.id !== id)
  batchId.value = batches.value[0]?.id ?? 0
  lines.value = []
  offset.value = 0
  errorMessage.value = ''
  notice.value = '凭证批次已删除。'
  emit('deleted', id)
  if (batchId.value) await loadLines(0)
}

const detailDialog = ref<InstanceType<typeof VoucherDetailDialog>>()
function openDetail(line: VoucherLine, event?: MouseEvent) {
  const batch = selected.value
  if (batch) return detailDialog.value?.open(line, { ...batch, batchId: batch.id }, event)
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
      <div v-if="batches.length" class="voucher-buttons">
        <AppSelect :model-value="batchId" label="凭证批次" :options="batchOptions" :disabled="loading" @update:model-value="chooseBatch" />
        <DeleteRecordButton
          v-if="selected" label="删除批次" :record-id="selected.id"
          :record-name="'#' + selected.id + ' · ' + selected.unitName + ' · ' + selected.fileName + ' · ' + selected.rows + ' 条分录'"
          description="删除此导入批次及其全部分录，无法恢复。原始文件仍可重新导入。"
          :remove="deleteBatch" :disabled="loading"
        />
      </div>
    </header>
    <p v-if="notice" class="voucher-note" role="status">{{ notice }}</p>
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
    <VoucherDetailDialog ref="detailDialog" :project-id="projectId" />
  </section>
</template>

<style scoped>
.voucher-heading { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; }
.voucher-read > header, .voucher-note, .voucher-meta { padding: 11px 15px; }
.voucher-read > header p, .voucher-note, .voucher-meta dt { font-size: 12px; color: var(--muted); }
.voucher-meta { display: flex; flex-wrap: wrap; gap: 8px 16px; margin: 0; }
.voucher-meta dd { margin: 3px 0 0; font-size: 12px; color: var(--text); overflow-wrap: anywhere; }
.voucher-summary { white-space: normal; min-width: 80px; }
.voucher-buttons { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; }
.voucher-entry { cursor: pointer; }
.voucher-link { padding: 0; border: 0; background: transparent; color: var(--accent); font: inherit; }
.voucher-link:hover { text-decoration: underline; }
</style>

<script setup lang="ts">
import { ref, useId } from 'vue'
import { Close } from '../../icons/keyline'
import type { VoucherDetail, VoucherLine } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number }>()
interface VoucherContext {
  batchId: number
  unitName: string
  ledgerCode: string
  fileName: string
}

const context = ref<VoucherContext>()
const titleId = useId()
const dialog = ref<HTMLDialogElement>()
const detail = ref<VoucherDetail>()
const detailLine = ref<VoucherLine>()
const detailLoading = ref(false)
const detailError = ref('')
let detailRequest = 0
let detailTrigger: HTMLButtonElement | null = null

async function open(line: VoucherLine, source: VoucherContext, event?: MouseEvent) {
  if (!dialog.value || dialog.value.open) return
  const target = event?.currentTarget
  detailTrigger = target instanceof HTMLButtonElement ? target : target instanceof HTMLElement ? target.querySelector('button') : null
  context.value = source
  detailLine.value = line
  detail.value = undefined
  detailError.value = ''
  detailLoading.value = true
  const request = ++detailRequest
  dialog.value.showModal()
  try {
    const { GetVoucherDetail } = await import('../../../bindings/audit-system/backend/app/workbench')
    const record = await GetVoucherDetail(props.projectId, source.batchId, line.fileLine)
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
defineExpose({ open })
</script>
<template>
    <dialog ref="dialog" class="voucher-detail-dialog" :aria-labelledby="titleId" @close="closeDetail" @click.self="dialog?.close()">
      <div class="voucher-detail-content">
        <header class="voucher-heading voucher-detail-header">
          <div>
            <h2 :id="titleId">整张凭证 · {{ detailLine?.voucherNo }}</h2>
            <p>{{ detailLine?.voucherDate }} · {{ context?.unitName }} · {{ context?.ledgerCode }} · 批次 #{{ context?.batchId }}</p>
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
            <div class="voucher-source"><dt>来源文件</dt><dd>{{ context?.fileName || '—' }}</dd></div>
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
</template>
<style scoped>
.voucher-heading { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; }
.voucher-meta {
  display: grid;
  grid-template-columns: minmax(0, .7fr) repeat(2, minmax(0, 1fr)) minmax(0, 2fr);
  gap: 12px 16px;
  margin: 0;
  padding: 12px 18px;
}
.voucher-meta > div { min-width: 0; }
.voucher-meta dt { color: var(--muted); font-size: 11.5px; font-weight: 500; }
.voucher-meta dd {
  margin: 4px 0 0;
  color: var(--text);
  font-size: 13px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
.voucher-meta .voucher-source dd { color: var(--text-secondary); font-size: 12px; font-weight: 500; }
@media (max-width: 560px) {
  .voucher-meta { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .voucher-source { grid-column: 1 / -1; }
}
.voucher-summary { white-space: normal; min-width: 80px; }
.voucher-detail-dialog { width: min(760px, calc(100vw - 32px)); max-height: calc(100dvh - 45px); padding: 0; border: 1px solid var(--line); border-radius: 9px; background: var(--surface); color: var(--text); box-shadow: 0 10px 32px #18263735; }
.voucher-detail-dialog::backdrop { background: #18263755; }
.voucher-detail-header { padding: 12px 18px; border-bottom: 1px solid var(--line); }
.voucher-detail-header p { margin-top: 3px; color: var(--muted); font-size: 12px; }
.voucher-detail-anchor { background: var(--accent-soft); }
.voucher-note { padding: 11px 18px; color: var(--muted); font-size: 12px; }
</style>

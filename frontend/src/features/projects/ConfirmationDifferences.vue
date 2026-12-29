<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue'
import { Close } from '../../icons/keyline'
import AppSelect from '../../components/AppSelect.vue'
import type { ConfirmationAdjustment, ConfirmationAdjustmentInput, ConfirmationBatch, ConfirmationDifferenceDetail, ConfirmationDifferencePage } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; initialBatchId?: number }>()
const batches = ref<ConfirmationBatch[]>([])
const batchId = ref(0)
const includeHistory = ref(false)
const page = ref<ConfirmationDifferencePage>()
const offset = ref(0)
const loading = ref(false)
const error = ref('')
const drawer = ref<HTMLDialogElement>()
const title = useId()
const selectedId = ref(0)
const detail = ref<ConfirmationDifferenceDetail>()
const detailBusy = ref(false)
const saving = ref(false)
const detailError = ref('')
const notice = ref('')
const discarded = ref(false)
const lastActor = ref('')
const adjustment = ref<ConfirmationAdjustmentInput>(newAdjustment())
const voidTarget = ref<ConfirmationAdjustment>()
const voidActor = ref('')
const voidReason = ref('')
const pageSize = 100
let detailRequest = 0

const options = computed(() => batches.value.map(batch => ({ value: batch.id, label: batch.name + ' · ' + batch.cutoff })))
const categories = ['时间差', '未入账', '争议', '其他'].map(value => ({ value, label: value }))
const dirty = computed(() => Boolean(voidReason.value || adjustment.value.amount || adjustment.value.explanation || adjustment.value.evidence ||
  adjustment.value.actor !== lastActor.value))

function newAdjustment(actor = ''): ConfirmationAdjustmentInput {
  return { category: '时间差', amount: '', explanation: '', evidence: '', actor }
}

function message(failure: unknown) {
  const text = failure instanceof Error ? failure.message : String(failure)
  return /[\u4e00-\u9fff]/.test(text) ? text : '差异调节操作失败，请重试。'
}

async function load(from: number) {
  if (!batchId.value || loading.value) return
  loading.value = true
  error.value = ''
  try {
    const { ListConfirmationDifferences } = await import('../../../bindings/audit-system/backend/app/workbench')
    page.value = await ListConfirmationDifferences(props.projectId, batchId.value, includeHistory.value, from)
    offset.value = from
  } catch (failure) {
    error.value = message(failure)
  } finally {
    loading.value = false
  }
}

async function initialize() {
  loading.value = true
  error.value = ''
  try {
    const { ListConfirmationBatches } = await import('../../../bindings/audit-system/backend/app/workbench')
    batches.value = (await ListConfirmationBatches(props.projectId)).filter(batch => batch.lockedAt)
    batchId.value = batches.value.find(batch => batch.id === (batchId.value || props.initialBatchId))?.id ?? batches.value[0]?.id ?? 0
  } catch (failure) {
    error.value = message(failure)
  } finally {
    loading.value = false
  }
  if (!error.value) await load(0)
}

function chooseBatch(id: number) {
  batchId.value = id
  page.value = undefined
  return load(0)
}

async function loadDetail() {
  const request = ++detailRequest
  detailBusy.value = true
  detailError.value = ''
  try {
    const { GetConfirmationDifference } = await import('../../../bindings/audit-system/backend/app/workbench')
    const row = await GetConfirmationDifference(props.projectId, selectedId.value)
    if (request === detailRequest) detail.value = row
  } catch (failure) {
    if (request === detailRequest) detailError.value = message(failure)
  } finally {
    if (request === detailRequest) detailBusy.value = false
  }
}

function open(id: number) {
  selectedId.value = id
  detail.value = undefined
  adjustment.value = newAdjustment(lastActor.value)
  voidTarget.value = undefined
  voidReason.value = ''
  discarded.value = false
  notice.value = ''
  drawer.value?.showModal()
  void loadDetail()
}

function requestClose() {
  if (saving.value) return
  if (dirty.value) discarded.value = true
  else drawer.value?.close()
}

function startVoid(row: ConfirmationAdjustment) {
  voidTarget.value = row
  voidActor.value = lastActor.value
  voidReason.value = ''
  detailError.value = ''
}

async function action(task: () => Promise<void>) {
  if (saving.value) return
  saving.value = true
  notice.value = ''
  detailError.value = ''
  try {
    await task()
  } catch (failure) {
    detailError.value = message(failure)
  } finally {
    saving.value = false
  }
}

function saveAdjustment() {
  return action(async () => {
    const { AddConfirmationAdjustment } = await import('../../../bindings/audit-system/backend/app/workbench')
    await AddConfirmationAdjustment(props.projectId, selectedId.value, adjustment.value)
    lastActor.value = adjustment.value.actor
    adjustment.value = newAdjustment(lastActor.value)
    notice.value = '调节已登记。'
    await Promise.all([loadDetail(), load(offset.value)])
  })
}

function revoke() {
  const target = voidTarget.value
  if (!target) return
  return action(async () => {
    const { VoidConfirmationAdjustment } = await import('../../../bindings/audit-system/backend/app/workbench')
    await VoidConfirmationAdjustment(props.projectId, selectedId.value, target.id, voidActor.value, voidReason.value)
    lastActor.value = voidActor.value
    adjustment.value.actor = lastActor.value
    voidTarget.value = undefined
    voidReason.value = ''
    notice.value = '已撤销调节，原记录已保留。'
    await Promise.all([loadDetail(), load(offset.value)])
  })
}

function exportSheet() {
  return action(async () => {
    const { ExportConfirmationDifference } = await import('../../../bindings/audit-system/backend/app/workbench')
    if (await ExportConfirmationDifference(props.projectId, selectedId.value)) notice.value = '差异调节表已导出。'
  })
}

onMounted(initialize)
</script>

<template>
  <section class="panel differences-panel" aria-label="回函差异调节">
    <header class="differences-header">
      <div><h2>差异调节</h2><p>逐笔解释发函金额与回函金额的差额。</p></div>
      <AppSelect v-if="batches.length" :model-value="batchId" label="差异调节批次" :options="options" :disabled="loading" @update:model-value="chooseBatch" />
    </header>
    <div v-if="batchId" class="differences-toolbar">
      <label><input v-model="includeHistory" type="checkbox" :disabled="loading" @change="load(0)">显示历史差异</label>
    </div>
    <p v-if="error" class="differences-note differences-error" role="alert">{{ error }} <button class="button" type="button" :disabled="loading" @click="initialize">重新加载</button></p>
    <p v-else-if="loading" class="differences-note" role="status">正在读取差异记录…</p>
    <p v-else-if="!batches.length" class="differences-note">请先锁定函证批次并完成回函金额核对。</p>
    <div v-if="page?.records.length" class="table-scroll"><table aria-label="回函差异汇总">
      <thead><tr><th>函号</th><th>单位／对象</th><th>币种</th><th>发函金额</th><th>回函金额</th><th>原始差额</th><th>已解释</th><th>未解释</th><th>核对版本</th><th>操作</th></tr></thead>
      <tbody><tr v-for="row in page.records" :key="row.id">
        <td>{{ row.number }}</td><td>{{ row.unitName }}<small class="difference-line">{{ row.recipient }}</small></td><td>{{ row.currency }}</td>
        <td>{{ row.originalAmount }}</td><td>{{ row.replyAmount }}</td><td>{{ row.difference }}</td><td>{{ row.explained }}</td>
        <td :class="{ 'differences-error': row.remaining !== '0.00' }">{{ row.remaining }}</td>
        <td>{{ row.matchDate }}<small class="difference-line">{{ row.historical ? '历史核对' : '当前核对' }}</small></td>
        <td><button class="button" type="button" :disabled="loading" :aria-label="'查看差异 ' + row.number" @click="open(row.id)">{{ row.historical ? '查看' : '调节' }}</button></td>
      </tr></tbody>
    </table></div>
    <p v-else-if="batchId && !loading && !error" class="differences-note">当前条件下没有金额不符的回函。</p>
    <footer v-if="page && (offset || page.hasMore)" class="differences-toolbar">
      <button class="button" type="button" :disabled="loading || offset === 0" @click="load(offset - pageSize)">上一页</button>
      <button class="button" type="button" :disabled="loading || !page.hasMore" @click="load(offset + pageSize)">下一页</button>
    </footer>

    <dialog ref="drawer" class="difference-drawer" :aria-labelledby="title" @cancel.prevent="requestClose" @keydown.esc.stop @click.self="requestClose" @close="detailRequest++">
      <div class="difference-drawer-layout">
        <header class="differences-header difference-drawer-header">
          <div><h2 :id="title">回函差异调节</h2><p v-if="detail">{{ detail.summary.number }} · {{ detail.summary.recipient }} · {{ detail.summary.currency }}</p></div>
          <button class="icon-button" type="button" :disabled="saving" aria-label="关闭差异调节" autofocus @click="requestClose"><Close :size="18" /></button>
        </header>
        <div class="difference-content">
          <p v-if="detailBusy" class="differences-note" role="status">正在读取调节明细…</p>
          <template v-if="detail">
            <dl class="difference-totals">
              <div><dt>发函减回函</dt><dd>{{ detail.summary.difference }}</dd></div>
              <div><dt>已解释</dt><dd>{{ detail.summary.explained }}</dd></div>
              <div><dt>未解释</dt><dd :class="{ 'differences-error': detail.summary.remaining !== '0.00' }">{{ detail.summary.remaining }}</dd></div>
            </dl>
            <p class="differences-note">收件 {{ detail.summary.receivedOn }} · {{ detail.summary.receiptEvidence }}</p>
            <p v-if="detail.summary.historical" class="differences-note">历史核对版本，可查看及导出。</p>
            <form v-else-if="voidTarget" class="difference-form" @submit.prevent="revoke">
              <h3>撤销调节 · {{ voidTarget.category }} · {{ voidTarget.amount }}</h3>
              <label>撤销人<input v-model.trim="voidActor" :disabled="saving" required></label>
              <label>撤销原因<textarea v-model.trim="voidReason" rows="2" :disabled="saving" required></textarea></label>
              <div class="difference-actions">
                <button class="button" type="button" :disabled="saving" @click="voidTarget = undefined; voidReason = ''">取消</button>
                <button class="button strong" type="submit" :disabled="saving">确认撤销</button>
              </div>
            </form>
            <form v-else class="difference-form" @submit.prevent="saveAdjustment">
              <h3>登记调节</h3>
              <div class="difference-fields">
                <div class="difference-field"><span>类型</span><AppSelect v-model="adjustment.category" label="调节类型" :options="categories" :disabled="saving" :menu-target="drawer" full-width /></div>
                <label>有符号调节额<input v-model.trim="adjustment.amount" inputmode="decimal" placeholder="如 3000 或 -500" :disabled="saving" required></label>
              </div>
              <label>差异说明<textarea v-model.trim="adjustment.explanation" rows="2" :disabled="saving" required></textarea></label>
              <div class="difference-fields">
                <label>证据编号或存放位置<input v-model.trim="adjustment.evidence" :disabled="saving" required></label>
                <label>经办人<input v-model.trim="adjustment.actor" :disabled="saving" required></label>
              </div>
              <div class="difference-actions"><button class="button strong" type="submit" :disabled="saving">保存调节</button></div>
            </form>
            <section aria-label="逐笔调节记录">
              <h3>逐笔调节</h3>
              <ol v-if="detail.adjustments.length" class="difference-history">
                <li v-for="row in detail.adjustments" :key="row.id">
                  <div class="difference-actions">
                    <strong>{{ row.category }} · {{ row.amount }}</strong>
                    <span v-if="row.voidedAt" class="org-status">已撤销</span>
                    <button v-else-if="!detail.summary.historical" type="button" class="button" :disabled="saving" @click="startVoid(row)">撤销</button>
                  </div>
                  <p>{{ row.explanation }}</p>
                  <p>证据 {{ row.evidence }} · 经办人 {{ row.actor }}</p>
                  <p v-if="row.voidedAt">撤销人 {{ row.voidedBy }} · {{ row.voidReason }}</p>
                </li>
              </ol>
              <p v-else class="differences-note">尚未登记调节。</p>
            </section>
          </template>
        </div>
        <footer class="difference-footer">
          <p v-if="detailError" class="differences-error" role="alert">{{ detailError }} <button class="button" type="button" :disabled="saving || detailBusy" @click="loadDetail">重读明细</button></p>
          <p v-if="notice" role="status">{{ notice }}</p>
          <div v-if="discarded" class="difference-actions">
            <span>还有未保存的修改。</span>
            <button type="button" class="button" :disabled="saving" @click="discarded = false">继续编辑</button>
            <button type="button" class="button" :disabled="saving" @click="drawer?.close()">放弃修改</button>
          </div>
          <div v-else class="difference-actions">
            <button type="button" class="button" :disabled="saving || !detail" @click="exportSheet">导出 Excel</button>
          </div>
        </footer>
      </div>
    </dialog>
  </section>
</template>

<style scoped>
.differences-panel { min-width: 0; }
.differences-header, .differences-toolbar, .difference-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.differences-header { justify-content: space-between; padding: 12px 18px; }
.differences-header p { margin: 4px 0 0; font-size: 12px; color: var(--muted); }
.differences-toolbar, .differences-note { padding: 8px 18px; margin: 0; font-size: 12px; color: var(--muted); }
.differences-toolbar label { display: flex; align-items: center; gap: 6px; }
.differences-toolbar input { accent-color: var(--accent); }
.differences-error { color: #a12d32; }
.difference-line { display: block; font-size: 11px; color: var(--muted); }
.difference-drawer { position: fixed; inset: 0 0 0 auto; width: min(590px, 100vw); max-width: 100vw; height: 100dvh; max-height: 100dvh; margin: 0; padding: 0; border: 0; border-left: 1px solid var(--line); background: var(--surface); color: var(--text); overflow: visible; box-shadow: -8px 0 26px #18263721; }
.difference-drawer::backdrop { background: #18263740; }
.difference-drawer-layout { height: 100%; display: grid; grid-template-rows: auto minmax(0, 1fr) auto; }
.difference-drawer-header { border-bottom: 1px solid var(--line); }
.difference-content { display: grid; align-content: start; gap: 9px; min-height: 0; padding: 12px 18px; overflow: auto; overscroll-behavior: contain; }
.difference-content .differences-note { padding-inline: 0; }
.difference-totals { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; margin: 0; }
.difference-totals > div { min-width: 0; padding: 8px; border: 1px solid var(--line); border-radius: 6px; }
.difference-totals dt { font-size: 11px; color: var(--muted); }
.difference-totals dd { margin: 3px 0 0; font-weight: 600; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.difference-form { display: grid; gap: 8px; padding: 9px 0; border-block: 1px solid var(--line); }
.difference-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 8px; }
.difference-form label, .difference-field { display: grid; min-width: 0; gap: 4px; font-size: 12px; color: var(--text-secondary); }
.difference-form input, .difference-form textarea { box-sizing: border-box; min-width: 0; min-height: 30px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.difference-form textarea { resize: vertical; }
.difference-history { margin: 5px 0 0; padding: 0; list-style: none; }
.difference-history li { padding: 7px 0; border-bottom: 1px solid var(--line-soft); }
.difference-history .difference-actions { justify-content: space-between; }
.difference-history p, .difference-footer p { margin: 4px 0 0; font-size: 12px; overflow-wrap: anywhere; }
.difference-history p { color: var(--muted); }
.difference-footer { display: grid; gap: 7px; padding: 8px 18px; border-top: 1px solid var(--line); font-size: 12px; }
.difference-footer .difference-actions { justify-content: flex-end; }
</style>

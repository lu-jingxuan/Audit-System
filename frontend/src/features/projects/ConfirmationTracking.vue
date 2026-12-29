<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue'
import { Close } from '../../icons/keyline'
import AppSelect from '../../components/AppSelect.vue'
import type { ConfirmationBatch, ConfirmationTrackingEvent, ConfirmationTrackingInput, ConfirmationTrackingPage, ConfirmationTrackingRow } from '../../../bindings/audit-system/backend/internal/dataimport/models'
import type { Unit } from '../../../bindings/audit-system/backend/internal/organization/models'

const props = defineProps<{ projectId: number; initialBatchId?: number }>()
const emit = defineEmits<{ differences: [batchId: number]; alternatives: [batchId: number] }>()
const batches = ref<ConfirmationBatch[]>([])
const units = ref<Unit[]>([])
const batchId = ref(0)
const unitId = ref(0)
const asOf = ref(today())
const dueOnly = ref(false)
const page = ref<ConfirmationTrackingPage>()
const offset = ref(0)
const loading = ref(false)
const error = ref('')
const notice = ref('')
const drawer = ref<HTMLDialogElement>()
const title = useId()
const active = ref<ConfirmationTrackingRow>()
const history = ref<ConfirmationTrackingEvent[]>([])
const historyLoading = ref(false)
const saving = ref(false)
const drawerError = ref('')
const confirmDiscard = ref(false)
const lastActor = ref('')
const input = ref<ConfirmationTrackingInput>(newInput('寄发'))
const baseline = ref('')
const pageSize = 100
let historyRequest = 0

const options = computed(() => batches.value.map(batch => ({ value: batch.id, label: batch.name + ' · ' + batch.cutoff })))
const unitOptions = computed(() => [{ value: 0, label: '全部单位' }, ...units.value.map(unit => ({ value: unit.id, label: unit.name + ' · ' + unit.code }))])
const kinds = computed(() => {
  const row = active.value
  const values = row?.sentOn ? ['退回', '收件', '催办', '余额变动'] : ['寄发']
  if (row?.receivedOn) values.push('金额核对', '可靠性评价')
  if (row?.balanceDifference && row.balanceDifference !== '0.00') values.push('评估补函')
  return values.map(value => ({ value, label: value }))
})
const assessmentOptions = [{ value: '', label: '请选择结论' }, ...['需补发', '无需补发'].map(value => ({ value, label: value }))]
const reliabilityOptions = [{ value: '', label: '请选择结论' }, ...['可靠', '存在疑虑', '不可靠'].map(value => ({ value, label: value }))]
const dirty = computed(() => JSON.stringify(input.value) !== baseline.value)

function today() {
  const now = new Date()
  return [now.getFullYear(), String(now.getMonth() + 1).padStart(2, '0'), String(now.getDate()).padStart(2, '0')].join('-')
}

function newInput(kind: string, actor = ''): ConfirmationTrackingInput {
  return { kind, date: today(), actor, dueDate: '', trackingNumber: '', channel: '', source: '', evidence: '', note: '', amount: '', outcome: '' }
}

function message(failure: unknown) {
  const text = failure instanceof Error ? failure.message : String(failure)
  return /[\u4e00-\u9fff]/.test(text) ? text : '函证收发操作失败，请重试。'
}

async function load(from: number) {
  if (!batchId.value || loading.value) return
  loading.value = true
  error.value = ''
  try {
    const { ListConfirmationTracking } = await import('../../../bindings/audit-system/backend/app/workbench')
    page.value = await ListConfirmationTracking(props.projectId, batchId.value, unitId.value, asOf.value, dueOnly.value, from)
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
    const { ListConfirmationBatches, ListOrganizationUnits } = await import('../../../bindings/audit-system/backend/app/workbench')
    const [all, unitList] = await Promise.all([ListConfirmationBatches(props.projectId), ListOrganizationUnits(props.projectId)])
    batches.value = all.filter(batch => batch.lockedAt)
    units.value = unitList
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
  notice.value = ''
  return load(0)
}

async function loadHistory() {
  const row = active.value
  if (!row) return
  const request = ++historyRequest
  historyLoading.value = true
  drawerError.value = ''
  try {
    const { ListConfirmationTrackingEvents } = await import('../../../bindings/audit-system/backend/app/workbench')
    const result = await ListConfirmationTrackingEvents(props.projectId, row.id)
    if (request === historyRequest) history.value = result.slice().reverse()
  } catch (failure) {
    if (request === historyRequest) drawerError.value = message(failure)
  } finally {
    if (request === historyRequest) historyLoading.value = false
  }
}

function open(row: ConfirmationTrackingRow) {
  active.value = row
  history.value = []
  confirmDiscard.value = false
  drawerError.value = ''
  input.value = newInput(row.sentOn ? '收件' : '寄发', lastActor.value)
  baseline.value = JSON.stringify(input.value)
  drawer.value?.showModal()
  void loadHistory()
}

function chooseKind(kind: string) {
  input.value = newInput(kind, input.value.actor)
  baseline.value = JSON.stringify(input.value)
  drawerError.value = ''
}

function requestClose() {
  if (saving.value) return
  if (dirty.value) confirmDiscard.value = true
  else drawer.value?.close()
}

async function save() {
  const row = active.value
  if (!row || saving.value) return
  saving.value = true
  drawerError.value = ''
  notice.value = ''
  try {
    const { AddConfirmationTrackingEvent } = await import('../../../bindings/audit-system/backend/app/workbench')
    await AddConfirmationTrackingEvent(props.projectId, row.id, input.value)
    lastActor.value = input.value.actor
    notice.value = input.value.kind + '记录已保存。'
    drawer.value?.close()
    await load(0)
  } catch (failure) {
    drawerError.value = message(failure)
  } finally {
    saving.value = false
  }
}

onMounted(initialize)
</script>

<template>
  <div class="org-workbench">
    <section class="panel tracking-panel" aria-label="函证收发跟踪">
      <header class="tracking-header">
        <div><h2>收发跟踪</h2><p>按函号登记寄发、回函与催办。</p></div>
        <div v-if="batches.length" class="tracking-actions">
          <AppSelect :model-value="batchId" label="收发跟踪批次" :options="options" :disabled="loading" @update:model-value="chooseBatch" />
          <button v-if="page?.records.some(row => row.match === '不符')" class="button" type="button" :disabled="loading" @click="emit('differences', batchId)">前往差异调节</button>
          <button
            v-if="page?.records.some(row => row.sentOn && !row.superseded && (!row.receivedOn || row.reliability === '存在疑虑' || row.reliability === '不可靠'))"
            class="button" type="button" :disabled="loading" @click="emit('alternatives', batchId)"
          >安排替代测试</button>
        </div>
      </header>
      <form v-if="batchId" class="tracking-toolbar" @submit.prevent="load(0)">
        <AppSelect v-model="unitId" label="筛选单位" :options="unitOptions" :disabled="loading" />
        <label class="tracking-inline">催办检查日<input v-model="asOf" type="date" required :disabled="loading"></label>
        <label class="tracking-inline"><input v-model="dueOnly" type="checkbox" :disabled="loading">仅显示到期待催办</label>
        <button class="button" type="submit" :disabled="loading">查询</button>
      </form>
      <p v-if="notice" class="tracking-note" role="status">{{ notice }}</p>
      <p v-if="error" class="tracking-note tracking-error" role="alert">{{ error }} <button type="button" class="button" :disabled="loading" @click="initialize">重新加载</button></p>
      <p v-else-if="loading" class="tracking-note" role="status">正在读取收发记录…</p>
      <p v-else-if="!batches.length" class="tracking-note">请先锁定函证批次并生成函件。</p>
      <p v-if="page" class="tracking-note">
        总体 {{ page.population }} 个对象 · 已寄发 {{ page.sentObjects }} 个 · 已收到 {{ page.receivedObjects }} 个 · 待催办 {{ page.dueLetters }} 封 · 待评估补函 {{ page.assessments }} 封
      </p>
      <div v-if="page?.records.length" class="table-scroll"><table aria-label="函件收发控制表">
        <thead><tr><th>函号</th><th>单位／对象</th><th>寄发／运单</th><th>回函到期日</th><th>收件</th><th>金额核对</th><th>可靠性</th><th>余额变动／补函</th><th>催办</th><th>操作</th></tr></thead>
        <tbody><tr v-for="row in page.records" :key="row.id">
          <td>{{ row.number }}<small v-if="row.originalNumber" class="tracking-cell-note">原函 {{ row.originalNumber }}</small></td>
          <td>{{ row.unitName }}<small class="tracking-cell-note">{{ row.recipient }}</small></td>
          <td>{{ row.sentOn || '待寄发' }}<small v-if="row.trackingNumber" class="tracking-cell-note">{{ row.trackingNumber }}</small><small v-if="row.returnedOn" class="tracking-cell-note">退回 {{ row.returnedOn }}</small></td>
          <td>{{ row.dueDate || '—' }}<small v-if="row.due" class="tracking-cell-note tracking-error">待催办</small><small v-else-if="row.superseded" class="tracking-cell-note">已补发</small></td>
          <td>{{ row.receivedOn || '待收件' }}</td>
          <td>{{ row.match || '未核对' }}<small v-if="row.replyDifference && row.replyDifference !== '0.00'" class="tracking-cell-note">差额 {{ row.replyDifference }}</small></td>
          <td>{{ row.reliability || '未评价' }}</td>
          <td>{{ row.balanceDifference || '—' }}<small v-if="row.balanceDifference && row.balanceDifference !== '0.00'" class="tracking-cell-note">{{ row.assessment || '待评估' }}</small></td>
          <td>{{ row.chases }} 次</td>
          <td><button type="button" class="button" :disabled="loading" :aria-label="'登记收发 ' + row.number" @click="open(row)">登记／记录</button></td>
        </tr></tbody>
      </table></div>
      <p v-else-if="page && !loading" class="tracking-note">当前条件下没有函件。</p>
      <footer v-if="page && (offset || page.total > pageSize)" class="tracking-toolbar">
        <button type="button" class="button" :disabled="loading || offset === 0" @click="load(offset - pageSize)">上一页</button>
        <button type="button" class="button" :disabled="loading || offset + pageSize >= page.total" @click="load(offset + pageSize)">下一页</button>
      </footer>
    </section>

    <dialog ref="drawer" class="tracking-drawer" :aria-labelledby="title" @cancel.prevent="requestClose" @keydown.esc.stop @click.self="requestClose">
      <form v-if="active" class="tracking-drawer-layout" @submit.prevent="save">
        <header class="tracking-header tracking-drawer-header">
          <div><h2 :id="title">收发记录 · {{ active.number }}</h2><p>{{ active.unitName }} · {{ active.recipient }} · 原函金额 {{ active.balance }}</p></div>
          <button type="button" class="icon-button" aria-label="关闭收发记录" :disabled="saving" autofocus @click="requestClose"><Close :size="18" /></button>
        </header>
        <div class="tracking-content">
          <div class="tracking-fields">
            <div class="tracking-field"><span>登记类型</span><AppSelect :model-value="input.kind" label="登记类型" :options="kinds" :disabled="saving" :menu-target="drawer" full-width @update:model-value="chooseKind" /></div>
            <label class="tracking-field">日期<input v-model="input.date" type="date" required :disabled="saving"></label>
            <label class="tracking-field">经办人<input v-model.trim="input.actor" required :disabled="saving"></label>
            <label v-if="input.kind === '寄发'" class="tracking-field">回函到期日<input v-model="input.dueDate" type="date" required :min="input.date" :disabled="saving"></label>
            <label v-if="input.kind === '寄发'" class="tracking-field">运单号<input v-model.trim="input.trackingNumber" :disabled="saving"></label>
            <label v-if="['寄发', '收件', '可靠性评价'].includes(input.kind)" class="tracking-field">方式<input v-model.trim="input.channel" required :disabled="saving"></label>
            <label v-if="input.kind === '可靠性评价'" class="tracking-field">独立来源<input v-model.trim="input.source" required :disabled="saving"></label>
            <label v-if="['金额核对', '余额变动'].includes(input.kind)" class="tracking-field">{{ input.kind === '金额核对' ? '回函金额' : '变动后余额' }}<input v-model.trim="input.amount" inputmode="decimal" required :disabled="saving"></label>
            <div v-if="input.kind === '可靠性评价' || input.kind === '评估补函'" class="tracking-field"><span>结论</span><AppSelect v-model="input.outcome" label="评价结论" :options="input.kind === '可靠性评价' ? reliabilityOptions : assessmentOptions" :disabled="saving" :menu-target="drawer" full-width /></div>
          </div>
          <label v-if="['寄发', '收件', '可靠性评价', '退回'].includes(input.kind)" class="tracking-field">证据编号或存放位置<input v-model.trim="input.evidence" :required="input.kind === '收件' || input.kind === '可靠性评价'" :disabled="saving"></label>
          <label class="tracking-field">说明<textarea v-model.trim="input.note" rows="2" :disabled="saving" :required="['退回', '催办', '可靠性评价', '余额变动', '评估补函'].includes(input.kind)"></textarea></label>
          <section class="tracking-history" aria-label="历史记录">
            <h3>历史记录</h3>
            <p v-if="historyLoading">正在读取历史…</p>
            <p v-else-if="!history.length">暂未登记收发事实。</p>
            <ol v-else>
              <li v-for="event in history" :key="event.id">
                <strong>{{ event.kind }} · {{ event.date }} · {{ event.actor }}</strong>
                <p v-if="event.outcome">{{ event.outcome }}</p>
                <p v-if="event.amount">金额 {{ event.amount }} · 与原函差额 {{ event.difference }}</p>
                <p v-if="event.dueDate || event.trackingNumber">{{ event.dueDate ? '到期 ' + event.dueDate : '' }} {{ event.trackingNumber ? '运单 ' + event.trackingNumber : '' }}</p>
                <p v-if="event.channel || event.source || event.evidence">{{ [event.channel, event.source, event.evidence].filter(Boolean).join(' · ') }}</p>
                <p v-if="event.note">{{ event.note }}</p>
              </li>
            </ol>
          </section>
        </div>
        <footer class="tracking-footer">
          <p v-if="drawerError" class="tracking-error" role="alert">{{ drawerError }}</p>
          <div v-if="confirmDiscard" class="tracking-actions">
            <span>还有未保存的修改。</span>
            <button type="button" class="button" :disabled="saving" @click="confirmDiscard = false">继续编辑</button>
            <button type="button" class="button" :disabled="saving" @click="drawer?.close()">放弃修改</button>
          </div>
          <div class="tracking-actions"><button type="submit" class="button strong" :disabled="saving || !input.actor">{{ saving ? '正在保存…' : '保存记录' }}</button></div>
        </footer>
      </form>
    </dialog>
  </div>
</template>

<style scoped>
.tracking-panel { min-width: 0; }
.tracking-header, .tracking-toolbar, .tracking-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.tracking-header { justify-content: space-between; padding: 12px 18px; }
.tracking-header p { margin: 4px 0 0; color: var(--muted); font-size: 12px; }
.tracking-toolbar, .tracking-note { padding: 8px 18px; color: var(--muted); font-size: 12px; }
.tracking-note { margin: 0; }
.tracking-error { color: #a12d32; }
.tracking-cell-note { display: block; font-size: 11px; color: var(--muted); }
.tracking-cell-note.tracking-error { color: #a12d32; }
.tracking-inline { display: flex; align-items: center; gap: 5px; }
.tracking-inline input[type="checkbox"] { accent-color: var(--accent); }
.tracking-drawer { position: fixed; inset: 0 0 0 auto; width: min(600px, 100vw); max-width: 100vw; height: 100dvh; max-height: 100dvh; margin: 0; padding: 0; border: 0; border-left: 1px solid var(--line); background: var(--surface); color: var(--text); overflow: visible; box-shadow: -8px 0 26px #18263721; }
.tracking-drawer::backdrop { background: #18263740; }
.tracking-drawer-layout { height: 100%; display: grid; grid-template-rows: auto minmax(0, 1fr) auto; }
.tracking-drawer-header { border-bottom: 1px solid var(--line); align-items: start; }
.tracking-content { min-height: 0; overflow: auto; overscroll-behavior: contain; display: grid; align-content: start; gap: 9px; padding: 12px 18px; }
.tracking-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 8px; }
.tracking-field { display: grid; min-width: 0; gap: 4px; font-size: 12px; color: var(--text-secondary); }
.tracking-field input, .tracking-field textarea, .tracking-inline input[type="date"] { box-sizing: border-box; min-width: 0; min-height: 30px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.tracking-field textarea { resize: vertical; }
.tracking-history { border-top: 1px solid var(--line); padding-top: 8px; }
.tracking-history ol { list-style: none; padding: 0; margin: 6px 0 0; }
.tracking-history li { padding: 7px 0; border-bottom: 1px solid var(--line-soft); }
.tracking-history p, .tracking-footer p { margin: 0; font-size: 12px; overflow-wrap: anywhere; }
.tracking-history p { color: var(--muted); margin-top: 3px; }
.tracking-footer { display: grid; gap: 7px; padding: 10px 18px; border-top: 1px solid var(--line); }
.tracking-footer .tracking-actions { justify-content: flex-end; }
</style>

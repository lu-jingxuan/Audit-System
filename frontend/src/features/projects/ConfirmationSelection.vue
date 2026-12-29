<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue'
import DeleteRecordButton from '../../components/DeleteRecordButton.vue'
import AppSelect from '../../components/AppSelect.vue'
import ConfirmationBatchForm from './ConfirmationBatchForm.vue'
import type { AgingRun, ConfirmationBatch, ConfirmationCandidate, ConfirmationCoverage, ConfirmationFilter, ConfirmationManual, ConfirmationPage, CounterpartyBatch } from '../../../bindings/audit-system/backend/internal/dataimport/models'
import type { Unit } from '../../../bindings/audit-system/backend/internal/organization/models'

const props = defineProps<{ projectId: number; defaultDate: string }>()
const emit = defineEmits<{ verify: [batchId: number] }>()
const batches = ref<ConfirmationBatch[]>([])
const batchId = ref(0)
const counterparties = ref<CounterpartyBatch[]>([])
const aging = ref<AgingRun[]>([])
const units = ref<Unit[]>([])
const candidates = ref<ConfirmationPage>()
const coverage = ref<ConfirmationCoverage>()
const creating = ref(false)
const busy = ref(false)
const offset = ref(0)
const error = ref('')
const notice = ref('')
const checked = ref<number[]>([])
const dialog = ref<HTMLDialogElement>()
const dialogTitle = useId()
const mode = ref<'manual' | 'decision' | 'lock'>('manual')
const dialogError = ref('')
const current = computed(() => batches.value.find(batch => batch.id === batchId.value))
const locked = computed(() => Boolean(current.value?.lockedAt))
const pageSize = 100

function newFilter(): ConfirmationFilter {
  return { query: '', kind: '', decision: '', risk: '', minBalance: '', minTurnover: '', minAging: 0 }
}
const filter = ref<ConfirmationFilter>(newFilter())
const applied = ref<ConfirmationFilter>(newFilter())
const manual = ref<ConfirmationManual>({ unitId: 0, kind: '应收', code: '', name: '', account: '', currency: 'CNY', balance: '', turnover: '' })
const decision = ref({ value: '选入', risk: '', reason: '', ids: [] as number[], allPending: false, caption: '' })

const batchOptions = computed(() => batches.value.map(batch => ({ value: batch.id, label: batch.name + ' · ' + batch.cutoff + (batch.lockedAt ? ' · 已锁定' : ' · 草稿') })))
const unitOptions = computed(() => units.value.map(unit => ({ value: unit.id, label: unit.name + ' · ' + unit.code })))
const choices = (values: string[]) => values.map(value => ({ value, label: value }))
const types = choices(['应收', '应付', '银行', '集团内部'])
const decisions = choices(['待决定', '选入', '排除'])
const risks = choices(['待判断', '常规', '高风险'])
const kindOptions = [{ value: '', label: '所有类型' }, ...types]
const decisionOptions = [{ value: '', label: '所有状态' }, ...decisions]
const riskOptions = [{ value: '', label: '所有风险' }, ...risks]
const riskEditOptions = [{ value: '', label: '保留原风险等级' }, ...risks]
const agingOptions = [{ value: 0, label: '不限账龄' }, { value: 2, label: '满1年' }, { value: 3, label: '满2年' }, { value: 4, label: '满3年' }]
const agingLabels = ['—', '未满1年', '1至2年', '2至3年', '满3年']
const visibleIDs = computed(() => candidates.value?.records.map(row => row.id) ?? [])
const allChecked = computed(() => visibleIDs.value.length > 0 && visibleIDs.value.every(id => checked.value.includes(id)))

function message(failure: unknown) {
  const text = failure instanceof Error ? failure.message : String(failure)
  return /[\u4e00-\u9fff]/.test(text) ? text : '函证操作失败，请重试。'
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

async function refresh(from = offset.value) {
  if (!batchId.value) return
  const { ListConfirmationCandidates, ReadConfirmationCoverage } = await import('../../../bindings/audit-system/backend/app/workbench')
  const [page, totals] = await Promise.all([
    ListConfirmationCandidates(props.projectId, batchId.value, applied.value, from),
    ReadConfirmationCoverage(props.projectId, batchId.value),
  ])
  candidates.value = page
  coverage.value = totals
  offset.value = from
  checked.value = []
}

function initialize(preferred = 0) {
  return run(async () => {
    const { ListConfirmationBatches, ListCounterpartyBatches, ListAgingRuns, ListOrganizationUnits } = await import('../../../bindings/audit-system/backend/app/workbench')
    const [saved, counterpartyList, agingList, unitList] = await Promise.all([
      ListConfirmationBatches(props.projectId), ListCounterpartyBatches(props.projectId), ListAgingRuns(props.projectId), ListOrganizationUnits(props.projectId),
    ])
    batches.value = saved
    counterparties.value = counterpartyList
    aging.value = agingList
    units.value = unitList
    batchId.value = saved.find(item => item.id === (preferred || batchId.value))?.id ?? saved[0]?.id ?? 0
    if (!batchId.value) creating.value = true
    await refresh(0)
  })
}

function chooseBatch(id: number) {
  batchId.value = id
  notice.value = ''
  candidates.value = undefined
  coverage.value = undefined
  filter.value = newFilter()
  applied.value = newFilter()
  return run(() => refresh(0))
}

async function deleteBatch(id: number) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    const { DeleteConfirmationBatch } = await import('../../../bindings/audit-system/backend/app/workbench')
    await DeleteConfirmationBatch(props.projectId, id)
    batches.value = batches.value.filter(batch => batch.id !== id)
    batchId.value = batches.value[0]?.id ?? 0
    candidates.value = undefined
    coverage.value = undefined
    checked.value = []
    filter.value = newFilter()
    applied.value = newFilter()
    offset.value = 0
    if (!batchId.value) creating.value = true
    notice.value = '函证批次已删除。'
    try {
      await refresh(0)
    } catch (failure) {
      error.value = message(failure)
    }
  } finally {
    busy.value = false
  }
}

function createBatch(name: string, cutoff: string, counterpartyIDs: number[], agingIDs: number[]) {
  return run(async () => {
    const { CreateConfirmationBatch, ListConfirmationBatches } = await import('../../../bindings/audit-system/backend/app/workbench')
    const id = await CreateConfirmationBatch(props.projectId, name, cutoff, counterpartyIDs, agingIDs)
    creating.value = false
    notice.value = '函证批次已建立。'
    batches.value = await ListConfirmationBatches(props.projectId)
    batchId.value = id
    filter.value = newFilter()
    applied.value = newFilter()
    await refresh(0)
  })
}

function applyFilter() {
  applied.value = { ...filter.value }
  return run(() => refresh(0))
}

function checkVisible(event: Event) {
  checked.value = (event.target as HTMLInputElement).checked ? visibleIDs.value.slice() : []
}

function openManual() {
  mode.value = 'manual'
  manual.value = { unitId: units.value[0]?.id ?? 0, kind: '应收', code: '', name: '', account: '', currency: 'CNY', balance: '', turnover: '' }
  showDialog()
}

function openDecision(value: string, row?: ConfirmationCandidate, allPending = false) {
  mode.value = 'decision'
  decision.value = {
    value, ids: allPending ? [] : row ? [row.id] : checked.value.slice(), allPending,
    risk: row?.risk ?? '', reason: row?.reason ?? '',
    caption: allPending ? '全部待决定对象' : row ? row.name + ' · ' + row.account : '已勾选 ' + checked.value.length + ' 项',
  }
  showDialog()
}

function showDialog() {
  dialogError.value = ''
  dialog.value?.showModal()
}

function saveDialog() {
  return run(async () => {
    notice.value = ''
    dialogError.value = ''
    const { AddConfirmationCandidate, SetConfirmationDecision, LockConfirmationBatch, ListConfirmationBatches } = await import('../../../bindings/audit-system/backend/app/workbench')
    try {
      switch (mode.value) {
        case 'manual':
          await AddConfirmationCandidate(props.projectId, batchId.value, manual.value)
          notice.value = '函证对象已登记。'
          break
        case 'decision': {
          const value = decision.value
          await SetConfirmationDecision(props.projectId, batchId.value, value.ids, value.allPending, value.value, value.risk, value.reason)
          notice.value = '选样判断已保存。'
          break
        }
        case 'lock':
          await LockConfirmationBatch(props.projectId, batchId.value)
          notice.value = '函证总体已锁定。'
          break
      }
    } catch (failure) {
      dialogError.value = message(failure)
      return
    }
    dialog.value?.close()
    if (mode.value === 'lock') batches.value = await ListConfirmationBatches(props.projectId)
    await refresh(mode.value === 'decision' || mode.value === 'manual' ? 0 : offset.value)
  })
}

onMounted(() => initialize())
</script>

<template>
  <div class="org-workbench">
    <section class="panel confirmation-panel" aria-label="函证选样">
      <header class="confirmation-header">
        <div><h2>函证选样</h2><p>圈定函证对象，保存选入及排除理由。</p></div>
        <button type="button" class="button" :disabled="busy" :aria-expanded="creating" @click="creating = !creating">{{ creating ? '收起建批' : '新建函证批次' }}</button>
      </header>
      <ConfirmationBatchForm v-if="creating" :default-date="defaultDate" :counterparties="counterparties" :aging="aging" :busy="busy" @create="createBatch" />
      <div v-if="current" class="confirmation-toolbar">
        <AppSelect :model-value="batchId" label="函证批次" :options="batchOptions" :disabled="busy" @update:model-value="chooseBatch" />
        <template v-if="locked">
          <span class="org-status positive" :title="current.lockedAt">已锁定</span>
          <button type="button" class="button strong" :disabled="busy" @click="emit('verify', current.id)">进入信息核验</button>
        </template>
        <template v-else>
          <button type="button" class="button" :disabled="busy || !units.length" @click="openManual">手工加入对象</button>
          <button type="button" class="button strong" :disabled="busy || !coverage?.selected || Boolean(coverage?.pending)" @click="mode = 'lock'; showDialog()">锁定总体</button>
        </template>
        <DeleteRecordButton
          label="删除函证批次" :record-id="current.id" :record-name="current.name + ' · ' + current.cutoff"
          description="删除后无法恢复。此批次的选样、核验记录和函件草稿将一并删除。已有收发记录的批次无法删除。"
          :remove="deleteBatch" :disabled="busy"
        />
      </div>
      <p v-if="notice" class="confirmation-note" role="status">{{ notice }}</p>
      <p v-if="error" class="confirmation-note confirmation-error" role="alert">{{ error }} <button v-if="!current" type="button" class="button" :disabled="busy" @click="initialize()">重试</button></p>
      <p v-else-if="busy" class="confirmation-note" role="status">正在处理函证记录…</p>
    </section>

    <section v-if="current && coverage" class="panel confirmation-panel" aria-label="函证总体">
      <header class="confirmation-header">
        <h3>函证总体</h3><p>共 {{ coverage.total }} 项 · 选入 {{ coverage.selected }} · 排除 {{ coverage.excluded }} · 待决定 {{ coverage.pending }}</p>
      </header>
      <form class="confirmation-toolbar confirmation-filters" @submit.prevent="applyFilter">
        <input v-model.trim="filter.query" aria-label="搜索函证对象" placeholder="名称、编码、账户或单位" :disabled="busy">
        <AppSelect v-model="filter.kind" label="函证对象类型" :options="kindOptions" :disabled="busy" />
        <AppSelect v-model="filter.decision" label="选样状态" :options="decisionOptions" :disabled="busy" />
        <AppSelect v-model="filter.risk" label="风险筛选" :options="riskOptions" :disabled="busy" />
        <AppSelect v-model="filter.minAging" label="最低账龄" :options="agingOptions" :disabled="busy" />
        <input v-model.trim="filter.minBalance" inputmode="decimal" placeholder="最低绝对余额" aria-label="最低绝对余额" :disabled="busy">
        <input v-model.trim="filter.minTurnover" inputmode="decimal" placeholder="最低发生额" aria-label="最低发生额" :disabled="busy">
        <div class="confirmation-filter-actions">
          <button type="submit" class="button" :disabled="busy">筛选</button>
          <button type="button" class="button" :disabled="busy" @click="filter = newFilter(); applyFilter()">清空筛选</button>
        </div>
      </form>
      <div v-if="!locked && (coverage.total || checked.length)" class="confirmation-toolbar">
        <button type="button" class="button" :disabled="busy || !checked.length" @click="openDecision('选入')">选入所选（{{ checked.length }}）</button>
        <button type="button" class="button" :disabled="busy || !checked.length" @click="openDecision('排除')">排除所选</button>
        <button type="button" class="button" :disabled="busy || !coverage.pending" @click="openDecision('排除', undefined, true)">排除全部待决定</button>
      </div>
      <div v-if="candidates?.records.length" class="table-scroll"><table>
        <thead><tr>
          <th v-if="!locked"><input type="checkbox" aria-label="勾选本页对象" :checked="allChecked" :disabled="busy" @change="checkVisible"></th>
          <th>单位</th><th>对象</th><th>类型</th><th>账户／科目</th><th>币种</th><th>余额</th><th>本期发生额</th><th>最长账龄</th><th>风险</th><th>选样状态</th><th>依据</th><th>来源</th><th v-if="!locked">操作</th>
        </tr></thead>
        <tbody><tr v-for="row in candidates.records" :key="row.id">
          <td v-if="!locked"><input v-model="checked" type="checkbox" :value="row.id" :aria-label="'勾选对象 ' + row.name + ' ' + row.account" :disabled="busy"></td>
          <td>{{ row.unitName }}</td><td>{{ row.name }} · {{ row.code }}</td><td>{{ row.kind }}</td><td>{{ row.account }}</td><td>{{ row.currency }}</td>
          <td>{{ row.balance }}</td><td>{{ row.turnover || '—' }}</td><td>{{ agingLabels[row.agingBand] }}</td><td>{{ row.risk }}</td>
          <td><span class="org-status" :class="{ positive: row.decision === '选入', waiting: row.decision === '待决定' }">{{ row.decision }}</span></td>
          <td class="confirmation-reason">{{ row.reason || '—' }}</td><td>{{ row.sources }}</td>
          <td v-if="!locked"><button class="button" type="button" :disabled="busy" @click="openDecision(row.decision, row)">登记判断</button></td>
        </tr></tbody>
      </table></div>
      <p v-else class="confirmation-note">当前条件下没有函证对象。</p>
      <footer v-if="candidates && (offset || candidates.total > pageSize)" class="confirmation-toolbar">
        <button class="button" type="button" :disabled="busy || offset === 0" @click="run(() => refresh(offset - pageSize))">上一页</button>
        <button class="button" type="button" :disabled="busy || offset + pageSize >= candidates.total" @click="run(() => refresh(offset + pageSize))">下一页</button>
        <span>共 {{ candidates.total }} 个符合条件的对象</span>
      </footer>
      <details v-if="coverage.lines.length" class="confirmation-coverage">
        <summary>查看选取与覆盖</summary>
        <p class="confirmation-note">覆盖率按同单位、类型、币种及账簿口径计算。金额使用余额绝对值，零金额总体显示为「—」。</p>
        <div class="table-scroll"><table>
          <thead><tr><th>单位</th><th>类型</th><th>币种</th><th>账簿口径</th><th>总体数</th><th>选入数</th><th>总体金额</th><th>选入金额</th><th>覆盖率</th></tr></thead>
          <tbody><tr v-for="(row, index) in coverage.lines" :key="index">
            <td>{{ row.unitName }}</td><td>{{ row.kind }}</td><td>{{ row.currency }}</td><td>{{ [row.ledger, row.basis, row.layer].filter(Boolean).join(' · ') || '手工登记' }}</td>
            <td>{{ row.total }}</td><td>{{ row.selected }}</td><td>{{ row.population }}</td><td>{{ row.selectedAmount }}</td><td>{{ row.coverage || '—' }}</td>
          </tr></tbody>
        </table></div>
      </details>
    </section>

    <dialog ref="dialog" class="confirmation-dialog" :aria-labelledby="dialogTitle" @keydown.esc.stop @cancel="busy && $event.preventDefault()">
      <form @submit.prevent="saveDialog">
        <h3 :id="dialogTitle">{{ mode === 'manual' ? '手工加入对象' : mode === 'lock' ? '锁定函证总体' : '登记选样判断' }}</h3>
        <template v-if="mode === 'manual'">
          <div class="confirmation-fields">
            <div class="confirmation-field"><span>所属单位</span><AppSelect v-model="manual.unitId" label="所属单位" :options="unitOptions" :disabled="busy" :menu-target="dialog" full-width /></div>
            <div class="confirmation-field"><span>函证类型</span><AppSelect v-model="manual.kind" label="函证类型" :options="types" :disabled="busy" :menu-target="dialog" full-width /></div>
            <label class="confirmation-field">对象名称<input v-model.trim="manual.name" :disabled="busy" required></label>
            <label class="confirmation-field">对象编码<input v-model.trim="manual.code" :disabled="busy" required></label>
            <label class="confirmation-field">{{ manual.kind === '银行' ? '银行账号' : '账户或科目编码' }}<input v-model.trim="manual.account" :disabled="busy" required></label>
            <label class="confirmation-field">币种<input v-model.trim="manual.currency" maxlength="3" :disabled="busy" required></label>
            <label class="confirmation-field">余额<input v-model.trim="manual.balance" inputmode="decimal" placeholder="零余额填 0" :disabled="busy" required></label>
            <label class="confirmation-field">本期发生额<input v-model.trim="manual.turnover" inputmode="decimal" :disabled="busy"></label>
          </div>
        </template>
        <template v-else-if="mode === 'decision'">
          <p>{{ decision.caption }}</p>
          <div v-if="!decision.allPending" class="confirmation-fields">
            <div class="confirmation-field"><span>选样决定</span><AppSelect v-model="decision.value" label="选样决定" :options="decisions" :disabled="busy" :menu-target="dialog" full-width /></div>
            <div class="confirmation-field"><span>风险等级</span><AppSelect v-model="decision.risk" label="风险等级" :options="riskEditOptions" :disabled="busy" :menu-target="dialog" full-width /></div>
          </div>
          <label class="confirmation-field">判断依据<textarea v-model.trim="decision.reason" rows="3" :disabled="busy" :required="decision.value !== '待决定'"></textarea></label>
        </template>
        <p v-else>锁定后将保留本批对象、风险和选样依据。确认锁定「{{ current?.name }}」？</p>
        <p v-if="dialogError" class="confirmation-error" role="alert">{{ dialogError }}</p>
        <div class="confirmation-dialog-actions">
          <button class="button" type="button" :disabled="busy" @click="dialog?.close()">取消</button>
          <button class="button strong" type="submit" :disabled="busy">{{ mode === 'lock' ? '确认锁定' : '保存' }}</button>
        </div>
      </form>
    </dialog>
  </div>
</template>

<style scoped>
.confirmation-panel { min-width: 0; }
.confirmation-header { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; padding: 12px 18px; }
.confirmation-header p { margin-top: 4px; color: var(--muted); font-size: 12px; }
.confirmation-toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; padding: 8px 18px; }

.confirmation-note { margin: 0; padding: 8px 18px; color: var(--muted); font-size: 12px; }
.confirmation-error { color: #a12d32; }
.confirmation-reason { max-width: 230px; white-space: normal; overflow-wrap: anywhere; }
.confirmation-coverage { border-top: 1px solid var(--line); }
.confirmation-coverage summary { padding: 10px 18px; cursor: pointer; font-size: 12px; font-weight: 600; }
.confirmation-dialog { width: min(565px, calc(100vw - 32px)); max-height: calc(100dvh - 36px); padding: 0; border: 1px solid var(--line); border-radius: 9px; background: var(--surface); color: var(--text); box-shadow: 0 10px 32px #18263735; }
.confirmation-dialog::backdrop { background: #18263755; }
.confirmation-dialog form { display: grid; gap: 9px; padding: 16px; }
.confirmation-dialog p { margin: 0; font-size: 12px; }
.confirmation-dialog-actions { display: flex; justify-content: flex-end; gap: 7px; }
.confirmation-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 8px; }
.confirmation-field { display: grid; min-width: 0; gap: 4px; color: var(--text-secondary); font-size: 12px; }
.confirmation-field input, .confirmation-field textarea, .confirmation-toolbar > input { box-sizing: border-box; min-width: 0; min-height: 30px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.confirmation-toolbar > input {
  width: 108px;
  max-width: 100%;
  font-size: 12px;
  line-height: 1.35;
}
.confirmation-toolbar > input[aria-label="搜索函证对象"] { width: 160px; }
.confirmation-filters { gap: 6px; }
.confirmation-filter-actions { display: flex; flex: none; gap: 6px; white-space: nowrap; }
.confirmation-toolbar > input::placeholder { color: var(--muted); }
.confirmation-panel input[type="checkbox"] { accent-color: var(--accent); }
</style>

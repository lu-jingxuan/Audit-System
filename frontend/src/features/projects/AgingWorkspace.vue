<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue'
import { Close } from '../../icons/keyline'
import AppSelect from '../../components/AppSelect.vue'
import ImportFilePicker from '../../components/ImportFilePicker.vue'
import { encodeImportFile } from '../../components/importFile'
import type { AgingLinePage, AgingRun, AgingTotals, CarryoverRun, SettlementScope } from '../../../bindings/audit-system/backend/internal/dataimport/models'
import type { LedgerMapping } from '../../../bindings/audit-system/backend/internal/organization/models'

const props = defineProps<{ projectId: number; defaultDate: string }>()
const mappings = ref<LedgerMapping[]>([])
const scopes = ref<SettlementScope[]>([])
const carryovers = ref<CarryoverRun[]>([])
const reports = ref<AgingRun[]>([])
const totals = ref<AgingTotals[]>([])
const source = ref('settlement')
const mappingId = ref(0)
const scopeId = ref(0)
const carryoverId = ref(0)
const reportId = ref(0)
const cutoff = ref(props.defaultDate)
const confirmed = ref(false)
const file = ref<File>()
const editing = ref(false)
const busy = ref(false)
const notice = ref('')
const error = ref('')
const detailDialog = ref<HTMLDialogElement>()
const detailTitle = useId()
const detail = ref<{ group: AgingTotals; bucket: string }>()
const detailPage = ref<AgingLinePage>()
const detailOffset = ref(0)
const detailBusy = ref(false)
const detailError = ref('')
let detailRequest = 0
const pageSize = 100

const buckets = ['未满1年', '1至2年', '2至3年', '满3年', '日期待核', '反向余额', '争议余额']
const sourceOptions = [{ value: 'settlement', label: '逐笔核销当前余额' }, { value: 'file', label: '导入基准日未清文件' }]
const mappingOptions = computed(() => mappings.value.map(item => ({ value: item.id, label: item.unitName + ' · ' + item.ledgerCode + ' · ' + item.accountingBasis + ' · ' + item.bookLayer + ' (' + item.effectiveFrom + ' 至 ' + item.effectiveTo + ')' })))
const scopeOptions = computed(() => scopes.value.map(item => ({ value: item.id, label: item.unitName + ' · ' + item.ledger + ' · ' + item.basis + ' · ' + item.layer + ' (' + item.startDate + ' 至 ' + item.endDate + ')' })))
const reportOptions = computed(() => reports.value.map(report => ({ value: report.id, label: '#' + report.id + ' · ' + report.unitName + ' · ' + report.ledger + ' · ' + report.cutoff })))
const selectedReport = computed(() => reports.value.find(report => report.id === reportId.value))
const carryoverOptions = computed(() => {
  const scope = source.value === 'settlement' ? scopes.value.find(item => item.id === scopeId.value) : undefined
  const mapping = source.value === 'file' ? mappings.value.find(item => item.id === mappingId.value) : undefined
  return [{ value: 0, label: '本次不引用衔接记录' }, ...carryovers.value.filter(item =>
    (scope && item.unitName === scope.unitName && item.ledger === scope.ledger && item.basis === scope.basis && item.layer === scope.layer) ||
    (mapping && item.unitName === mapping.unitName && item.ledger === mapping.ledgerCode && item.basis === mapping.accountingBasis && item.layer === mapping.bookLayer),
  ).map(item => ({ value: item.id, label: '#' + item.id + ' · ' + item.auditYear + ' · ' + item.fileName }))]
})
const canGenerate = computed(() => Boolean(cutoff.value &&
  (source.value === 'settlement' ? scopeId.value && confirmed.value : mappingId.value && file.value)))

function resetScope() {
  carryoverId.value = 0
  confirmed.value = false
  error.value = ''
}

function reportError(failure: unknown) {
  const message = failure instanceof Error ? failure.message : String(failure)
  return /[\u4e00-\u9fff]/.test(message) ? message : '账龄报告处理失败，请重试。'
}

async function fetchReport(id: number) {
  totals.value = []
  if (!id) return
  const { ReadAgingTotals } = await import('../../../bindings/audit-system/backend/app/workbench')
  totals.value = await ReadAgingTotals(props.projectId, id)
}

async function initialize() {
  busy.value = true
  error.value = ''
  try {
    const { ListLedgerMappings, ListSettlementScopes, ListOpeningCarryovers, ListAgingRuns } = await import('../../../bindings/audit-system/backend/app/workbench')
    const [mappingList, scopeList, carryoverList, saved] = await Promise.all([
      ListLedgerMappings(props.projectId), ListSettlementScopes(props.projectId), ListOpeningCarryovers(props.projectId), ListAgingRuns(props.projectId),
    ])
    mappings.value = mappingList.filter(item => item.sourceRole === '主来源')
    scopes.value = scopeList
    carryovers.value = carryoverList
    reports.value = saved
    mappingId.value = mappingList.find(item => item.sourceRole === '主来源')?.id ?? 0
    scopeId.value = scopeList[0]?.id ?? 0
    source.value = scopeList.length ? 'settlement' : 'file'
    reportId.value = saved[0]?.id ?? 0
    editing.value = !reportId.value
    await fetchReport(reportId.value)
  } catch (failure) {
    error.value = reportError(failure)
  } finally {
    busy.value = false
  }
}

async function selectReport(id: number) {
  busy.value = true
  notice.value = ''
  error.value = ''
  reportId.value = id
  try {
    await fetchReport(id)
  } catch (failure) {
    error.value = reportError(failure)
  } finally {
    busy.value = false
  }
}

async function generate() {
  if (busy.value || !canGenerate.value) return
  busy.value = true
  notice.value = ''
  error.value = ''
  try {
    const picked = source.value === 'file' ? file.value : undefined
    if (picked && (!picked.size || picked.size > 10 * 1024 * 1024)) {
      error.value = '请选择非空且不超过 10 MB 的未清余额文件。'
      return
    }
    const { CreateAgingRun, ListAgingRuns } = await import('../../../bindings/audit-system/backend/app/workbench')
    const id = await CreateAgingRun(props.projectId, {
      source: source.value, sourceId: source.value === 'file' ? mappingId.value : scopeId.value,
      carryoverId: carryoverId.value, cutoff: cutoff.value, confirmed: confirmed.value,
      fileName: picked?.name ?? '', extension: /\.[^.]+$/.exec(picked?.name ?? '')?.[0] ?? '',
      encoded: picked ? await encodeImportFile(picked) : '',
    })
    editing.value = false
    confirmed.value = false
    file.value = undefined
    notice.value = '账龄报告已保存。'
    reports.value = await ListAgingRuns(props.projectId)
    reportId.value = id
    await fetchReport(id)
  } catch (failure) {
    error.value = reportError(failure)
  } finally {
    busy.value = false
  }
}

function openDetail(group: AgingTotals, bucket: string) {
  if (!detailDialog.value || detailDialog.value.open) return
  detail.value = { group, bucket }
  detailPage.value = undefined
  detailOffset.value = 0
  detailDialog.value.showModal()
  void loadDetail(0)
}

async function loadDetail(from: number) {
  const current = detail.value
  if (!current) return
  const request = ++detailRequest
  detailBusy.value = true
  detailError.value = ''
  try {
    const { ListAgingLines } = await import('../../../bindings/audit-system/backend/app/workbench')
    const result = await ListAgingLines(props.projectId, reportId.value, current.group.id, current.bucket, from)
    if (request !== detailRequest) return
    detailPage.value = result
    detailOffset.value = from
  } catch (failure) {
    if (request === detailRequest) detailError.value = reportError(failure)
  } finally {
    if (request === detailRequest) detailBusy.value = false
  }
}

onMounted(initialize)
</script>

<template>
  <div class="org-workbench">
    <section class="panel aging-panel" aria-label="账龄分段">
      <header class="aging-header">
        <div><h2>账龄分段</h2><p>按原始日期计算账龄，按到期日判断逾期。</p></div>
        <button type="button" class="button" :disabled="busy" :aria-expanded="editing" @click="editing = !editing">{{ editing ? '收起生成选项' : '生成账龄报告' }}</button>
      </header>
      <form v-if="editing" class="aging-form" @submit.prevent="generate">
        <div class="aging-fields">
          <div class="aging-field"><span>金额来源</span><AppSelect v-model="source" label="账龄金额来源" :options="sourceOptions" :disabled="busy" full-width @update:model-value="resetScope" /></div>
          <label class="aging-field">基准日<input v-model="cutoff" type="date" required :disabled="busy" @change="confirmed = false"></label>
        </div>
        <template v-if="source === 'settlement'">
          <div class="aging-field"><span>核销账套期间</span><AppSelect v-model="scopeId" label="核销账套期间" :options="scopeOptions" :disabled="busy" full-width @update:model-value="resetScope" /></div>
          <p v-if="!scopes.length">暂未导入逐笔核销资料，可改选基准日未清文件。</p>
          <label class="aging-check"><input v-model="confirmed" type="checkbox" :disabled="busy || !scopeId">确认当前核销未清余额对应所选基准日</label>
          <p>此来源按当前余额生成快照。到期日和争议标识可通过未清文件提供。</p>
        </template>
        <template v-else>
          <div class="aging-field"><span>主来源映射</span><AppSelect v-model="mappingId" label="账龄主来源映射" :options="mappingOptions" :disabled="busy" full-width @update:model-value="resetScope" /></div>
          <ImportFilePicker label="基准日未清文件" :file="file" :disabled="busy || !mappingId" @select="file = $event" />
          <details><summary>查看导入字段</summary>
            <p>必填表头为「往来类型、科目编码、客商编码、客商名称、币种、单据编号、未清余额」。</p>
            <p>可加「原始日期、到期日、争议」。日期用 YYYY-MM-DD，争议填是或否，反向余额填负数。</p>
          </details>
        </template>
        <div class="aging-field">
          <span>引用上年衔接</span>
          <AppSelect v-model="carryoverId" label="引用上年衔接" :options="carryoverOptions" :disabled="busy" full-width />
        </div>
        <button type="submit" class="button strong" :disabled="busy || !canGenerate">生成并保存</button>
      </form>
      <p v-if="notice" class="aging-note" role="status">{{ notice }}</p>
      <p v-if="error" class="aging-note aging-error" role="alert">{{ error }} <button v-if="!reports.length && !mappings.length && !scopes.length" type="button" class="button" :disabled="busy" @click="initialize">重新加载</button></p>
      <p v-else-if="busy" class="aging-note" role="status">正在处理账龄报告…</p>
      <div v-if="reports.length" class="aging-toolbar">
        <AppSelect :model-value="reportId" label="已保存账龄报告" :options="reportOptions" :disabled="busy" @update:model-value="selectReport" />
      </div>
    </section>

    <section v-if="selectedReport" class="panel aging-panel" aria-label="账龄结果">
      <header class="aging-header">
        <div><h3>{{ selectedReport.cutoff }} 账龄报告</h3>
          <p>{{ selectedReport.unitName }} · {{ selectedReport.ledger }} · {{ selectedReport.basis }} · {{ selectedReport.layer }} · {{ selectedReport.source === 'file' ? selectedReport.fileName : '逐笔核销余额快照' }}<span v-if="selectedReport.carryoverId"> · 衔接 #{{ selectedReport.carryoverId }}</span></p>
        </div>
      </header>
      <div v-if="totals.length" class="table-scroll"><table>
        <thead><tr><th>往来</th><th>科目</th><th>币种</th><th v-for="bucket in buckets" :key="bucket">{{ bucket }}</th><th>未清合计</th><th>其中逾期</th></tr></thead>
        <tbody><tr v-for="row in totals" :key="row.id">
          <td>{{ row.kind }}</td><td>{{ row.account }}</td><td>{{ row.currency }}</td>
          <td v-for="bucket in row.buckets" :key="bucket.bucket"><button v-if="bucket.amount !== '0.00'" type="button" class="aging-amount" :disabled="busy" @click="openDetail(row, bucket.bucket)">{{ bucket.amount }}</button><span v-else>0.00</span></td>
          <td><button type="button" class="aging-amount" :disabled="busy" @click="openDetail(row, '')">{{ row.balance }}</button></td>
          <td><button v-if="row.overdue !== '0.00'" type="button" class="aging-amount" :disabled="busy" @click="openDetail(row, '逾期')">{{ row.overdue }}</button><span v-else>0.00</span></td>
        </tr></tbody>
      </table></div>
    </section>

    <dialog ref="detailDialog" class="aging-dialog" :aria-labelledby="detailTitle" @close="detailRequest++" @keydown.esc.stop @click.self="detailDialog?.close()">
      <header class="aging-header">
        <div><h2 :id="detailTitle">账龄明细 · {{ detail?.bucket || '未清合计' }}</h2><p v-if="detail">{{ detail.group.kind }} · {{ detail.group.account }} · {{ detail.group.currency }}</p></div>
        <button type="button" class="icon-button" aria-label="关闭账龄明细" autofocus @click="detailDialog?.close()"><Close :size="18" /></button>
      </header>
      <p v-if="detailBusy" class="aging-note" role="status">正在读取单据…</p>
      <p v-else-if="detailError" class="aging-note aging-error" role="alert">{{ detailError }} <button type="button" class="button" @click="loadDetail(detailOffset)">重试</button></p>
      <template v-else-if="detailPage">
        <div class="table-scroll"><table>
          <thead><tr><th>单据</th><th>客商</th><th>未清余额</th><th>原始日期</th><th>到期日</th><th>账龄</th><th>逾期状态</th><th>来源</th></tr></thead>
          <tbody><tr v-for="(line, index) in detailPage.records" :key="index">
            <td>{{ line.number }}</td><td>{{ line.name }} · {{ line.code }}</td><td>{{ line.amount }}</td><td>{{ line.original || '—' }}</td><td>{{ line.due || '—' }}</td><td>{{ line.bucket }}</td><td>{{ line.dueStatus }}</td>
            <td>{{ line.dateSource }} · {{ line.fileName }} 第 {{ line.fileLine }} 行<span v-if="line.carrySource"> · {{ line.carrySource }}</span></td>
          </tr></tbody>
        </table></div>
        <footer v-if="detailOffset || detailPage.hasMore" class="aging-toolbar">
          <button type="button" class="button" :disabled="detailOffset === 0" @click="loadDetail(detailOffset - pageSize)">上一页</button>
          <button type="button" class="button" :disabled="!detailPage.hasMore" @click="loadDetail(detailOffset + pageSize)">下一页</button>
        </footer>
      </template>
    </dialog>
  </div>
</template>

<style scoped>
.aging-panel { min-width: 0; }
.aging-header { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; padding: 12px 18px; }
.aging-header p { margin-top: 4px; color: var(--muted); font-size: 12px; }
.aging-toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; padding: 8px 18px; }
.aging-form { display: grid; gap: 8px; max-width: 740px; padding: 12px 18px; border-top: 1px solid var(--line); color: var(--muted); font-size: 12px; }
.aging-form p { margin: 0; }
.aging-form details p { margin-top: 5px; }
.aging-form summary { cursor: pointer; }
.aging-form > .button { justify-self: start; }
.aging-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(165px, 1fr)); gap: 8px; }
.aging-field { display: grid; min-width: 0; gap: 4px; color: var(--text-secondary); }
.aging-field input { box-sizing: border-box; min-width: 0; min-height: 30px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.aging-check { display: flex; align-items: center; gap: 6px; color: var(--text-secondary); }
.aging-check input { accent-color: var(--accent); }
.aging-note { margin: 0; padding: 8px 18px; color: var(--muted); font-size: 12px; }
.aging-error { color: #a12d32; }
.aging-amount { padding: 0; border: 0; background: transparent; color: var(--accent); font: inherit; font-variant-numeric: tabular-nums; }
.aging-amount:hover { text-decoration: underline; }
.aging-dialog { width: min(970px, calc(100vw - 32px)); max-height: calc(100dvh - 45px); padding: 0; border: 1px solid var(--line); border-radius: 9px; background: var(--surface); color: var(--text); box-shadow: 0 10px 32px #18263735; }
.aging-dialog::backdrop { background: #18263755; }
</style>

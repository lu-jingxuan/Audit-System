<script setup lang="ts">
import { computed, onMounted, ref, useId, watch } from 'vue'
import WorkbenchTabs from '../../components/WorkbenchTabs.vue'
import AppSelect from '../../components/AppSelect.vue'
import SampleWorkpaperExport from './SampleWorkpaperExport.vue'
import SampleReviewDrawer from './SampleReviewDrawer.vue'
import VoucherDetailDialog from './VoucherDetailDialog.vue'
import type { Unit } from '../../../bindings/audit-system/backend/internal/organization/models'
import type { LargeSampleCriteria, LargeSamplePage, LargeSampleRun, LargeVoucherSample, RandomSampleCriteria, RandomSampleRun } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; random?: boolean }>()
const scope = ref<LargeSampleCriteria & RandomSampleCriteria>({ unitId: 0, ledgerCode: '', startDate: '', endDate: '', direction: '贷方', threshold: '', reason: '', seed: '', count: 1 })
const applied = ref<LargeSampleCriteria & RandomSampleCriteria>()
const units = ref<Unit[]>([])
const runs = ref<(LargeSampleRun | RandomSampleRun)[]>([])
const mode = ref<'preview' | 'saved'>('preview')
const runId = ref(0)
const page = ref<LargeSamplePage>()
const offset = ref(0)
const populationCount = ref(0)
const selectedKey = ref('')
const exportingWorkpapers = ref(false)
const busy = ref(false)
const deleteDialog = ref<HTMLDialogElement>()
const deleteTitleId = useId()
const deleteDescriptionId = useId()
const deleteError = ref('')
const errorMessage = ref('')
const notice = ref('')
const dialog = ref<InstanceType<typeof VoucherDetailDialog>>()
const review = ref<InstanceType<typeof SampleReviewDrawer>>()
const samplePageSize = 100
let reviewPage: { start: number; page: LargeSamplePage } | undefined
const directions = ['借方', '贷方'].map(value => ({ value, label: value }))
const unitOptions = computed(() => [
  { value: 0, label: '全部单位' },
  ...units.value.map(unit => ({ value: unit.id, label: unit.name + ' · ' + unit.code })),
])
const runOptions = computed(() => runs.value.map(run => ({
  value: run.id, label: '#' + run.id + ' · ' + ('seed' in run.criteria ? '随机选样 · 种子 ' + run.criteria.seed : run.criteria.direction + ' ≥ ' + run.criteria.threshold) + ' · ' + ('total' in run ? run.total : run.criteria.count) + ' 张',
})))
const activeRun = computed(() => runs.value.find(run => run.id === runId.value))
const selected = computed(() => page.value?.samples.find(sample => key(sample) === selectedKey.value) ?? page.value?.samples[0])

function key(sample: LargeVoucherSample) {
  return sample.batchId + '/' + sample.voucherDate + '/' + sample.voucherNo
}

watch(scope, () => {
  if (mode.value !== 'preview') return
  page.value = undefined
  applied.value = undefined
  selectedKey.value = ''
  errorMessage.value = ''
  notice.value = ''
}, { deep: true })

function showError(error: unknown) {
  const message = error instanceof Error ? error.message : String(error)
  errorMessage.value = /[\u4e00-\u9fff]/.test(message) ? message : '操作失败，请重试。'
}

async function loadIndex() {
  try {
    const { ListLargeSampleRuns, ListRandomSampleRuns, ListOrganizationUnits } = await import('../../../bindings/audit-system/backend/app/workbench')
    const [unitList, runList] = await Promise.all([ListOrganizationUnits(props.projectId), props.random ? ListRandomSampleRuns(props.projectId) : ListLargeSampleRuns(props.projectId)])
    units.value = unitList
    runs.value = runList
  } catch (error) {
    showError(error)
  }
}

async function load(start: number) {
  if (busy.value) return
  if (mode.value === 'preview' && !applied.value) return
  if (mode.value === 'saved' && !runId.value) return
  busy.value = true
  errorMessage.value = ''
  try {
    const { PreviewLargeSamples, PreviewRandomSamples, ListLargeSamples } = await import('../../../bindings/audit-system/backend/app/workbench')
    if (mode.value === 'preview' && applied.value) {
      const result = props.random
        ? await PreviewRandomSamples(props.projectId, applied.value, start)
        : await PreviewLargeSamples(props.projectId, applied.value, start)
      populationCount.value = 'populationCount' in result ? result.populationCount : 0
      if (start && page.value?.snapshot !== result.snapshot) {
        page.value = undefined
        offset.value = 0
        errorMessage.value = '凭证数据已变化，请重新生成候选。'
        return
      }
      page.value = result
    } else {
      page.value = await ListLargeSamples(props.projectId, runId.value, start)
    }
    offset.value = start
    selectedKey.value = ''
  } catch (error) {
    showError(error)
  } finally {
    busy.value = false
  }
}

function preview() {
  applied.value = { ...scope.value }
  page.value = undefined
  notice.value = ''
  void load(0)
}

function requestDeleteRun() {
  if (!activeRun.value || busy.value) return
  deleteError.value = ''
  deleteDialog.value?.showModal()
}

async function deleteRun() {
  const target = activeRun.value
  if (!target || busy.value) return
  busy.value = true
  deleteError.value = ''
  errorMessage.value = ''
  notice.value = ''
  try {
    const { DeleteSampleRun } = await import('../../../bindings/audit-system/backend/app/workbench')
    await DeleteSampleRun(props.projectId, target.id)
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    deleteError.value = /[\u4e00-\u9fff]/.test(message) ? message : '删除清单失败，请重试。'
    return
  } finally {
    busy.value = false
  }

  deleteDialog.value?.close()
  runs.value = runs.value.filter(run => run.id !== target.id)
  runId.value = runs.value[0]?.id ?? 0
  page.value = undefined
  offset.value = 0
  selectedKey.value = ''
  exportingWorkpapers.value = false
  notice.value = '抽凭清单已删除。'
  if (runId.value) await load(0)
}

function workpapersSaved(count: number) {
  exportingWorkpapers.value = false
  notice.value = '已保存抽凭底稿，共 ' + count + ' 张去重凭证。'
}

function changeMode(value: 'preview' | 'saved') {
  exportingWorkpapers.value = false
  mode.value = value
  page.value = undefined
  offset.value = 0
  selectedKey.value = ''
  errorMessage.value = ''
  notice.value = ''
  if (value === 'saved') {
    runId.value = runId.value || runs.value[0]?.id || 0
    void load(0)
  }
}

async function save() {
  if (!page.value?.total || !applied.value || busy.value) return
  busy.value = true
  errorMessage.value = ''
  try {
    const { SaveLargeSamples, SaveRandomSamples, ListLargeSampleRuns, ListRandomSampleRuns } = await import('../../../bindings/audit-system/backend/app/workbench')
    const saved = props.random
      ? await SaveRandomSamples(props.projectId, applied.value, page.value.snapshot)
      : await SaveLargeSamples(props.projectId, applied.value, page.value.snapshot)
    runId.value = saved
    mode.value = 'saved'
    page.value = undefined
    notice.value = '抽凭清单已保存。'
    runs.value = props.random ? await ListRandomSampleRuns(props.projectId) : await ListLargeSampleRuns(props.projectId)
  } catch (error) {
    showError(error)
  } finally {
    busy.value = false
  }
  if (mode.value === 'saved') await load(0)
}

function openReview(index: number, event: MouseEvent) {
  reviewPage = undefined
  review.value?.open(offset.value + index, event)
}

async function loadReviewSample(index: number): Promise<LargeVoucherSample> {
  const start = Math.floor(index / samplePageSize) * samplePageSize
  if (start !== offset.value && start !== reviewPage?.start) {
    const { ListLargeSamples } = await import('../../../bindings/audit-system/backend/app/workbench')
    reviewPage = { start, page: await ListLargeSamples(props.projectId, runId.value, start) }
  }
  const source = start === offset.value ? page.value : reviewPage?.page
  const sample = source?.samples[index - start]
  if (!sample) throw new Error('找不到该样本。')
  return sample
}

function updateReviewedSample(updated: LargeVoucherSample) {
  for (const source of [page.value, reviewPage?.page]) {
    const sample = source?.samples.find(item => item.id === updated.id)
    if (sample) Object.assign(sample, updated)
  }
}

function viewVoucher(sample: LargeVoucherSample, event: MouseEvent) {
  if (sample.hits[0]) void dialog.value?.open(sample.hits[0], sample, event)
}

async function verifyRun() {
  busy.value = true
  errorMessage.value = ''
  try {
    const { VerifyRandomSampleRun } = await import('../../../bindings/audit-system/backend/app/workbench')
    const matched = await VerifyRandomSampleRun(props.projectId, runId.value)
    notice.value = matched ? '按已保存总体和种子复现，样本一致。' : '复现结果与保存清单存在差异。'
  } catch (error) {
    showError(error)
  } finally {
    busy.value = false
  }
}

onMounted(loadIndex)
</script>

<template>
  <section class="panel sample-panel">
    <header class="sample-heading">
      <div><h2>{{ random ? '随机选样' : '大额抽凭' }}</h2><p>{{ random ? '按整张凭证无放回选样。' : '按金额阈值选取特定项目，按整张凭证归并命中分录。' }}</p></div>
      <WorkbenchTabs :active="mode" aria-label="抽凭清单视图">
        <button type="button" class="org-tab" :aria-pressed="mode === 'preview'" :disabled="busy" @click="changeMode('preview')">生成候选</button>
        <button type="button" class="org-tab" :aria-pressed="mode === 'saved'" :disabled="busy" @click="changeMode('saved')">已保存清单</button>
      </WorkbenchTabs>
    </header>

    <form v-if="mode === 'preview'" class="sample-form" @submit.prevent="preview">
      <div class="sample-field"><span>单位</span><AppSelect v-model="scope.unitId" label="抽凭单位" :options="unitOptions" :disabled="busy" full-width /></div>
      <label>账簿<input v-model.trim="scope.ledgerCode" :disabled="busy"></label>
      <label>开始日期<input v-model="scope.startDate" type="date" :disabled="busy"></label>
      <label>结束日期<input v-model="scope.endDate" type="date" :min="scope.startDate || undefined" :disabled="busy"></label>
      <div v-if="!random" class="sample-field"><span>金额方向</span><AppSelect v-model="scope.direction" label="金额方向" :options="directions" :disabled="busy" full-width /></div>
      <label v-if="!random">大额门槛<input v-model.trim="scope.threshold" inputmode="decimal" required :disabled="busy"></label>
      <label v-if="random">随机种子<input v-model.trim="scope.seed" inputmode="numeric" required :disabled="busy"></label>
      <label v-if="random">样本数<input v-model.number="scope.count" type="number" min="1" step="1" required :disabled="busy"></label>
      <label>抽凭理由<input v-model.trim="scope.reason" required :disabled="busy"></label>
      <button type="submit" class="button strong" :disabled="busy">按条件生成</button>
    </form>
    <div v-else class="sample-heading">
      <AppSelect v-if="runs.length" :model-value="runId" label="抽凭清单" :options="runOptions" :disabled="busy" @update:model-value="exportingWorkpapers = false; runId = $event; page = undefined; load(0)" />
      <p v-else>还没有已保存的抽凭清单。</p>
      <p v-if="activeRun">{{ activeRun.criteria.reason }}</p>
      <template v-if="activeRun && 'populationCount' in activeRun">
        <p>总体 {{ activeRun.populationCount }} 张 · 种子 {{ activeRun.criteria.seed }}</p>
        <button type="button" class="button" :disabled="busy" @click="verifyRun">复现并核对</button>
      </template>
      <div v-if="runId" class="sample-actions">
        <button type="button" class="button" :disabled="busy" @click="load(offset)">刷新清单</button>
        <button v-if="activeRun && !exportingWorkpapers" type="button" class="button strong" :disabled="busy" @click="exportingWorkpapers = true">生成底稿</button>
        <button v-if="activeRun" type="button" class="button sample-delete-button" :disabled="busy || exportingWorkpapers" @click="requestDeleteRun">删除清单</button>
      </div>
    </div>

    <SampleWorkpaperExport v-if="exportingWorkpapers && runId" :project-id="projectId" :run-id="runId" @saved="workpapersSaved" @cancel="exportingWorkpapers = false" />
    <p v-if="notice" class="sample-note" role="status">{{ notice }}</p>
    <p v-if="errorMessage" class="sample-note sample-error" role="alert">{{ errorMessage }}</p>
    <p v-if="busy" class="sample-note" role="status">正在处理抽凭数据…</p>
    <template v-if="page">
      <div class="sample-heading">
        <p v-if="random">{{ page.total }} 张样本<span v-if="mode === 'preview'"> · 总体 {{ populationCount }} 张</span></p><p v-else>{{ page.total }} 张去重凭证 · {{ page.hitCount }} 条命中分录</p>
        <button v-if="mode === 'preview' && page.total" type="button" class="button strong" :disabled="busy" @click="save">保存抽凭清单</button>
      </div>
      <p v-if="!page.total" class="sample-note">没有符合条件的凭证。</p>
      <template v-else>
        <div v-if="!random" class="table-scroll">
          <table>
            <caption>按单位、账簿和口径统计命中方向的覆盖金额。</caption>
            <thead><tr><th scope="col">单位</th><th scope="col">账簿与口径</th><th scope="col">覆盖金额</th></tr></thead>
            <tbody><tr v-for="(row, index) in page.coverage" :key="index"><td>{{ row.unitName }}</td><td>{{ row.ledgerCode }} · {{ row.basis }} · {{ row.layer }}</td><td>{{ row.amount }}</td></tr></tbody>
          </table>
        </div>
        <div class="table-scroll">
          <table>
            <thead><tr><th scope="col">单位</th><th scope="col">凭证日期</th><th scope="col">凭证号</th><th v-if="!random" scope="col">命中分录</th><th v-if="!random" scope="col">覆盖金额</th><th v-if="mode === 'saved'" scope="col">检查状态</th><th v-if="mode === 'saved'" scope="col">操作</th></tr></thead>
            <tbody><tr v-for="(sample, index) in page.samples" :key="key(sample)" :class="{ 'sample-selected': mode === 'preview' && sample === selected }">
              <td>{{ sample.unitName }}</td><td>{{ sample.voucherDate }}</td>
              <td><button type="button" class="sample-link" :disabled="busy" :aria-pressed="mode === 'preview' ? sample === selected : undefined" @click="mode === 'saved' ? openReview(index, $event) : selectedKey = key(sample)">{{ sample.voucherNo }}</button></td>
              <td v-if="!random">{{ sample.hits.length }}</td><td v-if="!random">{{ sample.coverageAmount }}</td><td v-if="mode === 'saved'">{{ sample.inspection?.status ?? '待查' }}</td>
              <td v-if="mode === 'saved'"><button type="button" class="button sample-review-button" :disabled="busy" :aria-label="'核查凭证 ' + sample.voucherNo" @click="openReview(index, $event)">核查</button></td>
            </tr></tbody>
          </table>
        </div>
        <div class="sample-heading">
          <p>{{ offset + 1 }}–{{ offset + page.samples.length }} / {{ page.total }} 张凭证</p>
          <div class="sample-actions">
            <button type="button" class="button" :disabled="busy || offset === 0" @click="load(offset - samplePageSize)">上一页</button>
            <button type="button" class="button" :disabled="busy || offset + samplePageSize >= page.total" @click="load(offset + samplePageSize)">下一页</button>
          </div>
        </div>
      </template>
    </template>

    <section v-if="mode === 'preview' && selected" class="sample-detail" aria-label="样本详情">
      <header class="sample-heading">
        <div><h3>{{ selected.unitName }} · {{ selected.voucherNo }}</h3><p>{{ selected.voucherDate }} · {{ selected.fileName }}</p></div>
        <div class="sample-actions">
          <button type="button" class="button" :disabled="busy" @click="viewVoucher(selected, $event)">查看整张凭证</button>
        </div>
      </header>
      <div v-if="!random" class="table-scroll"><table>
        <thead><tr><th scope="col">文件行号</th><th scope="col">分录序号</th><th scope="col">科目编码</th><th scope="col">命中金额</th></tr></thead>
        <tbody><tr v-for="hit in selected.hits" :key="hit.fileLine"><td>{{ hit.fileLine }}</td><td>{{ hit.ordinal }}</td><td>{{ hit.accountCode }}</td><td>{{ hit.amount }}</td></tr></tbody>
      </table></div>
    </section>
    <SampleReviewDrawer v-if="mode === 'saved' && page?.total" :key="runId" ref="review" :project-id="projectId" :run-id="runId" :total="page.total" :load-sample="loadReviewSample" @updated="updateReviewedSample" />
    <dialog ref="deleteDialog" class="sample-delete-dialog" :aria-labelledby="deleteTitleId" :aria-describedby="deleteDescriptionId" @cancel="busy && $event.preventDefault()">
      <form @submit.prevent="deleteRun">
        <h3 :id="deleteTitleId">删除抽凭清单 #{{ activeRun?.id }}？</h3>
        <p v-if="activeRun">{{ activeRun.criteria.reason }}</p>
        <p :id="deleteDescriptionId">删除后无法恢复。清单中的样本、核查备注、检查记录和证据索引会一并删除，原始凭证仍可在查账中查看。</p>
        <p v-if="deleteError" class="sample-error" role="alert">{{ deleteError }}</p>
        <div class="sample-actions sample-delete-actions">
          <button type="button" class="button" :disabled="busy" autofocus @click="deleteDialog?.close()">取消</button>
          <button type="submit" class="button sample-delete-confirm" :disabled="busy">{{ busy ? '正在删除…' : '确认删除' }}</button>
        </div>
      </form>
    </dialog>
    <VoucherDetailDialog ref="dialog" :project-id="projectId" />
  </section>
</template>

<style scoped>
.sample-heading { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 8px; padding: 10px 15px; }
.sample-heading p, .sample-note { color: var(--muted); font-size: 12px; }
.sample-actions { display: flex; flex-wrap: wrap; gap: 7px; }
.sample-form { display: grid; grid-template-columns: repeat(auto-fit, minmax(135px, 1fr)); align-items: end; gap: 8px; padding: 10px 15px; }
.sample-field, .sample-form label { display: grid; gap: 4px; min-width: 0; color: var(--text-secondary); font-size: 12px; }
.sample-form input { box-sizing: border-box; min-width: 0; width: 100%; min-height: 31px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.sample-note { padding: 7px 15px; }
.sample-error { color: #a12d32; }
.sample-panel caption { padding: 6px 15px; color: var(--muted); font-size: 12px; text-align: left; white-space: normal; }
.sample-detail { border-top: 1px solid var(--line); }
.sample-selected { background: var(--accent-soft); }
.sample-link { border: 0; padding: 0; background: transparent; color: var(--accent); font: inherit; }
.sample-review-button { min-height: 24px; padding-block: 2px; }
.sample-link:hover { text-decoration: underline; }
.sample-delete-button { color: #a12d32; }
.sample-delete-dialog { width: min(410px, calc(100vw - 32px)); padding: 0; border: 1px solid var(--line); border-radius: 9px; background: var(--surface); color: var(--text); box-shadow: 0 10px 32px #18263735; }
.sample-delete-dialog::backdrop { background: #18263755; }
.sample-delete-dialog form { display: grid; gap: 9px; padding: 16px; }
.sample-delete-dialog p { font-size: 12px; overflow-wrap: anywhere; }
.sample-delete-actions { justify-content: flex-end; margin-top: 4px; }
.sample-delete-confirm { color: #fff; background: #a12d32; border-color: #a12d32; }
.sample-delete-confirm:hover:not(:disabled) { color: #fff; background: #852329; border-color: #852329; }
</style>


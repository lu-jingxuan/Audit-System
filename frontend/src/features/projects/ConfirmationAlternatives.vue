<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue'
import { Close } from '../../icons/keyline'
import AppSelect from '../../components/AppSelect.vue'
import type { ConfirmationAlternativeInput, ConfirmationAlternativeReview, ConfirmationAlternativeSource, ConfirmationAlternativeSourcePage, ConfirmationAlternativeTask, ConfirmationAlternativeTaskPage, ConfirmationBatch } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; initialBatchId?: number }>()
const batches = ref<ConfirmationBatch[]>([])
const batchId = ref(0)
const sources = ref<ConfirmationAlternativeSourcePage>()
const tasks = ref<ConfirmationAlternativeTaskPage>()
const sourceOffset = ref(0)
const taskOffset = ref(0)
const busy = ref(false)
const saving = ref(false)
const error = ref('')
const editError = ref('')
const notice = ref('')
const drawer = ref<HTMLDialogElement>()
const drawerTitle = useId()
const source = ref<ConfirmationAlternativeSource>()
const task = ref<ConfirmationAlternativeTask>()
const reviews = ref<ConfirmationAlternativeReview[]>([])
const discard = ref(false)
const plan = ref<ConfirmationAlternativeInput>(newPlan())
const assessment = ref({ reviewer: '', conclusion: '', evidence: '' })
const baseline = ref('')
let assessmentRequest = 0
const pageSize = 100
const assertions = ['存在', '完整性', '权利和义务', '准确性、计价和分摊', '截止', '列报'].map(value => ({ value, label: value }))
const options = computed(() => batches.value.map(batch => ({ value: batch.id, label: batch.name + ' · ' + batch.cutoff })))
const planDirty = computed(() => JSON.stringify(plan.value) !== baseline.value)
const dirty = computed(() => planDirty.value || Object.values(assessment.value).some(value => value.trim()))

function newPlan(): ConfirmationAlternativeInput {
  return { letterId: 0, assertion: '存在', mustReply: false, cause: '', procedure: '', assignee: '', dueDate: '' }
}

function message(failure: unknown) {
  const text = failure instanceof Error ? failure.message : String(failure)
  return /[\u4e00-\u9fff]/.test(text) ? text : '替代测试任务操作失败，请重试。'
}

async function run(operation: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await operation()
  } catch (failure) {
    error.value = message(failure)
  } finally {
    busy.value = false
  }
}

async function fetchSources(offset: number) {
  const { ListConfirmationAlternativeSources } = await import('../../../bindings/audit-system/backend/app/workbench')
  sources.value = await ListConfirmationAlternativeSources(props.projectId, batchId.value, offset)
  sourceOffset.value = offset
}

async function fetchTasks(offset: number) {
  const { ListConfirmationAlternativeTasks } = await import('../../../bindings/audit-system/backend/app/workbench')
  tasks.value = await ListConfirmationAlternativeTasks(props.projectId, batchId.value, offset)
  taskOffset.value = offset
}

function initialize() {
  return run(async () => {
    const { ListConfirmationBatches } = await import('../../../bindings/audit-system/backend/app/workbench')
    batches.value = (await ListConfirmationBatches(props.projectId)).filter(batch => batch.lockedAt)
    batchId.value = batches.value.find(batch => batch.id === (batchId.value || props.initialBatchId))?.id ?? batches.value[0]?.id ?? 0
    if (batchId.value) await Promise.all([fetchSources(0), fetchTasks(0)])
  })
}

function chooseBatch(id: number) {
  batchId.value = id
  sources.value = undefined
  tasks.value = undefined
  return run(async () => { await Promise.all([fetchSources(0), fetchTasks(0)]) })
}

function openSource(row: ConfirmationAlternativeSource) {
  source.value = row
  task.value = undefined
  plan.value = { ...newPlan(), letterId: row.letterId }
  openDrawer()
}

function openTask(row: ConfirmationAlternativeTask) {
  source.value = undefined
  task.value = row
  plan.value = { ...newPlan(), assertion: row.assertion, mustReply: row.mustReply, cause: row.cause, procedure: row.procedure, assignee: row.assignee, dueDate: row.dueDate }
  openDrawer()
  if (row.mustReply) void loadReviews(row.id)
}

function openDrawer() {
  baseline.value = JSON.stringify(plan.value)
  assessment.value = { reviewer: '', conclusion: '', evidence: '' }
  reviews.value = []
  editError.value = ''
  discard.value = false
  drawer.value?.showModal()
}

async function loadReviews(id: number) {
  const request = ++assessmentRequest
  try {
    const { ListConfirmationAlternativeReviews } = await import('../../../bindings/audit-system/backend/app/workbench')
    const result = await ListConfirmationAlternativeReviews(props.projectId, id)
    if (request === assessmentRequest) reviews.value = result
  } catch (failure) {
    if (request === assessmentRequest) editError.value = message(failure)
  }
}

function requestClose() {
  if (saving.value) return
  if (dirty.value) discard.value = true
  else drawer.value?.close()
}

async function savePlan() {
  if (saving.value) return
  saving.value = true
  editError.value = ''
  notice.value = ''
  try {
    const { CreateConfirmationAlternative, UpdateConfirmationAlternative } = await import('../../../bindings/audit-system/backend/app/workbench')
    if (task.value) {
      const { cause, procedure, assignee, dueDate } = plan.value
      await UpdateConfirmationAlternative(props.projectId, task.value.id, task.value.updatedAt, { cause, procedure, assignee, dueDate })
    } else {
      await CreateConfirmationAlternative(props.projectId, batchId.value, plan.value)
    }
    notice.value = task.value ? '任务安排已更新。' : '替代测试任务已建立。'
    drawer.value?.close()
    await run(() => fetchTasks(task.value ? taskOffset.value : 0))
  } catch (failure) {
    editError.value = message(failure)
  } finally {
    saving.value = false
  }
}

async function saveReview() {
  const current = task.value
  if (!current || saving.value) return
  if (planDirty.value) {
    editError.value = '请先保存最新的任务安排，再按该版本登记评估。'
    return
  }
  saving.value = true
  editError.value = ''
  notice.value = ''
  try {
    const { AddConfirmationAlternativeReview } = await import('../../../bindings/audit-system/backend/app/workbench')
    const { reviewer, conclusion, evidence } = assessment.value
    await AddConfirmationAlternativeReview(props.projectId, current.id, current.updatedAt, reviewer, conclusion, evidence)
    assessment.value = { reviewer: '', conclusion: '', evidence: '' }
    notice.value = '已记录负责人评估，仍须取得回函。'
    await Promise.all([loadReviews(current.id), run(() => fetchTasks(taskOffset.value))])
    task.value = tasks.value?.records.find(item => item.id === current.id) ?? current
  } catch (failure) {
    editError.value = message(failure)
  } finally {
    saving.value = false
  }
}

onMounted(initialize)
</script>

<template>
  <div class="org-workbench">
    <section class="panel alternatives-panel" aria-label="替代测试">
      <header class="alternatives-header">
        <div><h2>替代测试</h2><p>为未回函或回函可靠性存疑的对象安排进一步程序。</p></div>
        <AppSelect v-if="batches.length" :model-value="batchId" label="替代测试批次" :options="options" :disabled="busy" @update:model-value="chooseBatch" />
      </header>
      <p v-if="notice" class="alternatives-note" role="status">{{ notice }}</p>
      <p v-if="error" class="alternatives-note alternatives-error" role="alert">{{ error }} <button class="button" type="button" :disabled="busy" @click="initialize">重新加载</button></p>
      <p v-else-if="busy" class="alternatives-note" role="status">正在读取替代测试记录…</p>
      <p v-else-if="!batches.length" class="alternatives-note">请先锁定函证批次并登记函件收发。</p>
    </section>
    <section v-if="sources" class="panel alternatives-panel" aria-label="待安排对象">
      <header class="alternatives-header"><h3>待安排对象</h3></header>
      <div v-if="sources.records.length" class="table-scroll"><table>
        <thead><tr><th>函号</th><th>单位</th><th>对象</th><th>原函金额</th><th>触发原因</th><th>操作</th></tr></thead>
        <tbody><tr v-for="row in sources.records" :key="row.letterId">
          <td>{{ row.number }}</td><td>{{ row.unitName }}</td><td>{{ row.recipient }}</td><td>{{ row.balance }}</td>
          <td>{{ row.trigger }}<span v-if="row.returned"> · 已退回</span></td>
          <td><button type="button" class="button" :disabled="busy" :aria-label="'建立替代任务 ' + row.number" @click="openSource(row)">建立任务</button></td>
        </tr></tbody>
      </table></div>
      <p v-else class="alternatives-note">本批暂无未回函或可靠性存疑的已寄发函件。</p>
      <footer v-if="sourceOffset || sources.hasMore" class="alternatives-toolbar">
        <button type="button" class="button" :disabled="busy || sourceOffset === 0" @click="run(() => fetchSources(sourceOffset - pageSize))">上一页</button>
        <button type="button" class="button" :disabled="busy || !sources.hasMore" @click="run(() => fetchSources(sourceOffset + pageSize))">下一页</button>
      </footer>
    </section>
    <section v-if="tasks" class="panel alternatives-panel" aria-label="替代测试任务清单">
      <header class="alternatives-header"><h3>替代测试任务清单</h3></header>
      <div v-if="tasks.records.length" class="table-scroll"><table>
        <thead><tr><th>函号</th><th>单位／对象</th><th>认定</th><th>负责人</th><th>到期日</th><th>已覆盖／未覆盖</th><th>状态</th><th>操作</th></tr></thead>
        <tbody><tr v-for="row in tasks.records" :key="row.id">
          <td>{{ row.number }}</td><td>{{ row.unitName }}<small class="alternatives-line">{{ row.recipient }}</small></td><td>{{ row.assertion }}</td>
          <td>{{ row.assignee }}</td><td>{{ row.dueDate || '—' }}</td><td>{{ row.currency }} {{ row.covered }} / {{ row.uncovered }}</td>
          <td>{{ row.status }}<small v-if="row.mustReply" class="alternatives-line">必须回函</small></td>
          <td><button type="button" class="button" :disabled="busy" :aria-label="'打开任务 ' + row.number + ' ' + row.assertion" @click="openTask(row)">打开任务</button></td>
        </tr></tbody>
      </table></div>
      <p v-else class="alternatives-note">还没有替代测试任务。</p>
      <footer v-if="taskOffset || tasks.hasMore" class="alternatives-toolbar">
        <button type="button" class="button" :disabled="busy || taskOffset === 0" @click="run(() => fetchTasks(taskOffset - pageSize))">上一页</button>
        <button type="button" class="button" :disabled="busy || !tasks.hasMore" @click="run(() => fetchTasks(taskOffset + pageSize))">下一页</button>
      </footer>
    </section>

    <dialog ref="drawer" class="alternatives-drawer" :aria-labelledby="drawerTitle" @keydown.esc.stop @cancel.prevent="requestClose" @click.self="requestClose" @close="assessmentRequest++">
      <div v-if="source || task" class="alternatives-drawer-layout">
        <header class="alternatives-header altern-drawer-header">
          <div><h2 :id="drawerTitle">{{ task ? '替代测试任务' : '建立替代测试任务' }}</h2>
            <p>{{ task?.number ?? source?.number }} · {{ task?.recipient ?? source?.recipient }} · {{ task?.trigger ?? source?.trigger }}</p>
          </div>
          <button type="button" class="icon-button" aria-label="关闭替代任务" autofocus :disabled="saving" @click="requestClose"><Close :size="18" /></button>
        </header>
        <div class="alternatives-content">
          <form class="alternatives-form" @submit.prevent="savePlan">
            <h3>任务安排</h3>
            <div class="alternatives-fields">
              <div v-if="!task" class="alternatives-field">
                <span>认定</span>
                <AppSelect v-model="plan.assertion" label="审计认定" :options="assertions" :disabled="saving" :menu-target="drawer" full-width />
              </div>
              <label v-else class="alternatives-field">审计认定<input :value="task.assertion" readonly></label>
              <label class="alternatives-field">任务负责人<input v-model.trim="plan.assignee" :disabled="saving" required></label>
              <label class="alternatives-field">任务到期日<input v-model="plan.dueDate" type="date" :disabled="saving"></label>
            </div>
            <label class="alternatives-field">未回或存疑原因<textarea v-model.trim="plan.cause" rows="2" :disabled="saving" required></textarea></label>
            <label class="alternatives-field">拟执行程序<textarea v-model.trim="plan.procedure" rows="2" :disabled="saving" required></textarea></label>
            <label v-if="!task" class="alternatives-check"><input v-model="plan.mustReply" type="checkbox" :disabled="saving">必须取得积极式回函</label>
            <p v-else-if="task.mustReply" class="alternatives-flag">{{ task.status }}。覆盖金额全额也须单独处理回函要求。</p>
            <button type="submit" class="button strong" :disabled="saving || (Boolean(task) && !planDirty)">{{ task ? '保存任务安排' : '创建任务' }}</button>
          </form>
          <form v-if="task?.mustReply" class="alternatives-form alternatives-review" @submit.prevent="saveReview">
            <h3>负责人评估</h3>
            <div class="alternatives-fields">
              <label class="alternatives-field">评估负责人<input v-model.trim="assessment.reviewer" :disabled="saving" required></label>
              <label class="alternatives-field">评估依据<input v-model.trim="assessment.evidence" :disabled="saving" required></label>
            </div>
            <label class="alternatives-field">评估结论及后续行动<textarea v-model.trim="assessment.conclusion" rows="2" :disabled="saving" required></textarea></label>
            <button type="submit" class="button" :disabled="saving">登记评估</button>
          </form>
          <section v-if="reviews.length" class="alternatives-review" aria-label="评估历史">
            <h3>评估历史</h3>
            <ol>
              <li v-for="review in reviews" :key="review.id">
                <strong>{{ review.reviewer }} · {{ new Date(review.createdAt).toLocaleString('zh-CN') }}</strong>
                <p>{{ review.conclusion }}</p><p>依据 {{ review.evidence }}</p>
              </li>
            </ol>
          </section>
        </div>
        <footer class="alternatives-footer">
          <p v-if="editError" class="alternatives-error" role="alert">{{ editError }}</p>
          <p v-if="notice" role="status">{{ notice }}</p>
          <div v-if="discard" class="alternatives-actions">
            <span>还有未保存的修改。</span>
            <button type="button" class="button" :disabled="saving" @click="discard = false">继续编辑</button>
            <button type="button" class="button" :disabled="saving" @click="drawer?.close()">放弃修改</button>
          </div>
        </footer>
      </div>
    </dialog>
  </div>
</template>

<style scoped>
.alternatives-panel { min-width: 0; }
.alternatives-header, .alternatives-toolbar, .alternatives-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.alternatives-header { justify-content: space-between; padding: 12px 18px; }
.alternatives-header p { margin: 4px 0 0; font-size: 12px; color: var(--muted); }
.alternatives-toolbar, .alternatives-note { margin: 0; padding: 8px 18px; font-size: 12px; color: var(--muted); }
.alternatives-error { color: #a12d32; }
.alternatives-line { display: block; color: var(--muted); font-size: 11px; }
.alternatives-drawer { position: fixed; inset: 0 0 0 auto; width: min(600px, 100vw); max-width: 100vw; height: 100dvh; max-height: 100dvh; margin: 0; padding: 0; border: 0; border-left: 1px solid var(--line); background: var(--surface); color: var(--text); overflow: visible; box-shadow: -8px 0 26px #18263721; }
.alternatives-drawer::backdrop { background: #18263740; }
.alternatives-drawer-layout { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; height: 100%; }
.altern-drawer-header { border-bottom: 1px solid var(--line); }
.alternatives-content { display: grid; align-content: start; gap: 10px; min-height: 0; padding: 12px 18px; overflow: auto; overscroll-behavior: contain; }
.alternatives-form { display: grid; gap: 7px; }
.alternatives-form > .button { justify-self: start; }
.alternatives-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(145px, 1fr)); gap: 8px; }
.alternatives-field { display: grid; min-width: 0; gap: 4px; color: var(--text-secondary); font-size: 12px; }
.alternatives-field input, .alternatives-field textarea { box-sizing: border-box; min-width: 0; min-height: 30px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.alternatives-field input[readonly] { color: var(--muted); background: var(--hover); }
.alternatives-field textarea { resize: vertical; }
.alternatives-check { display: flex; gap: 6px; align-items: center; font-size: 12px; }
.alternatives-check input { accent-color: var(--accent); }
.alternatives-flag { margin: 0; padding: 7px 8px; border-radius: 6px; background: #fff7ed; color: #88420d; font-size: 12px; }
.alternatives-review { padding-top: 10px; border-top: 1px solid var(--line); }
.alternatives-review ol { list-style: none; padding: 0; margin: 5px 0 0; }
.alternatives-review li { padding: 7px 0; border-bottom: 1px solid var(--line-soft); }
.alternatives-review li p, .alternatives-footer p { margin: 3px 0 0; overflow-wrap: anywhere; font-size: 12px; }
.alternatives-footer { display: grid; gap: 8px; padding: 10px 18px; border-top: 1px solid var(--line); font-size: 12px; }
.alternatives-footer .alternatives-actions { justify-content: flex-end; }
</style>

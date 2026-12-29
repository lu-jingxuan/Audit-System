<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue'
import { Close } from '../../icons/keyline'
import AppSelect from '../../components/AppSelect.vue'
import type { ConfirmationBatch, ConfirmationLetter, ConfirmationLetterPage, ConfirmationVerificationPage } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; initialBatchId?: number }>()
const emit = defineEmits<{ tracking: [batchId: number] }>()
const batches = ref<ConfirmationBatch[]>([])
const batchId = ref(0)
const candidates = ref<ConfirmationVerificationPage>()
const letters = ref<ConfirmationLetterPage>()
const candidateOffset = ref(0)
const letterOffset = ref(0)
const checked = ref<number[]>([])
const template = ref('auto')
const active = ref<ConfirmationLetter>()
const preview = ref<HTMLDialogElement>()
const titleId = useId()
const busy = ref(false)
const error = ref('')
const previewError = ref('')
const notice = ref('')
const previewNotice = ref('')
const reissueKey = ref('')
const pageSize = 100

const options = computed(() => batches.value.map(batch => ({ value: batch.id, label: batch.name + ' · ' + batch.cutoff })))
const templates = [{ value: 'auto', label: '按对象类型匹配模板' }, { value: 'bank', label: '银行询证函' }, { value: 'trade', label: '往来询证函' }]
const candidateIDs = computed(() => candidates.value?.records.map(row => row.candidate.id) ?? [])
const allChecked = computed(() => candidateIDs.value.length > 0 && candidateIDs.value.every(id => checked.value.includes(id)))

function message(failure: unknown) {
  const text = failure instanceof Error ? failure.message : String(failure)
  return /[\u4e00-\u9fff]/.test(text) ? text : '函件草稿操作失败，请重试。'
}

async function run(task: () => Promise<void>, inPreview = false) {
  if (busy.value) return
  busy.value = true
  const target = inPreview ? previewError : error
  target.value = ''
  try {
    await task()
  } catch (failure) {
    target.value = message(failure)
  } finally {
    busy.value = false
  }
}

async function fetchCandidates(from: number) {
  const { ListConfirmationVerification } = await import('../../../bindings/audit-system/backend/app/workbench')
  candidates.value = await ListConfirmationVerification(props.projectId, batchId.value, '', '已核验', from)
  candidateOffset.value = from
  checked.value = []
}

async function fetchLetters(from: number) {
  const { ListConfirmationLetters } = await import('../../../bindings/audit-system/backend/app/workbench')
  letters.value = await ListConfirmationLetters(props.projectId, batchId.value, from)
  letterOffset.value = from
}

function load() {
  return run(async () => {
    const { ListConfirmationBatches } = await import('../../../bindings/audit-system/backend/app/workbench')
    batches.value = (await ListConfirmationBatches(props.projectId)).filter(batch => batch.lockedAt)
    batchId.value = batches.value.find(batch => batch.id === (batchId.value || props.initialBatchId))?.id ?? batches.value[0]?.id ?? 0
    if (batchId.value) await Promise.all([fetchCandidates(0), fetchLetters(0)])
  })
}

function chooseBatch(id: number) {
  batchId.value = id
  candidates.value = undefined
  letters.value = undefined
  checked.value = []
  notice.value = ''
  return run(async () => { await Promise.all([fetchCandidates(0), fetchLetters(0)]) })
}

function selectPage(event: Event) {
  checked.value = (event.target as HTMLInputElement).checked ? candidateIDs.value.slice() : []
}

function open(letter: ConfirmationLetter) {
  active.value = letter
  previewError.value = ''
  previewNotice.value = ''
  reissueKey.value = ''
  preview.value?.showModal()
}

function create() {
  return run(async () => {
    notice.value = ''
    const { CreateConfirmationLetters, GetConfirmationLetter } = await import('../../../bindings/audit-system/backend/app/workbench')
    const ids = await CreateConfirmationLetters(props.projectId, batchId.value, checked.value, template.value)
    checked.value = []
    notice.value = '已打开或生成 ' + ids.length + ' 份函件草稿。'
    await fetchLetters(0)
    if (ids.length === 1) open(await GetConfirmationLetter(props.projectId, ids[0]))
  })
}

function saveWord() {
  const letter = active.value
  if (!letter) return
  return run(async () => {
    previewNotice.value = ''
    const { ExportConfirmationLetter } = await import('../../../bindings/audit-system/backend/app/workbench')
    if (await ExportConfirmationLetter(props.projectId, letter.id)) previewNotice.value = 'Word 草稿已保存。'
  }, true)
}

function askReissue() {
  reissueKey.value = Array.from(crypto.getRandomValues(new Uint32Array(4)), chunk => chunk.toString(16).padStart(8, '0')).join('')
}

function reissue() {
  const letter = active.value
  if (!letter || !reissueKey.value) return
  return run(async () => {
    const { ReissueConfirmationLetter, GetConfirmationLetter } = await import('../../../bindings/audit-system/backend/app/workbench')
    const id = await ReissueConfirmationLetter(props.projectId, letter.id, reissueKey.value)
    active.value = await GetConfirmationLetter(props.projectId, id)
    reissueKey.value = ''
    previewNotice.value = '已建立带独立函号的补发草稿。'
    await fetchLetters(0)
  }, true)
}

onMounted(load)
</script>

<template>
  <div class="org-workbench">
    <section class="panel letters-panel" aria-label="函件草稿">
      <header class="letters-header">
        <div><h2>函件草稿</h2><p>从已通过信息核验的对象生成询证函。</p></div>
        <AppSelect v-if="batches.length" :model-value="batchId" label="函件草稿批次" :options="options" :disabled="busy" @update:model-value="chooseBatch" />
      </header>
      <p v-if="notice" class="letters-note" role="status">{{ notice }}</p>
      <p v-if="error" class="letters-note letters-error" role="alert">{{ error }} <button type="button" class="button" :disabled="busy" @click="load">重新加载</button></p>
      <p v-else-if="busy" class="letters-note" role="status">正在处理函件草稿…</p>
      <p v-else-if="!batches.length" class="letters-note">请先锁定函证批次并完成信息核验。</p>
    </section>

    <section v-if="candidates" class="panel letters-panel" aria-label="通过核验的函证对象">
      <header class="letters-header">
        <h3>已核验对象</h3>
        <div class="letters-actions">
          <AppSelect v-model="template" label="询证函模板" :disabled="busy" :options="templates" />
          <button class="button strong" type="button" :disabled="busy || !checked.length" @click="create">生成所选草稿</button>
        </div>
      </header>
      <div v-if="candidates.records.length" class="table-scroll"><table>
        <thead><tr><th><input type="checkbox" aria-label="勾选本页核验对象" :checked="allChecked" :disabled="busy" @change="selectPage"></th><th>单位</th><th>对象</th><th>类型</th><th>账户／科目</th><th>金额</th></tr></thead>
        <tbody><tr v-for="row in candidates.records" :key="row.candidate.id">
          <td><input v-model="checked" type="checkbox" :value="row.candidate.id" :aria-label="'选择 ' + row.fields.recipient + ' ' + row.candidate.account" :disabled="busy"></td>
          <td>{{ row.candidate.unitName }}</td><td>{{ row.fields.recipient }}</td><td>{{ row.candidate.kind }}</td><td>{{ row.candidate.account }}</td><td>{{ row.candidate.currency }} {{ row.candidate.balance }}</td>
        </tr></tbody>
      </table></div>
      <p v-else class="letters-note">本批暂无可生成草稿的对象。</p>
      <footer v-if="candidateOffset || candidates.total > pageSize" class="letters-page">
        <button type="button" class="button" :disabled="busy || candidateOffset === 0" @click="run(() => fetchCandidates(candidateOffset - pageSize))">上一页</button>
        <button type="button" class="button" :disabled="busy || candidateOffset + pageSize >= candidates.total" @click="run(() => fetchCandidates(candidateOffset + pageSize))">下一页</button>
      </footer>
    </section>

    <section v-if="letters" class="panel letters-panel" aria-label="已保存函件草稿">
      <header class="letters-header">
        <h3>已保存草稿</h3>
        <button v-if="letters.records.length" type="button" class="button" :disabled="busy" @click="emit('tracking', batchId)">前往收发跟踪</button>
      </header>
      <div v-if="letters.records.length" class="table-scroll"><table>
        <thead><tr><th>函号</th><th>单位</th><th>收件对象</th><th>函种</th><th>关联原函</th><th>操作</th></tr></thead>
        <tbody><tr v-for="letter in letters.records" :key="letter.id">
          <td>{{ letter.number }}</td><td>{{ letter.snapshot.unitName }}</td><td>{{ letter.snapshot.recipient }}</td><td>{{ letter.snapshot.kind }}</td><td>{{ letter.originalNumber || '—' }}</td>
          <td><button type="button" class="button" :disabled="busy" :aria-label="'预览 ' + letter.number" @click="open(letter)">预览</button></td>
        </tr></tbody>
      </table></div>
      <p v-else class="letters-note">本批暂无已保存的函件。</p>
      <footer v-if="letterOffset || letters.hasMore" class="letters-page">
        <button type="button" class="button" :disabled="busy || letterOffset === 0" @click="run(() => fetchLetters(letterOffset - pageSize))">上一页</button>
        <button type="button" class="button" :disabled="busy || !letters.hasMore" @click="run(() => fetchLetters(letterOffset + pageSize))">下一页</button>
      </footer>
    </section>

    <dialog ref="preview" class="letter-preview" :aria-labelledby="titleId" @cancel="busy && $event.preventDefault()" @keydown.esc.stop>
      <div v-if="active" class="letter-preview-layout">
        <header class="letters-header letter-preview-header">
          <div><h2 :id="titleId">函件预览</h2><p>{{ active.number }}</p></div>
          <button type="button" class="icon-button" :disabled="busy" aria-label="关闭函件预览" autofocus @click="preview?.close()"><Close :size="18" /></button>
        </header>
        <div class="letter-paper-scroll">
          <article class="letter-paper">
            <h2>{{ active.snapshot.title }}</h2>
            <p>致 {{ active.snapshot.recipient }}</p>
            <p>{{ active.snapshot.introduction }}</p>
            <dl>
              <div v-for="field in active.snapshot.fields" :key="field.label"><dt>{{ field.label }}</dt><dd>{{ field.value }}</dd></div>
            </dl>
            <p>{{ active.snapshot.reply }}</p>
            <p class="letter-signature">{{ active.snapshot.signature }}</p>
          </article>
        </div>
        <footer class="letter-preview-footer">
          <p v-if="previewError" class="letters-error" role="alert">{{ previewError }}</p>
          <p v-if="previewNotice" role="status">{{ previewNotice }}</p>
          <div v-if="reissueKey" class="letters-actions">
            <p>为该对象生成新函号，并关联原函？</p>
            <button class="button" type="button" :disabled="busy" @click="reissueKey = ''">取消</button>
            <button class="button strong" type="button" :disabled="busy" @click="reissue">确认生成</button>
          </div>
          <div v-else class="letters-actions">
            <button class="button" type="button" :disabled="busy" @click="askReissue">新建补发草稿</button>
            <button class="button strong" type="button" :disabled="busy" @click="saveWord">导出 Word</button>
          </div>
        </footer>
      </div>
    </dialog>
  </div>
</template>

<style scoped>
.letters-panel { min-width: 0; }
.letters-header, .letters-actions, .letters-page { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.letters-header { justify-content: space-between; padding: 12px 18px; }
.letters-header p { margin: 4px 0 0; color: var(--muted); font-size: 12px; }
.letters-note, .letters-page { margin: 0; padding: 8px 18px; color: var(--muted); font-size: 12px; }
.letters-error { color: #a12d32; }
.letters-panel input[type="checkbox"] { accent-color: var(--accent); }
.letter-preview { width: min(790px, calc(100vw - 32px)); height: min(810px, calc(100dvh - 40px)); max-width: none; max-height: none; padding: 0; border: 1px solid var(--line); border-radius: 9px; overflow: hidden; background: var(--surface); color: var(--text); box-shadow: 0 10px 32px #18263735; }
.letter-preview::backdrop { background: #18263755; }
.letter-preview-layout { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; height: 100%; }
.letter-preview-header { border-bottom: 1px solid var(--line); }
.letter-paper-scroll { overflow: auto; overscroll-behavior: contain; background: var(--chrome); padding: 18px; }
.letter-paper { max-width: 640px; margin: auto; padding: clamp(16px, 4vw, 38px); border: 1px solid var(--line); background: var(--surface); color: #141414; font: 14px/1.55 "Times New Roman", "SimSun", serif; white-space: pre-wrap; overflow-wrap: anywhere; }
.letter-paper h2 { margin: 0 0 13px; text-align: center; font-size: 22px; }
.letter-paper p { margin: 0 0 9px; }
.letter-paper dl { margin: 12px 0; border: 1px solid #d9d9d9; }
.letter-paper dl > div { display: grid; grid-template-columns: minmax(90px, 25%) minmax(0, 1fr); }
.letter-paper dl > div + div { border-top: 1px solid #d9d9d9; }
.letter-paper dt, .letter-paper dd { margin: 0; padding: 4px 7px; }
.letter-paper dt { border-inline-end: 1px solid #d9d9d9; }
.letter-paper .letter-signature { margin-top: 42px; padding-top: 4px; border-top: 1px solid #666; width: fit-content; }
.letter-preview-footer { display: grid; gap: 7px; padding: 10px 18px; border-top: 1px solid var(--line); font-size: 12px; }
.letter-preview-footer p { margin: 0; }
.letter-preview-footer .letters-actions { justify-content: flex-end; }
</style>

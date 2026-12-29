<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { Close } from '../../icons/keyline'
import SampleInspectionForm from './SampleInspectionForm.vue'
import VoucherDetailDialog from './VoucherDetailDialog.vue'
import type { LargeVoucherSample, SampleInspection } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{
  projectId: number
  runId: number
  total: number
  loadSample: (index: number) => Promise<LargeVoucherSample>
}>()
const emit = defineEmits<{ updated: [sample: LargeVoucherSample] }>()
const drawer = ref<HTMLDialogElement>()
const content = ref<HTMLElement>()
const keepEditing = ref<HTMLButtonElement>()
const detail = ref<InstanceType<typeof VoucherDetailDialog>>()
const inspection = ref<InstanceType<typeof SampleInspectionForm>>()
const titleId = useId()
const position = ref(0)
const sample = ref<LargeVoucherSample>()
const note = ref('')
const loading = ref(false)
const savingNote = ref(false)
const pending = ref<number | 'close'>()
const message = ref('')
const error = ref('')
const noteDirty = computed(() => Boolean(sample.value && note.value.trim() !== sample.value.note))
const dirty = computed(() => noteDirty.value || Boolean(inspection.value?.dirty))
const busy = computed(() => loading.value || savingNote.value || Boolean(inspection.value?.busy))
let trigger: HTMLButtonElement | undefined

watch(dirty, changed => {
  if (!changed) pending.value = undefined
})

async function showSample(index: number) {
  loading.value = true
  message.value = ''
  error.value = ''
  try {
    const next = await props.loadSample(index)
    sample.value = { ...next }
    note.value = next.note
    position.value = index
    if (content.value) content.value.scrollTop = 0
  } catch {
    error.value = '无法读取该凭证，请重试。'
  } finally {
    loading.value = false
  }
}

function open(index: number, event: MouseEvent) {
  if (!drawer.value || drawer.value.open) return
  if (event.currentTarget instanceof HTMLButtonElement) trigger = event.currentTarget
  sample.value = undefined
  position.value = index
  drawer.value.showModal()
  void showSample(index)
}

function onClose() {
  pending.value = undefined
  trigger?.focus({ preventScroll: true })
  trigger = undefined
}

function move(target: number | 'close') {
  if (busy.value) return
  if (target === 'close') drawer.value?.close()
  else if (target >= 0 && target < props.total) void showSample(target)
}

function requestMove(target: number | 'close') {
  if (busy.value) return
  if (dirty.value) {
    pending.value = target
    void nextTick(() => keepEditing.value?.focus())
    return
  }
  move(target)
}

function discardChanges() {
  const target = pending.value
  pending.value = undefined
  if (target !== undefined) move(target)
}

function onCancel() {
  if (pending.value !== undefined) pending.value = undefined
  else requestMove('close')
}

async function saveNote() {
  const current = sample.value
  if (!current || !noteDirty.value || busy.value) return
  const value = note.value.trim()
  savingNote.value = true
  error.value = ''
  message.value = ''
  try {
    const { SaveLargeSampleNote } = await import('../../../bindings/audit-system/backend/app/workbench')
    current.noteAt = await SaveLargeSampleNote(props.projectId, props.runId, current.id, current.noteAt, value)
    current.note = value
    note.value = value
    emit('updated', current)
    message.value = '核查备注已保存。'
  } catch (failure) {
    const reason = failure instanceof Error ? failure.message : String(failure)
    error.value = /[\u4e00-\u9fff]/.test(reason) ? reason : '核查备注保存失败，请重试。'
  } finally {
    savingNote.value = false
  }
}

function inspectionSaved(sampleId: number, record: SampleInspection) {
  if (!sample.value || sample.value.id !== sampleId) return
  sample.value.inspection = record
  emit('updated', sample.value)
  message.value = '检查记录已保存。'
}

function viewVoucher(event: MouseEvent) {
  const current = sample.value
  if (current?.hits[0]) void detail.value?.open(current.hits[0], current, event)
}

defineExpose({ open })
</script>

<template>
  <dialog ref="drawer" class="review-drawer" :aria-labelledby="titleId" @cancel.prevent="onCancel" @keydown.esc.stop @click.self="requestMove('close')" @wheel.self.prevent>
    <div class="review-layout">
      <header class="review-header">
        <div class="review-title">
          <h2 :id="titleId">{{ sample ? '核查凭证 · ' + sample.voucherNo : '核查凭证' }}</h2>
          <p v-if="sample">{{ sample.unitName }} · {{ sample.voucherDate }} · {{ sample.ledgerCode }}</p>
        </div>
        <button class="icon-button" type="button" aria-label="关闭核查" autofocus :disabled="busy" @click="requestMove('close')"><Close :size="18" /></button>
        <div class="review-toolbar">
          <span>{{ position + 1 }} / {{ total }} 张</span>
          <span v-if="sample" class="review-status">{{ sample.inspection?.status ?? '待查' }}</span>
          <button class="button" type="button" :disabled="!sample?.hits.length || loading" @click="viewVoucher">查看整张凭证</button>
        </div>
      </header>

      <div ref="content" class="review-content">
        <p v-if="loading" class="review-feedback" role="status">正在读取样本…</p>
        <button v-else-if="!sample && error" class="button review-retry" type="button" @click="showSample(position)">重新读取</button>
        <template v-if="sample">
          <form class="review-note" @submit.prevent="saveNote">
            <label>核查备注<textarea v-model="note" rows="3" :disabled="busy"></textarea></label>
          </form>
          <SampleInspectionForm :key="sample.id" ref="inspection" :project-id="projectId" :run-id="runId" :sample="sample" :menu-target="drawer" @saved="inspectionSaved" />
        </template>
      </div>

      <footer class="review-footer">
        <p v-if="error || inspection?.saveError" class="review-feedback review-error" role="alert">{{ error || inspection?.saveError }}</p>
        <p v-else-if="message" class="review-feedback" role="status">{{ message }}</p>
        <div v-if="pending !== undefined" class="review-prompt" role="group" aria-label="未保存修改">
          <p>还有未保存的修改。可以先保存，或放弃修改后{{ pending === 'close' ? '关闭抽屉' : '切换凭证' }}。</p>
          <div>
            <button ref="keepEditing" class="button" type="button" @click="pending = undefined">继续编辑</button>
            <button class="button review-error" type="button" :disabled="busy" @click="discardChanges">放弃修改</button>
          </div>
        </div>
        <div class="review-actions">
          <div>
            <button class="button" type="button" :disabled="busy || pending !== undefined || position === 0" @click="requestMove(position - 1)">上一张</button>
            <button class="button" type="button" :disabled="busy || pending !== undefined || position + 1 >= total" @click="requestMove(position + 1)">下一张</button>
          </div>
          <div v-if="sample">
            <button class="button" type="button" :disabled="busy || !noteDirty" @click="saveNote">{{ savingNote ? '正在保存…' : '保存备注' }}</button>
            <button class="button strong" type="button" :disabled="busy || !inspection?.canSave" @click="inspection?.requestSave()">{{ inspection?.busy ? '正在保存…' : '保存检查记录' }}</button>
          </div>
        </div>
      </footer>
    </div>
  </dialog>
  <VoucherDetailDialog ref="detail" :project-id="projectId" />
</template>

<style scoped>
.review-drawer {
  position: fixed;
  inset: 0 0 0 auto;
  width: min(590px, 100vw);
  height: 100dvh;
  max-width: 100vw;
  max-height: 100dvh;
  margin: 0;
  padding: 0;
  border: 0;
  border-left: 1px solid var(--line);
  background: var(--surface);
  color: var(--text);
  overflow: visible;
  box-shadow: -8px 0 26px #18263721;
}
.review-drawer::backdrop { background: #18263740; }

@media (prefers-reduced-motion: no-preference) {
  @supports (transition-behavior: allow-discrete) {
    .review-drawer {
      opacity: 0;
      transform: translateX(32px);
      transition:
        opacity 150ms ease-in,
        transform 150ms ease-in,
        display 150ms allow-discrete,
        overlay 150ms allow-discrete;
    }

    .review-drawer[open] {
      opacity: 1;
      transform: none;
      transition-duration: 190ms;
      transition-timing-function: ease-out;
    }

    .review-drawer::backdrop {
      background-color: transparent;
      transition:
        background-color 150ms ease-in,
        display 150ms allow-discrete,
        overlay 150ms allow-discrete;
    }

    .review-drawer[open]::backdrop {
      background-color: #18263740;
      transition-duration: 190ms;
      transition-timing-function: ease-out;
    }

    @starting-style {
      .review-drawer[open] {
        opacity: 0;
        transform: translateX(32px);
      }

      .review-drawer[open]::backdrop { background-color: transparent; }
    }
  }
}
.review-layout { height: 100%; display: grid; grid-template-rows: auto minmax(0, 1fr) auto; }
.review-header { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 8px; padding: 13px 16px; border-bottom: 1px solid var(--line); }
.review-title h2 { margin: 0; font-size: 15px; overflow-wrap: anywhere; }
.review-title p, .review-toolbar { color: var(--muted); font-size: 12px; }
.review-title p { margin-top: 4px; overflow-wrap: anywhere; }
.review-toolbar { grid-column: 1 / -1; display: flex; align-items: center; flex-wrap: wrap; gap: 7px; }
.review-toolbar .button { margin-inline-start: auto; }
.review-status { padding: 3px 7px; border-radius: 4px; color: var(--text-secondary); background: var(--hover); }
.review-content { min-height: 0; overflow: auto; overscroll-behavior: contain; scrollbar-color: #c3c8d1 transparent; scrollbar-width: thin; }
.review-note { padding: 12px 15px; }
.review-note label { display: grid; gap: 4px; font-size: 12px; color: var(--text-secondary); }
.review-note textarea { box-sizing: border-box; width: 100%; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; resize: vertical; }
.review-footer { display: grid; gap: 8px; padding: 10px 15px; border-top: 1px solid var(--line); }
.review-actions { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 8px; }
.review-actions > div, .review-prompt > div { display: flex; gap: 6px; flex-wrap: wrap; }
.review-feedback, .review-prompt p { margin: 0; color: var(--text-secondary); font-size: 12px; }
.review-content .review-feedback, .review-retry { margin: 12px 15px; }
.review-footer .review-error { color: #a12d32; }
.review-prompt { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 7px; padding: 8px; border: 1px solid var(--line); border-radius: 6px; background: var(--hover); }
</style>

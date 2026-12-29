<script setup lang="ts">
import { ref, useId } from 'vue'

const props = defineProps<{
  label: string
  recordId: number
  recordName: string
  description?: string
  remove: (id: number) => Promise<void>
  disabled?: boolean
}>()

const dialog = ref<HTMLDialogElement>()
const titleId = useId()
const descriptionId = useId()
const target = ref<{ id: number; name: string }>()
const busy = ref(false)
const error = ref('')

function open() {
  if (props.disabled || !props.recordId) return
  target.value = { id: props.recordId, name: props.recordName }
  error.value = ''
  dialog.value?.showModal()
}

async function confirm() {
  if (!target.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await props.remove(target.value.id)
    dialog.value?.close()
  } catch (failure) {
    const message = failure instanceof Error ? failure.message : String(failure)
    error.value = /[\u4e00-\u9fff]/.test(message) ? message : '删除失败，请重试。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <button class="button delete-record" type="button" :disabled="disabled || busy" @click="open">{{ label }}</button>
  <dialog ref="dialog" class="delete-record-dialog" :aria-labelledby="titleId" :aria-describedby="descriptionId" @cancel="busy && $event.preventDefault()" @keydown.esc.stop>
    <form @submit.prevent="confirm">
      <h3 :id="titleId">{{ label }}？</h3>
      <p>{{ target?.name }}</p>
      <p :id="descriptionId">{{ description ?? '删除后无法恢复。' }}</p>
      <p v-if="error" class="delete-record-error" role="alert">{{ error }}</p>
      <div class="delete-record-actions">
        <button class="button" type="button" :disabled="busy" autofocus @click="dialog?.close()">取消</button>
        <button class="button delete-record-confirm" type="submit" :disabled="busy">{{ busy ? '正在删除…' : '确认删除' }}</button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.delete-record { color: #a12d32; }
.delete-record-dialog { width: min(410px, calc(100vw - 32px)); padding: 0; border: 1px solid var(--line); border-radius: 9px; background: var(--surface); color: var(--text); box-shadow: 0 10px 32px #18263735; }
.delete-record-dialog::backdrop { background: #18263755; }
.delete-record-dialog form { display: grid; gap: 9px; padding: 16px; }
.delete-record-dialog p { margin: 0; font-size: 12px; overflow-wrap: anywhere; }
.delete-record-error { color: #a12d32; }
.delete-record-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 7px; margin-top: 4px; }
.delete-record-confirm { color: #fff; background: #a12d32; border-color: #a12d32; }
.delete-record-confirm:hover:not(:disabled) { color: #fff; background: #852329; border-color: #852329; }
</style>

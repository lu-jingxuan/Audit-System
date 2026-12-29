<script setup lang="ts">
import { ref, useId } from 'vue'
import { Folder } from '../icons/keyline'

defineProps<{ label: string; file?: File; disabled?: boolean }>()
const emit = defineEmits<{ select: [file: File] }>()
const input = ref<HTMLInputElement>()
const fileNameId = useId()
const helpId = useId()

function choose(event: Event) {
  const picker = event.target as HTMLInputElement
  const selected = picker.files?.[0]
  if (!selected) return
  picker.value = ''
  emit('select', selected)
}
</script>

<template>
  <div class="import-file-picker">
    <span class="import-file-label">{{ label }}</span>
    <div class="import-file-control">
      <button
        type="button" class="button import-file-button" :disabled="disabled"
        :aria-label="'选择文件：' + label" :aria-describedby="fileNameId + ' ' + helpId"
        @click="input?.click()"
      >
        <Folder :size="14" aria-hidden="true" />选择文件
      </button>
      <span :id="fileNameId" class="import-file-name" :class="{ 'has-file': file }" :title="file?.name" aria-live="polite">{{ file?.name ?? '未选择文件' }}</span>
    </div>
    <input ref="input" type="file" hidden :disabled="disabled" accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" @change="choose">
    <small :id="helpId" class="import-file-help">CSV UTF-8 或 XLSX 首表，单个文件最大 10 MB。</small>
  </div>
</template>

<style scoped>
.import-file-picker { display: grid; gap: 5px; min-width: 0; font-size: 12px; }
.import-file-label { color: var(--text-secondary); }
.import-file-control {
  display: flex;
  align-items: stretch;
  min-width: 0;
  min-height: 32px;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: var(--surface);
}
.import-file-control .import-file-button {
  flex: none;
  align-self: stretch;
  height: auto;
  min-height: 30px;
  border: 0;
  border-inline-end: 1px solid var(--line);
  border-radius: 5px 0 0 5px;
  background: var(--hover);
  white-space: nowrap;
}
.import-file-control .import-file-button:hover:not(:disabled) { color: var(--accent); background: var(--accent-soft); }
.import-file-control .import-file-button:focus-visible { outline-offset: -2px; }
.import-file-name {
  align-self: center;
  min-width: 0;
  padding-inline: 9px;
  color: var(--muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.import-file-name.has-file { color: var(--text-secondary); }
.import-file-help { color: var(--muted); font-size: 12px; }
</style>

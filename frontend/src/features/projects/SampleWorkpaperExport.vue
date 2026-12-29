<script setup lang="ts">
import { onMounted, ref } from 'vue'
import type { LargeSampleRun, RandomSampleRun } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; runId: number }>()
const emit = defineEmits<{ saved: [count: number]; cancel: [] }>()
const groups = ref<{ label: string; runs: (LargeSampleRun | RandomSampleRun)[] }[]>([])
const selected = ref([props.runId])
const loading = ref(true)
const saving = ref(false)
const error = ref('')

onMounted(async () => {
  try {
    const { ListLargeSampleRuns, ListRandomSampleRuns } = await import('../../../bindings/audit-system/backend/app/workbench')
    const [large, random] = await Promise.all([ListLargeSampleRuns(props.projectId), ListRandomSampleRuns(props.projectId)])
    groups.value = [{ label: '大额抽凭', runs: large }, { label: '随机选样', runs: random }].filter(group => group.runs.length)
    selected.value = groups.value.some(group => group.runs.some(run => run.id === props.runId)) ? [props.runId] : []
  } catch {
    error.value = '已保存清单读取失败，请关闭后重试。'
  } finally {
    loading.value = false
  }
})

async function save() {
  if (saving.value || loading.value || !selected.value.length) return
  saving.value = true
  error.value = ''
  try {
    const { ExportSampleWorkpapers } = await import('../../../bindings/audit-system/backend/app/workbench')
    const count = await ExportSampleWorkpapers(props.projectId, selected.value)
    if (count > 0) emit('saved', count)
  } catch (failure) {
    const message = failure instanceof Error ? failure.message : String(failure)
    error.value = /[\u4e00-\u9fff]/.test(message) ? message : '底稿生成失败，请重试。'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <form class="workpaper-export" aria-label="生成抽凭底稿" @submit.prevent="save">
    <h3>选择要纳入底稿的清单</h3>
    <p v-if="loading" role="status">正在读取已保存清单…</p>
    <div v-else class="workpaper-groups">
      <fieldset v-for="group in groups" :key="group.label" :disabled="saving">
        <legend>{{ group.label }}</legend>
        <label v-for="run in group.runs" :key="run.id">
          <input v-model="selected" type="checkbox" :value="run.id">
          <span>#{{ run.id }} · {{ run.criteria.reason }} · {{ 'total' in run ? run.total : run.criteria.count }} 张</span>
        </label>
      </fieldset>
    </div>
    <p v-if="error" class="workpaper-error" role="alert">{{ error }}</p>
    <div class="workpaper-actions">
      <button type="submit" class="button strong" :disabled="loading || saving || !selected.length">{{ saving ? '正在导出…' : '保存 Excel' }}</button>
      <button type="button" class="button" :disabled="saving" @click="emit('cancel')">取消</button>
    </div>
  </form>
</template>

<style scoped>
.workpaper-export { display: grid; gap: 10px; margin: 0 15px 10px; padding: 12px; border: 1px solid var(--line); border-radius: 6px; }
.workpaper-export p { font-size: 12px; color: var(--muted); }
.workpaper-export .workpaper-error { color: #a12d32; }
.workpaper-groups { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(220px, 100%), 1fr)); gap: 8px; }
.workpaper-groups fieldset { min-width: 0; max-height: 180px; overflow: auto; margin: 0; padding: 8px; border: 1px solid var(--line); border-radius: 6px; }
.workpaper-groups legend { padding: 0 4px; font-size: 12px; }
.workpaper-groups label { display: flex; align-items: start; gap: 6px; padding: 3px 0; font-size: 12px; color: var(--text-secondary); }
.workpaper-groups input { accent-color: var(--accent); }
.workpaper-groups span { overflow-wrap: anywhere; }
.workpaper-actions { display: flex; gap: 7px; }
</style>

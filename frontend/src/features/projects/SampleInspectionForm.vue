<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppSelect from '../../components/AppSelect.vue'
import type { LargeVoucherSample, SampleInspection, VoucherLine } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; runId: number; sample: LargeVoucherSample; menuTarget?: HTMLElement }>()
const emit = defineEmits<{ saved: [sampleId: number, inspection: SampleInspection] }>()
const current = props.sample.inspection
const form = ref<SampleInspection>(current ? {
  ...current,
  fileLines: [...current.fileLines],
  evidence: current.evidence.map(item => ({ ...item })),
} : {
  fileLines: props.sample.hits.map(hit => hit.fileLine),
  steps: '', examiner: '', date: '', conclusion: '', difference: '', followUp: '',
  evidence: [], status: '', updatedAt: '',
})
const editor = ref<HTMLFormElement>()
const baseline = ref(JSON.stringify(form.value))
const dirty = computed(() => JSON.stringify(form.value) !== baseline.value)
const lines = ref<VoucherLine[]>([])
const loading = ref(true)
const busy = ref(false)
const loadError = ref('')
const saveError = ref('')
const canSave = computed(() => dirty.value && !busy.value && !loading.value &&
  !loadError.value && form.value.fileLines.length > 0 && Boolean(form.value.conclusion))
const conclusions =['', '未见差异', '存在差异', '待确认'].map(value => ({ value, label: value || '选择检查结论' }))
const evidenceKinds = ['合同', '发票', '回单', '其他'].map(value => ({ value, label: value }))
const missingEvidence = computed(() => form.value.evidence.length === 0 ||
  form.value.evidence.some(item => item.missing || !item.reference.trim()))

onMounted(async () => {
  try {
    const { GetVoucherDetail } = await import('../../../bindings/audit-system/backend/app/workbench')
    lines.value = (await GetVoucherDetail(props.projectId, props.sample.batchId, props.sample.hits[0].fileLine)).lines
  } catch {
    loadError.value = '凭证分录读取失败，请关闭表单后重试。'
  } finally {
    loading.value = false
  }
})

async function save() {
  if (!canSave.value) return
  busy.value = true
  saveError.value = ''
  try {
    const { SaveSampleInspection } = await import('../../../bindings/audit-system/backend/app/workbench')
    const result = await SaveSampleInspection(props.projectId, props.runId, props.sample.id, form.value)
    form.value = result
    baseline.value = JSON.stringify(form.value)
    emit('saved', props.sample.id, result)
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    saveError.value = /[\u4e00-\u9fff]/.test(message) ? message : '检查记录保存失败，请重试。'
  } finally {
    busy.value = false
  }
}
function requestSave() {
  editor.value?.requestSubmit()
}

defineExpose({ busy, canSave, dirty, requestSave, saveError })
</script>

<template>
  <form ref="editor" class="inspection-form" @submit.prevent="save">
    <h4>逐笔检查记录</h4>
    <fieldset :disabled="busy">
      <legend>关联分录</legend>
      <p v-if="loading" role="status">正在读取凭证分录…</p>
      <p v-else-if="loadError" class="inspection-error" role="alert">{{ loadError }}</p>
      <div v-else class="inspection-lines">
        <label v-for="line in lines" :key="line.fileLine" class="inspection-checkbox">
          <input v-model="form.fileLines" type="checkbox" :value="line.fileLine">
          <span>分录 {{ line.ordinal }} · {{ line.accountCode }} · 文件第 {{ line.fileLine }} 行<span v-if="line.summary"> · {{ line.summary }}</span></span>
        </label>
      </div>
    </fieldset>

    <div class="inspection-fields">
      <label>执行人<input v-model.trim="form.examiner" required :disabled="busy"></label>
      <label>检查日期<input v-model="form.date" type="date" required :disabled="busy"></label>
      <div class="inspection-field"><span>检查结论</span><AppSelect v-model="form.conclusion" label="检查结论" :options="conclusions" :disabled="busy" :menu-target="menuTarget" full-width /></div>
    </div>
    <label>检查步骤<textarea v-model.trim="form.steps" required rows="2" :disabled="busy"></textarea></label>
    <div class="inspection-fields">
      <label>差异说明<textarea v-model.trim="form.difference" :required="form.conclusion === '存在差异'" rows="2" :disabled="busy"></textarea></label>
      <label>后续行动<textarea v-model.trim="form.followUp" rows="2" :disabled="busy"></textarea></label>
    </div>

    <fieldset>
      <legend>证据索引</legend>
      <div v-for="(item, index) in form.evidence" :key="index" class="inspection-evidence">
        <div class="inspection-field"><span>资料类型</span><AppSelect v-model="item.kind" :label="'第 ' + (index + 1) + ' 条证据类型'" :options="evidenceKinds" :disabled="busy" :menu-target="menuTarget" full-width /></div>
        <label>资料编号或存放位置<input v-model.trim="item.reference" :disabled="busy"></label>
        <label class="inspection-checkbox"><input v-model="item.missing" type="checkbox" :disabled="busy">资料缺失</label>
        <button class="button" type="button" :disabled="busy" :aria-label="'移除第 ' + (index + 1) + ' 条证据'" @click="form.evidence.splice(index, 1)">移除</button>
      </div>
      <div class="inspection-actions">
        <button class="button" type="button" :disabled="busy || form.evidence.length >= 50" @click="form.evidence.push({ kind: '合同', reference: '', missing: false })">添加证据索引</button>
        <span v-if="missingEvidence" class="inspection-warning" role="status">证据未齐，保存后标为待补件。</span>
      </div>
    </fieldset>

  </form>
</template>

<style scoped>
.inspection-form { display: grid; gap: 10px; padding: 14px 15px; border-top: 1px solid var(--line); }
.inspection-form h4, .inspection-form p { margin: 0; }
.inspection-form fieldset { min-width: 0; margin: 0; padding: 8px 10px 10px; border: 1px solid var(--line); border-radius: 6px; }
.inspection-form legend { padding: 0 4px; font-size: 12px; }
.inspection-fields, .inspection-evidence { display: grid; grid-template-columns: repeat(auto-fit, minmax(145px, 1fr)); align-items: end; gap: 8px; }
.inspection-form label, .inspection-field { display: grid; gap: 4px; min-width: 0; color: var(--text-secondary); font-size: 12px; }
.inspection-form input:not([type='checkbox']), .inspection-form textarea { box-sizing: border-box; min-width: 0; width: 100%; min-height: 31px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.inspection-form textarea { resize: vertical; }
.inspection-lines { display: grid; gap: 5px; max-height: 135px; overflow: auto; }
.inspection-form .inspection-checkbox { display: flex; align-items: center; gap: 6px; }
.inspection-checkbox input { accent-color: var(--accent); }
.inspection-evidence { grid-template-columns: repeat(auto-fit, minmax(min(100%, 120px), 1fr)); margin-bottom: 8px; }
.inspection-evidence .inspection-checkbox, .inspection-evidence .button { justify-self: start; align-self: end; min-height: 29px; }
.inspection-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.inspection-warning { color: var(--text-secondary); font-size: 12px; }
.inspection-error { color: #a12d32; font-size: 12px; }
</style>

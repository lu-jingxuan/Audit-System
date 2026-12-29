<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import ImportFilePicker from '../../components/ImportFilePicker.vue'
import AppSelect from '../../components/AppSelect.vue'
import { encodeImportFile } from '../../components/importFile'
import type { LedgerMapping } from '../../../bindings/audit-system/backend/internal/organization/models'
import type { BalanceReview } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number }>()
const emit = defineEmits<{ saved: [id: number] }>()
const mappings = ref<LedgerMapping[]>([])
const mappingId = ref(0)
const file = ref<File>()
const review = ref<BalanceReview>()
const staged = ref<{ name: string; extension: string; encoded: string }>()
const busy = ref(false)
const error = ref('')
const options = computed(() => mappings.value.map(mapping => ({
  value: mapping.id,
  label: mapping.unitName + ' · ' + mapping.ledgerCode + ' · ' + mapping.accountingBasis + ' · ' + mapping.bookLayer +
    ' (' + mapping.effectiveFrom + ' 至 ' + mapping.effectiveTo + ')',
})))

function resetReview() {
  review.value = undefined
  staged.value = undefined
  error.value = ''
}

function showError(failure: unknown) {
  const message = failure instanceof Error ? failure.message : String(failure)
  error.value = /[\u4e00-\u9fff]/.test(message) ? message : '往来明细导入失败，请重试。'
}

onMounted(async () => {
  busy.value = true
  try {
    const { ListLedgerMappings } = await import('../../../bindings/audit-system/backend/app/workbench')
    mappings.value = (await ListLedgerMappings(props.projectId)).filter(mapping => mapping.sourceRole === '主来源')
    mappingId.value = mappings.value[0]?.id ?? 0
  } catch (failure) {
    showError(failure)
  } finally {
    busy.value = false
  }
})

function chooseFile(picked: File) {
  file.value = picked
  resetReview()
}

async function check() {
  const picked = file.value
  if (!picked || !mappingId.value || busy.value) return
  resetReview()
  if (!picked.size || picked.size > 10 * 1024 * 1024) {
    error.value = '请选择非空且不超过 10 MB 的往来明细。'
    return
  }
  busy.value = true
  try {
    const extension = /\.[^.]+$/.exec(picked.name)?.[0]?.toLowerCase() ?? ''
    const encoded = await encodeImportFile(picked)
    const { CheckCounterpartyFile } = await import('../../../bindings/audit-system/backend/app/workbench')
    review.value = await CheckCounterpartyFile(props.projectId, mappingId.value, extension, encoded)
    staged.value = { extension, encoded, name: picked.name }
  } catch (failure) {
    showError(failure)
  } finally {
    busy.value = false
  }
}

async function confirm() {
  if (!staged.value || !review.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    const { name, extension, encoded } = staged.value
    const { ConfirmCounterpartyFile } = await import('../../../bindings/audit-system/backend/app/workbench')
    const id = await ConfirmCounterpartyFile(props.projectId, mappingId.value, name, extension, encoded, review.value.reviewKey)
    resetReview()
    file.value = undefined
    emit('saved', id)
  } catch (failure) {
    showError(failure)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="counterparty-import">
    <p>请选择与文件口径一致的主来源。</p>
    <p v-if="!mappings.length && !busy && !error">请先在「集团组织 → 账套映射」登记主来源。</p>
    <form class="counterparty-import-form" @submit.prevent="check">
      <div v-if="mappings.length" class="counterparty-field">
        <span>主来源映射</span>
        <AppSelect v-model="mappingId" label="往来明细主来源" :options="options" :disabled="busy" full-width @update:model-value="resetReview" />
      </div>
      <ImportFilePicker label="往来明细文件" :file="file" :disabled="busy || !mappings.length" @select="chooseFile" />
      <div class="counterparty-import-actions">
        <button class="button strong" type="submit" :disabled="busy || !file || !mappingId">校验文件</button>
      </div>
    </form>
    <p v-if="busy" role="status">正在处理往来明细…</p>
    <p v-if="error" class="counterparty-error" role="alert">{{ error }}</p>
    <div v-if="review" class="counterparty-import-actions">
      <span role="status">{{ review.existingBatch ? '该文件已导入' : '校验通过' }} · {{ review.rows }} 条来源明细</span>
      <button v-if="review.existingBatch" class="button" type="button" :disabled="busy" @click="emit('saved', review.existingBatch)">查看汇总</button>
      <button v-else class="button strong" type="button" :disabled="busy" @click="confirm">确认导入</button>
    </div>
  </div>
</template>

<style scoped>
.counterparty-import { display: grid; gap: 8px; padding: 12px 18px; border-top: 1px solid var(--line); color: var(--muted); font-size: 12px; }
.counterparty-import p { margin: 0; }
.counterparty-import-form { display: grid; gap: 8px; max-width: 700px; }
.counterparty-field { display: grid; gap: 4px; color: var(--text-secondary); }
.counterparty-import-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; }
.counterparty-import-actions span { overflow-wrap: anywhere; }
.counterparty-error { color: #a12d32; }
</style>

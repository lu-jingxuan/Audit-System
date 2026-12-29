<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppSelect from '../../components/AppSelect.vue'
import ImportFilePicker from '../../components/ImportFilePicker.vue'
import { encodeImportFile } from '../../components/importFile'
import type { SettlementReview } from '../../../bindings/audit-system/backend/internal/dataimport/models'
import type { LedgerMapping } from '../../../bindings/audit-system/backend/internal/organization/models'

const props = defineProps<{ projectId: number }>()
const emit = defineEmits<{ saved: [scopeId: number] }>()
const mappings = ref<LedgerMapping[]>([])
const mappingId = ref(0)
const file = ref<File>()
const review = ref<SettlementReview>()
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

function report(failure: unknown) {
  const message = failure instanceof Error ? failure.message : String(failure)
  error.value = /[\u4e00-\u9fff]/.test(message) ? message : '核销资料导入失败，请重试。'
}

async function loadMappings() {
  busy.value = true
  error.value = ''
  try {
    const { ListLedgerMappings } = await import('../../../bindings/audit-system/backend/app/workbench')
    mappings.value = (await ListLedgerMappings(props.projectId)).filter(mapping => mapping.sourceRole === '主来源')
    mappingId.value = mappings.value[0]?.id ?? 0
  } catch (failure) {
    report(failure)
  } finally {
    busy.value = false
  }
}

async function check() {
  const picked = file.value
  if (!picked || !mappingId.value || busy.value) return
  resetReview()
  if (!picked.size || picked.size > 10 * 1024 * 1024) {
    error.value = '请选择非空且不超过 10 MB 的核销资料。'
    return
  }
  busy.value = true
  try {
    const extension = /\.[^.]+$/.exec(picked.name)?.[0]?.toLowerCase() ?? ''
    const encoded = await encodeImportFile(picked)
    const { CheckSettlementFile } = await import('../../../bindings/audit-system/backend/app/workbench')
    review.value = await CheckSettlementFile(props.projectId, mappingId.value, extension, encoded)
    staged.value = { extension, encoded, name: picked.name }
  } catch (failure) {
    report(failure)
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
    const { ConfirmSettlementFile } = await import('../../../bindings/audit-system/backend/app/workbench')
    const scope = await ConfirmSettlementFile(props.projectId, mappingId.value, name, extension, encoded, review.value.reviewKey)
    resetReview()
    file.value = undefined
    emit('saved', scope)
  } catch (failure) {
    report(failure)
  } finally {
    busy.value = false
  }
}

defineExpose({ busy })

onMounted(loadMappings)
</script>

<template>
  <div class="settlement-import">
    <p v-if="!mappings.length && !busy && !error">请先在「集团组织 → 账套映射」登记主来源。</p>
    <form @submit.prevent="check">
      <div v-if="mappings.length" class="settlement-field">
        <span>主来源映射</span>
        <AppSelect v-model="mappingId" label="核销主来源" :options="options" :disabled="busy" full-width @update:model-value="resetReview" />
      </div>
      <ImportFilePicker label="核销资料" :file="file" :disabled="busy || !mappingId" @select="file = $event; resetReview()" />
      <details>
        <summary>查看导入字段</summary>
        <p>表头为「记录类型、往来类型、科目编码、客商编码、客商名称、币种、编号、日期、金额」。</p>
        <p>记录类型填「单据」或「收付款」。往来类型填「应收」或「应付」，应收款项表示收款，应付款项表示付款。日期用 YYYY-MM-DD，金额填导入时还未核销的金额。</p>
        <p>单据和收付款可分别导入。匹配时使用相同的账套期间、往来方向、科目编码、客商编码和币种。</p>
      </details>
      <button class="button strong" type="submit" :disabled="busy || !file || !mappingId">校验文件</button>
    </form>
    <p v-if="busy" role="status">正在处理核销资料…</p>
    <p v-if="error" class="settlement-import-error" role="alert">{{ error }}</p>
    <div v-if="error && !mappings.length" class="settlement-import-actions"><button class="button" type="button" :disabled="busy" @click="loadMappings">重新加载主来源</button></div>
    <div v-if="review" class="settlement-import-actions">
      <span role="status">{{ review.existingScope ? '该文件已导入' : '校验通过' }} · {{ review.documents }} 张单据 · {{ review.payments }} 笔收付款</span>
      <button v-if="review.existingScope" class="button" type="button" :disabled="busy" @click="emit('saved', review.existingScope)">查看核销资料</button>
      <button v-else class="button strong" type="button" :disabled="busy" @click="confirm">确认导入</button>
    </div>
  </div>
</template>

<style scoped>
.settlement-import { display: grid; gap: 8px; padding: 12px 18px; border-top: 1px solid var(--line); color: var(--muted); font-size: 12px; }
.settlement-import p { margin: 0; }
.settlement-import form, .settlement-field { display: grid; gap: 6px; max-width: 700px; }
.settlement-import form > .button { justify-self: start; }
.settlement-import summary { cursor: pointer; }
.settlement-import details p { margin-top: 5px; }
.settlement-field { color: var(--text-secondary); gap: 4px; }
.settlement-import-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; }
.settlement-import-error { color: #a12d32; }
</style>

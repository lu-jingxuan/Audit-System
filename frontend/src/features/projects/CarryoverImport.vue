<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppSelect from '../../components/AppSelect.vue'
import ImportFilePicker from '../../components/ImportFilePicker.vue'
import { encodeImportFile } from '../../components/importFile'
import type { CarryoverReview } from '../../../bindings/audit-system/backend/internal/dataimport/models'
import type { LedgerMapping } from '../../../bindings/audit-system/backend/internal/organization/models'

const props = defineProps<{ projectId: number }>()
const emit = defineEmits<{ saved: [id: number] }>()
const mappings = ref<LedgerMapping[]>([])
const mappingId = ref(0)
const file = ref<File>()
const fifo = ref(false)
const assumption = ref('')
const review = ref<CarryoverReview>()
const staged = ref<{ name: string; extension: string; encoded: string }>()
const busy = ref(false)
const error = ref('')
const options = computed(() => mappings.value.map(item => ({
  value: item.id, label: item.unitName + ' · ' + item.ledgerCode + ' · ' + item.accountingBasis + ' · ' + item.bookLayer,
})))

function resetReview() {
  review.value = undefined
  staged.value = undefined
  error.value = ''
}

function report(failure: unknown) {
  const message = failure instanceof Error ? failure.message : String(failure)
  error.value = /[\u4e00-\u9fff]/.test(message) ? message : '期初衔接资料处理失败，请重试。'
}

async function loadMappings() {
  busy.value = true
  error.value = ''
  try {
    const { ListLedgerMappings } = await import('../../../bindings/audit-system/backend/app/workbench')
    mappings.value = (await ListLedgerMappings(props.projectId)).filter(item => item.sourceRole === '主来源')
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
    error.value = '请选择非空且不超过 10 MB 的期初衔接文件。'
    return
  }
  busy.value = true
  try {
    const extension = /\.[^.]+$/.exec(picked.name)?.[0]?.toLowerCase() ?? ''
    const encoded = await encodeImportFile(picked)
    const { CheckOpeningCarryover } = await import('../../../bindings/audit-system/backend/app/workbench')
    review.value = await CheckOpeningCarryover(props.projectId, mappingId.value, extension, encoded, fifo.value, assumption.value)
    staged.value = { name: picked.name, extension, encoded }
  } catch (failure) {
    report(failure)
  } finally {
    busy.value = false
  }
}

async function save() {
  if (!staged.value || !review.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    const { name, extension, encoded } = staged.value
    const { ConfirmOpeningCarryover } = await import('../../../bindings/audit-system/backend/app/workbench')
    const id = await ConfirmOpeningCarryover(props.projectId, mappingId.value, name, extension, encoded, review.value.reviewKey, fifo.value, assumption.value)
    resetReview()
    file.value = undefined
    emit('saved', id)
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
  <div class="carryover-import">
    <p v-if="!mappings.length && !busy && !error">请先在「集团组织 → 账套映射」登记主来源。</p>
    <form @submit.prevent="check">
      <div v-if="mappings.length" class="carryover-field">
        <span>主来源映射</span>
        <AppSelect v-model="mappingId" label="期初衔接主来源" :options="options" :disabled="busy" full-width @update:model-value="resetReview" />
      </div>
      <ImportFilePicker label="上年期末及本年期初明细" :file="file" :disabled="busy || !mappingId" @select="file = $event; resetReview()" />
      <details>
        <summary>查看导入字段</summary>
        <p>表头为「期间、往来类型、科目编码、客商编码、客商名称、币种、单据编号、原始日期、余额」。需要指定匹配时，增加「指定上年单据」列。</p>
        <p>同一文件包含「上年期末」和「本年期初」，往来类型填「应收」或「应付」。原始日期用 YYYY-MM-DD，缺失可留空。反向余额填负数。在本年期初行填已确认的上年单据编号。</p>
      </details>
      <label class="carryover-choice"><input v-model="fifo" type="checkbox" :disabled="busy" @change="resetReview">按先进先出推算剩余期初余额</label>
      <label v-if="fifo" class="carryover-field">已确认的推算依据<input v-model.trim="assumption" :disabled="busy" required @input="resetReview"></label>
      <button class="button strong" type="submit" :disabled="busy || !file || !mappingId || (fifo && !assumption)">核对期初</button>
    </form>
    <p v-if="busy" role="status">正在处理期初衔接…</p>
    <p v-if="error" class="carryover-import-error" role="alert">{{ error }}</p>
    <div v-if="error && !mappings.length" class="carryover-import-actions"><button class="button" type="button" :disabled="busy" @click="loadMappings">重新加载主来源</button></div>
    <div v-if="review" class="carryover-import-actions">
      <span role="status">{{ review.groups }} 组往来 · {{ review.mismatches }} 组期初不符 · {{ review.confirmed }} 条指定匹配 · {{ review.estimated }} 条 FIFO 估算 · {{ review.pending }} 条本年待核 · {{ review.unused }} 条上年未衔接</span>
      <button v-if="review.existingId" class="button" type="button" :disabled="busy" @click="emit('saved', review.existingId)">查看已保存结果</button>
      <button v-else class="button strong" type="button" :disabled="busy" @click="save">保存衔接结果</button>
    </div>
  </div>
</template>

<style scoped>
.carryover-import { display: grid; gap: 8px; padding: 12px 18px; border-top: 1px solid var(--line); color: var(--muted); font-size: 12px; }
.carryover-import p { margin: 0; }
.carryover-import form, .carryover-field { display: grid; gap: 6px; max-width: 700px; }
.carryover-import form > .button { justify-self: start; }
.carryover-import summary { cursor: pointer; }
.carryover-import details p { margin-top: 5px; }
.carryover-field { color: var(--text-secondary); gap: 4px; }
.carryover-field input { min-height: 30px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.carryover-choice, .carryover-import-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; }
.carryover-choice input { accent-color: var(--accent); }
.carryover-import-error { color: #a12d32; }
</style>

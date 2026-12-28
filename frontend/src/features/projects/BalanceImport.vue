<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppSelect from '../../components/AppSelect.vue'
import { Folder } from '../../icons/keyline'
import type { LedgerMapping } from '../../../bindings/audit-system/backend/internal/organization/models'
import type { BalanceReview } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number }>()
const emit = defineEmits<{ openBalances: [id: number] }>()
const mappings = ref<LedgerMapping[]>([])
const mappingId = ref(0)
const input = ref<HTMLInputElement>()
const file = ref<File>()
const review = ref<BalanceReview>()
const staged = ref<{ extension: string; encoded: string; name: string }>()
const saved = ref(0)
const busy = ref(false)
const errorMessage = ref('')
const options = computed(() => mappings.value.map(item => ({
  value: item.id, label: item.unitName + ' · ' + item.ledgerCode + ' (' + item.effectiveFrom + ' 至 ' + item.effectiveTo + ')',
})))

function reset() {
  staged.value = undefined
  review.value = undefined
  saved.value = 0
  errorMessage.value = ''
}
function showError(error: unknown) {
  const message = error instanceof Error ? error.message : String(error)
  errorMessage.value = /[\u4e00-\u9fff]/.test(message) ? message : '操作失败，请检查文件后重试。'
}
async function loadMappings() {
  busy.value = true
  try {
    const { ListLedgerMappings } = await import('../../../bindings/audit-system/backend/app/workbench')
    mappings.value = (await ListLedgerMappings(props.projectId)).filter(item => item.sourceRole === '主来源')
    mappingId.value = mappings.value[0]?.id ?? 0
  } catch (error) {
    showError(error)
  } finally {
    busy.value = false
  }
}
function chooseFile(event: Event) {
  file.value = (event.target as HTMLInputElement).files?.[0]
  reset()
}
function encode(source: File) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = () => reject(reader.error)
    reader.onload = () => {
      if (typeof reader.result !== 'string') reject(new Error('文件读取失败。'))
      else resolve(reader.result.split(',', 2)[1] ?? '')
    }
    reader.readAsDataURL(source)
  })
}
async function check() {
  const picked = file.value
  if (!picked || !mappingId.value || busy.value) return
  reset()
  if (!picked.size || picked.size > 10 * 1024 * 1024) {
    errorMessage.value = '请选择非空且不超过 10 MB 的余额文件。'
    return
  }
  busy.value = true
  try {
    const extension = /\.[^.]+$/.exec(picked.name)?.[0]?.toLowerCase() ?? ''
    const encoded = await encode(picked)
    const { CheckBalanceFile } = await import('../../../bindings/audit-system/backend/app/workbench')
    review.value = await CheckBalanceFile(props.projectId, mappingId.value, extension, encoded)
    staged.value = { extension, encoded, name: picked.name }
  } catch (error) {
    showError(error)
  } finally {
    busy.value = false
  }
}
async function confirm() {
  if (!staged.value || !review.value || busy.value) return
  busy.value = true
  errorMessage.value = ''
  try {
    const { ConfirmBalanceFile } = await import('../../../bindings/audit-system/backend/app/workbench')
    const data = staged.value
    saved.value = await ConfirmBalanceFile(props.projectId, mappingId.value, data.name, data.extension, data.encoded, review.value.reviewKey)
    staged.value = undefined
  } catch (error) {
    showError(error)
  } finally {
    busy.value = false
  }
}
onMounted(loadMappings)
</script>

<template>
  <section class="panel balance-import">
    <h2>科目余额导入</h2>
    <p>文件应覆盖所选主来源的映射期间。CSV 使用 UTF-8；XLSX 读取第一张表。最大 10 MB。</p>
    <p v-if="!mappings.length && !busy && !errorMessage">请先登记账套主来源。</p>
    <form v-if="mappings.length" class="balance-form" @submit.prevent="check">
      <div class="balance-field"><span>主来源映射</span><AppSelect v-model="mappingId" label="余额主来源映射" :options="options" full-width :disabled="busy" @update:model-value="reset" /></div>
      <div class="balance-file">
        <button class="button" type="button" :disabled="busy" @click="input?.click()"><Folder :size="14" />选择余额文件</button>
        <span :title="file?.name">{{ file?.name || '未选择文件' }}</span>
        <input ref="input" type="file" accept=".csv,.xlsx" hidden :disabled="busy" @change="chooseFile">
      </div>
      <p>表头：科目编码、科目名称、期初借方余额、期初贷方余额、本期借方发生额、本期贷方发生额、期末借方余额、期末贷方余额。零金额填 0。</p>
      <button type="submit" class="button strong" :disabled="!file || busy">{{ busy ? '正在处理…' : '校验余额表' }}</button>
    </form>
    <p v-if="errorMessage" class="balance-error" role="alert">{{ errorMessage }}</p>
    <div v-if="review" class="balance-actions">
      <span role="status">{{ saved || review.existingBatch ? '余额表已保存' : '金额平衡核对通过' }} · {{ review.rows }} 个科目</span>
      <button v-if="saved || review.existingBatch" type="button" class="button" @click="emit('openBalances', saved || review.existingBatch)">查看科目余额</button>
      <button v-else type="button" class="button strong" :disabled="busy" @click="confirm">确认保存余额表</button>
    </div>
  </section>
</template>

<style scoped>
.balance-import { padding: 16px 18px; }
.balance-import p, .balance-actions { margin-top: 7px; color: var(--muted); font-size: 12px; }
.balance-form { display: grid; gap: 8px; max-width: 700px; margin-top: 10px; }
.balance-form > .button { justify-self: start; }
.balance-field { display: grid; gap: 5px; color: var(--text-secondary); font-size: 12px; }
.balance-file, .balance-actions { display: flex; align-items: center; gap: 8px; min-width: 0; flex-wrap: wrap; }
.balance-file span { font-size: 12px; overflow-wrap: anywhere; }
.balance-import .balance-error { color: #a12d32; }
</style>

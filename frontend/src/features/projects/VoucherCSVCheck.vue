<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppSelect from '../../components/AppSelect.vue'
import { Folder } from '../../icons/keyline'
import type { LedgerMapping } from '../../../bindings/audit-system/backend/internal/organization/models'
import type { Report } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number }>()
const emit = defineEmits<{ openBatch: [id: number] }>()
const staged = ref<{ name: string; extension: string; encoded: string }>()
const confirming = ref(false)
const importing = ref(false)
const reason = ref('')
const importError = ref('')
const importNotice = ref('')
const existingBatch = ref(0)

function resetImport() {
  staged.value = undefined
  confirming.value = false
  reason.value = ''
  importError.value = ''
  importNotice.value = ''
  existingBatch.value = 0
}
const maxFileSize = 10 * 1024 * 1024
const mappings = ref<LedgerMapping[]>([])
const mappingId = ref(0)
const fileInput = ref<HTMLInputElement>()
const file = ref<File>()
const result = ref<Report>()
const loading = ref(false)
const checking = ref(false)
const loadError = ref('')
const errorMessage = ref('')
const options = computed(() => mappings.value.map(mapping => ({
  value: mapping.id,
  label: mapping.unitName + ' · ' + mapping.ledgerCode + ' · ' + mapping.sourceRef + ' (' + mapping.effectiveFrom + ' 至 ' + mapping.effectiveTo + ')',
})))
const selected = computed(() => mappings.value.find(mapping => mapping.id === mappingId.value))

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const { ListLedgerMappings } = await import('../../../bindings/audit-system/backend/app/workbench')
    mappings.value = (await ListLedgerMappings(props.projectId)).filter(mapping => mapping.sourceRole === '主来源')
    if (!selected.value) mappingId.value = mappings.value[0]?.id ?? 0
  } catch (error) {
    console.error('Cannot load CSV mappings', error)
    loadError.value = '账套映射加载失败，请重试。'
  } finally {
    loading.value = false
  }
}

function setFile(event: Event) {
  const input = event.target as HTMLInputElement
  file.value = input.files?.[0]
  resetImport()
  result.value = undefined
  errorMessage.value = ''
}

function setMapping(id: number) {
  mappingId.value = id
  resetImport()
  result.value = undefined
  errorMessage.value = ''
}

async function check() {
  if (!file.value || !mappingId.value || checking.value) return
  if (file.value.size > maxFileSize || file.value.size === 0) {
    errorMessage.value = '请选择非空且不超过 10 MB 的 CSV 或 XLSX 文件。'
    return
  }

  resetImport()
  result.value = undefined
  errorMessage.value = ''
  checking.value = true
  try {
    const extension = /\.[^.]+$/.exec(file.value.name)?.[0]?.toLowerCase() ?? ''
    const bytes = new Uint8Array(await file.value.arrayBuffer())
    let binary = ''
    for (let offset = 0; offset < bytes.length; offset += 0x8000) {
      binary += String.fromCharCode(...bytes.subarray(offset, offset + 0x8000))
    }
    const encoded = btoa(binary)
    staged.value = { name: file.value.name, extension, encoded }
    const { CheckNamedVoucherFile } = await import('../../../bindings/audit-system/backend/app/workbench')
    result.value = await CheckNamedVoucherFile(props.projectId, mappingId.value, file.value.name, extension, encoded)
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    if (/[\u4e00-\u9fff]/.test(message)) errorMessage.value = message
    else {
      console.error('Cannot validate voucher CSV', error)
      errorMessage.value = 'CSV 校验失败，请检查文件后重试。'
    }
  } finally {
    checking.value = false
  }
}

async function confirmImport() {
  if (!staged.value || !result.value || importing.value) return
  importing.value = true
  importError.value = ''
  try {
    const { ConfirmVoucherFile } = await import('../../../bindings/audit-system/backend/app/workbench')
    const outcome = await ConfirmVoucherFile(props.projectId, result.value.mappingId, staged.value.name, staged.value.extension,
      staged.value.encoded, result.value.reviewKey, reason.value)
    existingBatch.value = outcome.batchId
    importNotice.value = outcome.duplicate ? '文件已入库，已定位到原批次。' : '导入完成。'
    confirming.value = false
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    importError.value = /[\u4e00-\u9fff]/.test(message) ? message : '导入失败，请重试。'
    console.error('Cannot confirm voucher import', error)
  } finally {
    importing.value = false
  }
}

onMounted(load)
</script>

<template>
  <section class="csv-check" aria-label="凭证文件校验">
    <section class="panel csv-panel">
      <header><h2>凭证文件校验</h2><p>选择主来源映射后，检查文件是否符合导入要求。</p></header>
      <div v-if="loading" role="status">正在加载主来源映射…</div>
      <div v-else-if="loadError" class="csv-state">
        <p role="alert">{{ loadError }}</p><button type="button" class="button" @click="load">重新加载</button>
      </div>
      <p v-else-if="!mappings.length" class="csv-state">请先在「集团组织 → 账套映射」登记主来源。</p>
      <form v-else class="csv-form" @submit.prevent="check">
        <div class="csv-field"><span>主来源映射</span>
          <AppSelect :model-value="mappingId" label="主来源映射" :options="options" full-width :disabled="checking || importing" @update:model-value="setMapping" />
          <small v-if="selected">源核算组织：{{ selected.sourceOrg || '独立账套，CSV 对应列留空' }}</small>
        </div>
        <div class="csv-field">
          <span>凭证文件（CSV UTF-8 或 XLSX，单个文件最大 10 MB）</span>
          <div class="csv-file-picker">
            <button type="button" class="button csv-file-button" :disabled="checking || importing" @click="fileInput?.click()">
              <Folder :size="14" />选择文件
            </button>
            <span class="csv-file-name" :title="file?.name" aria-live="polite">{{ file?.name ?? '未选择文件' }}</span>
          </div>
          <input ref="fileInput" hidden type="file" accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" :disabled="checking || importing" @change="setFile">
        </div>
        <p class="csv-state">表头：凭证日期、凭证编号、分录序号、源核算组织、科目编码、借方金额、贷方金额。CSV 日期用 YYYY-MM-DD，XLSX 读取首个工作表。零金额填 0。</p>
        <button type="submit" class="button strong" :disabled="!file || !mappingId || checking || importing">{{ checking ? '正在校验…' : '开始校验' }}</button>
        <p v-if="errorMessage" class="csv-error" role="alert">{{ errorMessage }}</p>
      </form>
    </section>

    <section v-if="result" class="panel csv-result" aria-labelledby="csv-result-title">
      <header class="csv-result-header">
        <h2 id="csv-result-title">校验结果</h2>
        <span class="badge" :class="result.failedRows ? 'review' : 'complete'">{{ result.failedRows ? '有待核对分录' : '校验通过' }}</span>
      </header>
      <p v-if="result.duplicateFile" class="csv-warning" role="status">本项目之前已校验过内容相同的文件。</p>
      <dl class="csv-totals">
        <div><dt>分录总数</dt><dd>{{ result.rows }}</dd></div>
        <div><dt>通过</dt><dd>{{ result.passedRows }}</dd></div>
        <div><dt>异常</dt><dd>{{ result.failedRows }}</dd></div>
        <div><dt>待分配</dt><dd>{{ result.unassignedRows }}</dd></div>
        <div><dt>有效金额列 · 借方合计</dt><dd>{{ result.debitTotal }}</dd></div>
        <div><dt>有效金额列 · 贷方合计</dt><dd>{{ result.creditTotal }}</dd></div>
      </dl>
      <div v-if="result.issues.length" class="table-scroll">
        <table>
          <thead><tr><th scope="col">文件行号</th><th scope="col">凭证编号</th><th scope="col">原因</th></tr></thead>
          <tbody><tr v-for="(item, index) in result.issues" :key="index"><td>{{ item.line }}</td><td>{{ item.voucher || '—' }}</td><td>{{ item.reason }}</td></tr></tbody>
        </table>
      </div>
      <p v-if="result.omittedIssues" class="csv-state">另有 {{ result.omittedIssues }} 条核对提示，当前展示前 200 条。</p>
      <div class="csv-import">
        <p v-if="importNotice" role="status">{{ importNotice }}</p>
        <button v-if="existingBatch || result.existingBatchId" type="button" class="button strong" @click="emit('openBatch', existingBatch || result.existingBatchId)">
          查看入库批次
        </button>
        <template v-else-if="result.failedRows === 0">
          <button v-if="!confirming" type="button" class="button strong" @click="confirming = true">确认导入</button>
          <form v-else class="csv-form" @submit.prevent="confirmImport">
            <label class="csv-field">导入依据<input v-model.trim="reason" required :disabled="importing" placeholder="填写已核对的来源或确认依据"></label>
            <div class="csv-import-actions">
              <button type="button" class="button" :disabled="importing" @click="confirming = false; importError = ''">取消</button>
              <button type="submit" class="button strong" :disabled="importing">{{ importing ? '正在保存…' : '确认保存批次' }}</button>
            </div>
            <p v-if="importError" class="csv-error" role="alert">{{ importError }}</p>
          </form>
        </template>
      </div>
    </section>
  </section>
</template>

<style scoped>
.csv-check { display: grid; gap: 13px; }
.csv-panel, .csv-result { padding: 16px 18px; min-width: 0; }
.csv-panel header p, .csv-state, .csv-field small { color: var(--muted); font-size: 12px; line-height: 1.55; }
.csv-form { display: grid; gap: 9px; max-width: 700px; padding-top: 10px; }
.csv-form .button { justify-self: start; }
.csv-field { display: grid; gap: 5px; min-width: 0; font-size: 12px; color: var(--text-secondary); }
.csv-file-picker { display: flex; align-items: center; min-width: 0; min-height: 30px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); }
.csv-file-picker .csv-file-button { flex: none; min-height: 28px; border: 0; border-right: 1px solid var(--line); border-radius: 5px 0 0 5px; background: var(--hover); white-space: nowrap; }
.csv-file-picker .csv-file-button:hover:not(:disabled) { color: var(--accent); background: var(--accent-soft); }
.csv-file-name { min-width: 0; padding: 0 9px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.csv-error { color: #a12d32; font-size: 12px; }
.csv-warning { margin-top: 7px; padding: 7px 8px; background: #fff7ed; border-radius: 5px; color: #88420d; font-size: 12px; }
.csv-result-header { display: flex; align-items: center; gap: 8px; }
.csv-totals { display: flex; flex-wrap: wrap; gap: 10px 22px; margin-block: 12px; font-size: 12px; }
.csv-totals dt { color: var(--muted); }
.csv-totals dd { margin: 3px 0 0; font-size: 14px; font-weight: 650; font-variant-numeric: tabular-nums; }
.csv-result td:last-child { white-space: normal; }
.csv-import { margin-top: 12px; }
.csv-import-actions { display: flex; flex-wrap: wrap; gap: 6px; }
.csv-import input { max-width: min(360px, 100%); min-height: 32px; padding: 5px 7px; border: 1px solid var(--line); border-radius: 6px; }
</style>

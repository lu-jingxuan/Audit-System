<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import AppSelect from '../../components/AppSelect.vue'
import type { BalanceBatch, BalanceLink, BalanceRow, BalanceVoucherLine } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; initialBatchId?: number; voucherRevision?: number }>()
const emit = defineEmits<{ openVoucher: [line: BalanceVoucherLine] }>()
const batches = ref<BalanceBatch[]>([])
const batchId = ref(0)
const rows = ref<BalanceRow[]>([])
const offset = ref(0)
const link = ref<BalanceLink>()
const linkedOffset = ref(0)
const loading = ref(false)
const linking = ref(false)
const errorMessage = ref('')
const options = computed(() => batches.value.map(batch => ({
  value: batch.id, label: '#' + batch.id + ' · ' + batch.unitName + ' · ' + batch.fileName,
})))
const selected = computed(() => batches.value.find(batch => batch.id === batchId.value))

async function loadBatches() {
  loading.value = true
  errorMessage.value = ''
  try {
    const { ListBalanceBatches } = await import('../../../bindings/audit-system/backend/app/workbench')
    batches.value = await ListBalanceBatches(props.projectId)
    batchId.value = batches.value.find(batch => batch.id === (batchId.value || props.initialBatchId))?.id ?? batches.value[0]?.id ?? 0
  } catch (error) {
    console.error('Cannot load balance batches', error)
    errorMessage.value = '科目余额批次加载失败。'
  } finally {
    loading.value = false
  }
  if (batchId.value && !errorMessage.value) await loadRows(0)
}

async function chooseBatch(id: number) {
  batchId.value = id
  rows.value = []
  await loadRows(0)
}

async function loadRows(start: number) {
  if (!batchId.value || loading.value || linking.value) return
  loading.value = true
  link.value = undefined
  errorMessage.value = ''
  try {
    const { ListBalanceRows } = await import('../../../bindings/audit-system/backend/app/workbench')
    rows.value = await ListBalanceRows(props.projectId, batchId.value, start)
    offset.value = start
  } catch (error) {
    console.error('Cannot load balance rows', error)
    errorMessage.value = '科目余额读取失败。'
  } finally {
    loading.value = false
  }
}

watch(() => props.voucherRevision, () => {
  link.value = undefined
  linkedOffset.value = 0
})

async function loadLink(code: string, start = 0) {
  if (linking.value || loading.value) return
  const revision = props.voucherRevision
  linking.value = true
  errorMessage.value = ''
  try {
    const { LinkBalanceVouchers } = await import('../../../bindings/audit-system/backend/app/workbench')
    const next = await LinkBalanceVouchers(props.projectId, batchId.value, code, start)
    if (revision !== props.voucherRevision) return
    link.value = next
    linkedOffset.value = start
  } catch (error) {
    if (revision !== props.voucherRevision) return
    console.error('Cannot load linked voucher lines', error)
    errorMessage.value = '关联凭证读取失败。'
  } finally {
    linking.value = false
  }
}

onMounted(loadBatches)
</script>

<template>
  <section class="panel balance-ledger">
    <header class="balance-heading">
      <div><h2>科目余额</h2><p>选择一个余额批次，点击科目查看凭证发生额。</p></div>
      <AppSelect v-if="batches.length" :model-value="batchId" label="科目余额批次" :options="options" :disabled="loading || linking" @update:model-value="chooseBatch" />
    </header>
    <div v-if="errorMessage" class="balance-note"><p role="alert">{{ errorMessage }}</p><button type="button" class="button" @click="loadBatches">重试</button></div>
    <p v-if="loading" class="balance-note" role="status">正在读取科目余额…</p>
    <template v-else-if="selected">
      <p class="balance-note">{{ selected.unitName }} · {{ selected.ledger }} · {{ selected.basis }} · {{ selected.startDate }} 至 {{ selected.endDate }}</p>
      <div class="table-scroll">
        <table>
          <thead><tr><th scope="col">科目</th><th scope="col">期初借方</th><th scope="col">期初贷方</th><th scope="col">本期借方</th><th scope="col">本期贷方</th><th scope="col">期末借方</th><th scope="col">期末贷方</th><th scope="col">文件行号</th></tr></thead>
          <tbody><tr v-for="row in rows" :key="row.code" :class="{ 'balance-selected': link?.accountCode === row.code }">
            <td><button type="button" class="balance-link" :disabled="linking" @click="loadLink(row.code)">{{ row.code }} · {{ row.name }}</button></td>
            <td>{{ row.openDebit }}</td><td>{{ row.openCredit }}</td><td>{{ row.debit }}</td><td>{{ row.credit }}</td>
            <td>{{ row.endDebit }}</td><td>{{ row.endCredit }}</td><td>{{ row.fileLine }}</td>
          </tr></tbody>
        </table>
      </div>
      <div class="balance-note balance-actions">
        <span>{{ offset + 1 }}–{{ offset + rows.length }} / {{ selected.rows }} 个科目</span>
        <button type="button" class="button" :disabled="!offset || linking" @click="loadRows(offset - 100)">上一页</button>
        <button type="button" class="button" :disabled="offset + 100 >= selected.rows || linking" @click="loadRows(offset + 100)">下一页</button>
      </div>
    </template>
    <p v-else-if="!errorMessage" class="balance-note">请先在集团取数导入科目余额表。</p>

    <p v-if="linking" class="balance-note" role="status">正在核对凭证发生额…</p>
    <section v-else-if="link" class="balance-reconciliation" aria-label="科目发生额核对">
      <div class="balance-heading">
        <div><h3>科目 {{ link.accountCode }} · 发生额核对</h3><p>差额按余额表发生额减已入库凭证发生额计算。</p></div>
      </div>
      <p v-if="!link.totalRows" class="balance-note">同一主来源和期间内没有匹配该科目编码的凭证，待核对。</p>
      <template v-else>
        <dl class="balance-note balance-actions">
          <div><dt>余额表借 / 贷</dt><dd>{{ link.balanceDebit }} / {{ link.balanceCredit }}</dd></div>
          <div><dt>凭证借 / 贷</dt><dd>{{ link.voucherDebit }} / {{ link.voucherCredit }}</dd></div>
          <div><dt>差额借 / 贷</dt><dd>{{ link.debitDifference }} / {{ link.creditDifference }}</dd></div>
        </dl>
        <div class="table-scroll">
          <table>
            <thead><tr><th scope="col">日期</th><th scope="col">凭证</th><th scope="col">科目</th><th scope="col">借方</th><th scope="col">贷方</th><th scope="col">文件行号</th></tr></thead>
            <tbody><tr v-for="line in link.lines" :key="line.batchId + '-' + line.fileLine">
              <td>{{ line.voucherDate }}</td><td><button class="balance-link" type="button" @click="emit('openVoucher', line)">{{ line.voucherNo }}</button></td>
              <td>{{ line.accountCode }}</td><td>{{ line.debit }}</td><td>{{ line.credit }}</td><td>{{ line.fileLine }}</td>
            </tr></tbody>
          </table>
        </div>
        <div class="balance-note balance-actions">
          <span>{{ linkedOffset + 1 }}–{{ linkedOffset + link.lines.length }} / {{ link.totalRows }} 条分录</span>
          <button type="button" class="button" :disabled="!linkedOffset" @click="loadLink(link.accountCode, linkedOffset - 100)">上一页</button>
          <button type="button" class="button" :disabled="linkedOffset + 100 >= link.totalRows" @click="loadLink(link.accountCode, linkedOffset + 100)">下一页</button>
        </div>
      </template>
    </section>
  </section>
</template>

<style scoped>
.balance-heading { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; padding: 11px 15px; }
.balance-heading p, .balance-note { color: var(--muted); font-size: 12px; }
.balance-note { padding: 8px 15px; }
.balance-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 7px 15px; }
.balance-actions dd { margin: 3px 0 0; color: var(--text); font-variant-numeric: tabular-nums; }
.balance-actions dl { margin: 0; }
.balance-link { padding: 0; border: 0; background: transparent; color: var(--accent); font: inherit; text-align: left; }
.balance-link:hover { text-decoration: underline; }
.balance-selected { background: var(--accent-soft); }
.balance-reconciliation { margin-top: 8px; border-top: 1px solid var(--line); }
</style>

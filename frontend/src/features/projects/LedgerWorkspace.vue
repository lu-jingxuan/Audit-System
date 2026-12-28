<script setup lang="ts">
import { ref } from 'vue'
import { ClipboardList, Database, Search } from '../../icons/keyline'
import BalanceLedger from './BalanceLedger.vue'
import VoucherLedger from './VoucherLedger.vue'
import VoucherSearch from './VoucherSearch.vue'
import type { BalanceVoucherLine } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; initialBatchId?: number; initialBalanceId?: number }>()
const tab = ref<'balances' | 'vouchers' | 'search'>(props.initialBalanceId ? 'balances' : 'vouchers')
const linked = ref<BalanceVoucherLine>()
const visit = ref(0)

function openVoucher(line: BalanceVoucherLine) {
  linked.value = line
  visit.value++
  tab.value = 'vouchers'
}
</script>

<template>
  <div class="org-workbench">
    <nav class="org-toolbar org-tabs ledger-tabs" aria-label="查账功能">
      <button type="button" class="org-tab" :aria-pressed="tab === 'balances'" @click="tab = 'balances'"><Database :size="15" />科目余额</button>
      <button type="button" class="org-tab" :aria-pressed="tab === 'vouchers'" @click="tab = 'vouchers'"><ClipboardList :size="15" />凭证明细</button>
      <button type="button" class="org-tab" :aria-pressed="tab === 'search'" @click="tab = 'search'"><Search :size="15" />组合筛选</button>
    </nav>
    <BalanceLedger v-show="tab === 'balances'" :project-id="projectId" :initial-batch-id="initialBalanceId" @open-voucher="openVoucher" />
    <VoucherSearch v-show="tab === 'search'" :project-id="projectId" />
    <VoucherLedger v-show="tab === 'vouchers'" :key="visit" :project-id="projectId" :initial-batch-id="linked?.batchId ?? initialBatchId" :initial-line="linked" />
  </div>
</template>

<style scoped>
.ledger-tabs { justify-content: flex-start; }
</style>

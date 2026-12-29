<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import ModuleWorkbench from '../../components/ModuleWorkbench.vue'
import WorkbenchTabs from '../../components/WorkbenchTabs.vue'
import WorkbenchToolbar from '../../components/WorkbenchToolbar.vue'
import { workbenchModules } from '../../components/workbenchSamples'
import AgingWorkspace from './AgingWorkspace.vue'
import BalanceLedger from './BalanceLedger.vue'
import CarryoverWorkspace from './CarryoverWorkspace.vue'
import CounterpartyLedger from './CounterpartyLedger.vue'
import LargeSamplePane from './LargeSamplePane.vue'
import SettlementWorkspace from './SettlementWorkspace.vue'
import VoucherLedger from './VoucherLedger.vue'
import VoucherSearch from './VoucherSearch.vue'
import { ledgerGroups, ledgerModuleLabel, type LedgerEntryRequest, type LedgerGroupId, type LedgerTabId } from './ledgerNavigation'
import type { BalanceVoucherLine } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId?: number; entryRequest?: LedgerEntryRequest }>()
const group = defineModel<LedgerGroupId>('group', { required: true })
const period = defineModel<string>('period', { required: true })
const activeGroup = computed(() => ledgerGroups[group.value])
const selectedTabs = reactive<Record<LedgerGroupId, LedgerTabId>>({ books: 'vouchers', sampling: 'samples', receivables: 'counterparty' })
const tab = computed(() => selectedTabs[group.value])
const linked = ref<BalanceVoucherLine>()
const voucherBatch = ref<number>()
const balanceBatch = ref<number>()
const voucherVisit = ref(0)
const balanceVisit = ref(0)
const voucherRevision = ref(0)

watch(() => props.entryRequest, request => {
  if (!request) return
  group.value = 'books'
  selectedTabs.books = request.tab
  if (request.tab === 'vouchers') {
    linked.value = undefined
    voucherBatch.value = request.batchId
    voucherVisit.value++
  } else {
    balanceBatch.value = request.batchId
    balanceVisit.value++
  }
}, { immediate: true })

function voucherBatchDeleted(id: number) {
  if (linked.value?.batchId === id) linked.value = undefined
  if (voucherBatch.value === id) voucherBatch.value = undefined
  voucherRevision.value++
}

function openVoucher(line: BalanceVoucherLine) {
  linked.value = line
  voucherBatch.value = line.batchId
  voucherVisit.value++
  group.value = 'books'
  selectedTabs.books = 'vouchers'
}

const example = workbenchModules.find(module => module.label === ledgerModuleLabel)
const exampleView = computed(() => {
  const label = activeGroup.value.tabs.find(item => item.id === tab.value)?.label
  if (!example || !label) return undefined
  const sampling = tab.value === 'samples' || tab.value === 'random'
  const source = example.views.find(view => view.label === (sampling ? '抽凭清单' : label))
  if (!source) return undefined
  const method = tab.value === 'samples' ? '金额筛选' : '随机选样'
  const records = sampling ? source.records.filter(record => record.details.some(([name, value]) => name === '抽样方式' && value === method)) : source.records
  return { label: activeGroup.value.label, views: [{ ...source, label, records }] }
})
</script>

<template>
  <div class="org-workbench">
    <WorkbenchToolbar v-model="period" :read-only-period="Boolean(projectId)">
      <WorkbenchTabs :key="group" :active="tab" :aria-label="activeGroup.label + '功能'">
        <button v-for="item in activeGroup.tabs" :key="item.id" type="button" class="org-tab" :aria-pressed="tab === item.id" @click="selectedTabs[group] = item.id">
          <component :is="item.icon" :size="15" aria-hidden="true" />{{ item.label }}
        </button>
      </WorkbenchTabs>
    </WorkbenchToolbar>
    <template v-if="projectId">
      <AgingWorkspace v-if="tab === 'aging'" :project-id="projectId" :default-date="period.slice(0, 4) + '-12-31'" />
      <CarryoverWorkspace v-if="tab === 'carryover'" :project-id="projectId" />
      <SettlementWorkspace v-if="tab === 'settlement'" :project-id="projectId" />
      <CounterpartyLedger v-if="tab === 'counterparty'" :project-id="projectId" />
      <BalanceLedger v-show="tab === 'balances'" :key="balanceVisit" :project-id="projectId" :initial-batch-id="balanceBatch" :voucher-revision="voucherRevision" @open-voucher="openVoucher" />
      <VoucherSearch v-show="tab === 'search'" :project-id="projectId" :voucher-revision="voucherRevision" />
      <LargeSamplePane v-if="tab === 'samples'" :project-id="projectId" />
      <LargeSamplePane v-if="tab === 'random'" random :project-id="projectId" />
      <VoucherLedger v-show="tab === 'vouchers'" :key="voucherVisit" :project-id="projectId" :initial-batch-id="voucherBatch" :initial-line="linked" @deleted="voucherBatchDeleted" />
    </template>
    <ModuleWorkbench v-else-if="exampleView" :key="tab" :module="exampleView" v-model:period="period" hide-toolbar />
    <section v-else class="panel project-empty-state">
      <h2>{{ activeGroup.tabs.find(item => item.id === tab)?.label }}</h2>
      <p>请在本地项目中使用此功能。</p>
    </section>
  </div>
</template>

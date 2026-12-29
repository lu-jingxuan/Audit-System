<script setup lang="ts">
import { computed, ref } from 'vue'
import type { AgingRun, CounterpartyBatch } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ defaultDate: string; counterparties: CounterpartyBatch[]; aging: AgingRun[]; busy: boolean }>()
const emit = defineEmits<{ create: [name: string, cutoff: string, counterpartyIds: number[], agingIds: number[]] }>()
const name = ref('')
const cutoff = ref(props.defaultDate)
const counterpartyIds = ref<number[]>([])
const agingIds = ref<number[]>([])
const matchingCounterparties = computed(() => props.counterparties.filter(item => item.endDate === cutoff.value))
const matchingAging = computed(() => props.aging.filter(item => item.cutoff === cutoff.value))

function resetSources() {
  counterpartyIds.value = []
  agingIds.value = []
}
</script>

<template>
  <form class="confirmation-batch-form" @submit.prevent="emit('create', name, cutoff, counterpartyIds, agingIds)">
    <div class="confirmation-batch-fields">
      <label>批次名称<input v-model.trim="name" :disabled="busy" required></label>
      <label>函证基准日<input v-model="cutoff" type="date" :disabled="busy" required @change="resetSources"></label>
    </div>
    <div class="confirmation-batch-fields">
      <fieldset :disabled="busy">
        <legend>往来明细</legend>
        <label v-for="item in matchingCounterparties" :key="item.id" class="confirmation-source">
          <input v-model="counterpartyIds" type="checkbox" :value="item.id">
          <span>#{{ item.id }} · {{ item.unitName }} · {{ item.ledger }} · {{ item.basis }} · {{ item.layer }} · {{ item.fileName }}</span>
        </label>
        <p v-if="!matchingCounterparties.length">本基准日暂无往来明细。</p>
      </fieldset>
      <fieldset :disabled="busy">
        <legend>账龄报告</legend>
        <label v-for="item in matchingAging" :key="item.id" class="confirmation-source">
          <input v-model="agingIds" type="checkbox" :value="item.id">
          <span>#{{ item.id }} · {{ item.unitName }} · {{ item.ledger }} · {{ item.basis }} · {{ item.layer }}</span>
        </label>
        <p v-if="!matchingAging.length">本基准日暂无账龄报告。</p>
      </fieldset>
    </div>
    <p>同一账套和口径各选一份同类来源。银行账户和零余额对象可在建批后手工登记。</p>
    <button class="button strong" type="submit" :disabled="busy || !name || !cutoff">建立函证批次</button>
  </form>
</template>

<style scoped>
.confirmation-batch-form { display: grid; gap: 10px; padding: 12px 18px; border-top: 1px solid var(--line); }
.confirmation-batch-form p { margin: 0; color: var(--muted); font-size: 12px; }
.confirmation-batch-form > .button { justify-self: start; }
.confirmation-batch-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(230px, 1fr)); gap: 8px; }
.confirmation-batch-fields label { display: grid; gap: 4px; min-width: 0; font-size: 12px; color: var(--text-secondary); }
.confirmation-batch-fields label > input:not([type='checkbox']) { min-height: 30px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.confirmation-batch-fields fieldset { min-width: 0; max-height: 165px; overflow: auto; border: 1px solid var(--line); border-radius: 6px; margin: 0; padding: 6px 8px; }
.confirmation-batch-fields legend { padding: 0 4px; font-size: 12px; }
.confirmation-batch-fields .confirmation-source { display: flex; align-items: start; gap: 6px; padding: 3px 0; overflow-wrap: anywhere; }
.confirmation-source input { accent-color: var(--accent); flex: none; }
</style>

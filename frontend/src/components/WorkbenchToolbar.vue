<script setup lang="ts">
import AuditPeriodSelect from './AuditPeriodSelect.vue'

defineProps<{ readOnlyPeriod?: boolean }>()
const period = defineModel<string>({ required: true })
</script>

<template>
  <div class="org-toolbar">
    <slot />
    <div v-if="!readOnlyPeriod" class="workspace-controls">
      <span class="workspace-scope">集团及全部下属公司</span>
      <AuditPeriodSelect v-model="period" />
    </div>
  </div>
</template>

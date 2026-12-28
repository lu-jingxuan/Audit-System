<script setup lang="ts">
import AppSelect from './AppSelect.vue'

const period = defineModel<string>({ required: true })
const periods = ['2025 年度', '2024 年度'].map(year => ({ value: year, label: year }))
</script>

<template>
  <AppSelect v-model="period" label="审计年度" :options="periods" />
</template>

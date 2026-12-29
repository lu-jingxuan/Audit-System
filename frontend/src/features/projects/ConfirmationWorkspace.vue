<script setup lang="ts">
import { ref } from 'vue'
import { ClipboardCheck, ListCheck } from '../../icons/keyline'
import WorkbenchTabs from '../../components/WorkbenchTabs.vue'
import ConfirmationAlternatives from './ConfirmationAlternatives.vue'
import ConfirmationDifferences from './ConfirmationDifferences.vue'
import ConfirmationLetters from './ConfirmationLetters.vue'
import ConfirmationSelection from './ConfirmationSelection.vue'
import ConfirmationTracking from './ConfirmationTracking.vue'
import ConfirmationVerification from './ConfirmationVerification.vue'

defineProps<{ projectId: number; defaultDate: string }>()
const tab = ref<'selection' | 'verification' | 'letters' | 'tracking' | 'followup'>('selection')
const verificationBatch = ref<number>()
const letterBatch = ref<number>()
const trackingBatch = ref<number>()
const differenceBatch = ref<number>()
const alternativeBatch = ref<number>()
const followupTab = ref<'differences' | 'alternatives'>('differences')

function openAlternatives(id: number) {
  alternativeBatch.value = id
  followupTab.value = 'alternatives'
  tab.value = 'followup'
}

function openDifferences(id: number) {
  differenceBatch.value = id
  followupTab.value = 'differences'
  tab.value = 'followup'
}

function openTracking(id: number) {
  trackingBatch.value = id
  tab.value = 'tracking'
}

function openLetters(id: number) {
  letterBatch.value = id
  tab.value = 'letters'
}

function openVerification(id: number) {
  verificationBatch.value = id
  tab.value = 'verification'
}
</script>

<template>
  <div class="org-workbench">
    <WorkbenchTabs class="org-toolbar" :active="tab" aria-label="函证管理功能">
      <button class="org-tab" type="button" :aria-pressed="tab === 'selection'" @click="tab = 'selection'"><ListCheck :size="15" aria-hidden="true" />函证选样</button>
      <button class="org-tab" type="button" :aria-pressed="tab === 'verification'" @click="tab = 'verification'"><ClipboardCheck :size="15" aria-hidden="true" />信息核验</button>
      <button class="org-tab" type="button" :aria-pressed="tab === 'letters'" @click="tab = 'letters'"><ListCheck :size="15" aria-hidden="true" />函件草稿</button>
      <button class="org-tab" type="button" :aria-pressed="tab === 'tracking'" @click="tab = 'tracking'"><ClipboardCheck :size="15" aria-hidden="true" />收发跟踪</button>
      <button class="org-tab" type="button" :aria-pressed="tab === 'followup'" @click="tab = 'followup'"><ListCheck :size="15" aria-hidden="true" />差异与替代</button>
    </WorkbenchTabs>
    <ConfirmationSelection v-show="tab === 'selection'" :project-id="projectId" :default-date="defaultDate" @verify="openVerification" />
    <ConfirmationVerification v-if="tab === 'verification'" :project-id="projectId" :initial-batch-id="verificationBatch" @letters="openLetters" />
    <ConfirmationLetters v-if="tab === 'letters'" :project-id="projectId" :initial-batch-id="letterBatch ?? verificationBatch" @tracking="openTracking" />
    <ConfirmationTracking v-if="tab === 'tracking'" :project-id="projectId" :initial-batch-id="trackingBatch ?? letterBatch ?? verificationBatch" @differences="openDifferences" @alternatives="openAlternatives" />
    <template v-if="tab === 'followup'">
      <WorkbenchTabs :active="followupTab" aria-label="差异与替代功能">
        <button class="org-tab" type="button" :aria-pressed="followupTab === 'differences'" @click="followupTab = 'differences'">差异调节</button>
        <button class="org-tab" type="button" :aria-pressed="followupTab === 'alternatives'" @click="followupTab = 'alternatives'">替代测试</button>
      </WorkbenchTabs>
      <ConfirmationDifferences v-if="followupTab === 'differences'" :project-id="projectId" :initial-batch-id="differenceBatch ?? trackingBatch ?? letterBatch ?? verificationBatch" />
      <ConfirmationAlternatives v-else :project-id="projectId" :initial-batch-id="alternativeBatch ?? trackingBatch ?? letterBatch ?? verificationBatch" />
    </template>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { CSSProperties } from 'vue'

const props = defineProps<{ active: string | number }>()
const toolbar = ref<HTMLElement>()
const selectionStyle = ref<CSSProperties>()
let observer: ResizeObserver | undefined

function positionSelection() {
  const current = toolbar.value?.querySelector<HTMLButtonElement>('.org-tab[aria-pressed="true"]')
  if (!current?.offsetWidth) {
    selectionStyle.value = undefined
    return
  }
  selectionStyle.value = {
    width: current.offsetWidth + 'px',
    height: current.offsetHeight + 'px',
    transform: 'translate(' + current.offsetLeft + 'px, ' + current.offsetTop + 'px)',
  }
}

watch(() => props.active, positionSelection, { flush: 'post' })
onMounted(() => {
  const nav = toolbar.value
  if (!nav) return
  positionSelection()
  observer = new ResizeObserver(positionSelection)
  observer.observe(nav)
  nav.querySelectorAll('.org-tab').forEach(button => observer?.observe(button))
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<template>
  <nav ref="toolbar" class="org-tabs workbench-tabs" :class="{ 'has-selection': selectionStyle }">
    <span v-if="selectionStyle" class="workbench-tab-selection" :style="selectionStyle" aria-hidden="true"></span>
    <slot />
  </nav>
</template>

<style scoped>
.workbench-tabs { position: relative; justify-content: flex-start; isolation: isolate; }
.workbench-tabs :slotted(.org-tab) { position: relative; z-index: 1; }
.workbench-tabs.has-selection :slotted(.org-tab[aria-pressed="true"]) { background: transparent; }

.workbench-tab-selection {
  position: absolute;
  top: 0;
  left: 0;
  border-radius: 6px;
  background: var(--active-bg);
  pointer-events: none;
}

@media (prefers-reduced-motion: no-preference) {
  .workbench-tab-selection { transition: transform 190ms ease-out, width 190ms ease-out, height 190ms ease-out; }
}
</style>

<script setup lang="ts" generic="T extends string | number">
import { computed, nextTick, onBeforeUnmount, ref, useId } from 'vue'
import type { CSSProperties } from 'vue'
import { ChevronDown } from '../icons/keyline'

const props = defineProps<{
  label: string
  options: readonly { value: T; label: string }[]
  disabled?: boolean
  fullWidth?: boolean
  menuTarget?: HTMLElement
}>()
const value = defineModel<T>({ required: true })
const trigger = ref<HTMLButtonElement>()
const list = ref<HTMLElement>()
const open = ref(false)
const activeIndex = ref(0)
const listId = useId()
const menuStyle = ref<CSSProperties>({})
const selectedIndex = computed(() => props.options.findIndex(option => option.value === value.value))
const selectedLabel = computed(() => props.options[selectedIndex.value]?.label ?? '请选择')

function close() {
  if (!open.value) return
  open.value = false
  document.removeEventListener('pointerdown', onOutsidePointer, true)
  window.removeEventListener('resize', close)
  window.removeEventListener('scroll', onScroll, true)
}

function onOutsidePointer(event: PointerEvent) {
  const target = event.target
  if (target instanceof Node && !list.value?.contains(target) && !trigger.value?.contains(target)) close()
}

function onScroll(event: Event) {
  if (event.target !== list.value) close()
}

function focusOption(index: number) {
  activeIndex.value = index
  nextTick(() => list.value?.children.item(index)?.scrollIntoView({ block: 'nearest' }))
}

function show(index = Math.max(0, selectedIndex.value)) {
  if (props.disabled || !props.options.length || !trigger.value) return
  const anchor = trigger.value.getBoundingClientRect()
  const below = window.innerHeight - anchor.bottom - 10
  const above = anchor.top - 10
  const height = Math.min(242, props.options.length * 30 + 10)
  const aboveTrigger = below < height && above > below
  const preferredWidth = props.fullWidth ? anchor.width : Math.max(anchor.width, 145)
  const width = Math.min(window.innerWidth - 16, preferredWidth)
  menuStyle.value = {
    width: width + 'px',
    left: Math.max(8, Math.min(anchor.left, window.innerWidth - width - 8)) + 'px',
    maxHeight: Math.min(242, aboveTrigger ? above : below) + 'px',
    ...(aboveTrigger ? { bottom: window.innerHeight - anchor.top + 5 + 'px' } : { top: anchor.bottom + 5 + 'px' }),
  }
  open.value = true
  focusOption(index)
  document.addEventListener('pointerdown', onOutsidePointer, true)
  window.addEventListener('resize', close)
  window.addEventListener('scroll', onScroll, true)
}

function choose(index: number) {
  const option = props.options[index]
  if (option) value.value = option.value
  close()
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Tab') {
    close()
    return
  }

  const last = props.options.length - 1
  if (last < 0) return
  switch (event.key) {
    case 'ArrowDown':
      event.preventDefault()
      if (open.value) focusOption(Math.min(last, activeIndex.value + 1))
      else show()
      break
    case 'ArrowUp':
      event.preventDefault()
      if (open.value) focusOption(Math.max(0, activeIndex.value - 1))
      else show(selectedIndex.value < 0 ? last : selectedIndex.value)
      break
    case 'Home':
    case 'End':
      if (open.value) {
        event.preventDefault()
        focusOption(event.key === 'Home' ? 0 : last)
      }
      break
    case 'Enter':
    case ' ':
      event.preventDefault()
      if (open.value) choose(activeIndex.value)
      else show()
      break
    case 'Escape':
      if (open.value) {
        event.preventDefault()
        event.stopPropagation()
        close()
      }
      break
    default:
      if (event.key.length !== 1 || event.ctrlKey || event.altKey || event.metaKey) return
      const letter = event.key.toLocaleLowerCase()
      const next = props.options.findIndex((option, index) =>
        index > activeIndex.value && option.label.toLocaleLowerCase().startsWith(letter),
      )
      const match = next >= 0 ? next : props.options.findIndex(option => option.label.toLocaleLowerCase().startsWith(letter))
      if (match >= 0) {
        event.preventDefault()
        if (open.value) focusOption(match)
        else choose(match)
      }
  }
}

onBeforeUnmount(close)
</script>

<template>
  <button
    ref="trigger"
    type="button"
    class="app-select"
    :class="{ 'app-select-wide': fullWidth }"
    role="combobox"
    :aria-label="label"
    aria-haspopup="listbox"
    :aria-expanded="open"
    :aria-controls="open ? listId : undefined"
    :aria-activedescendant="open ? listId + '-' + activeIndex : undefined"
    :disabled="disabled || !options.length"
    @click="open ? close() : show()"
    @keydown="onKeydown"
    @blur="close"
  >
    <span>{{ selectedLabel }}</span>
    <ChevronDown :size="14" />
  </button>
  <Teleport :to="menuTarget ?? 'body'">
    <div
      v-if="open"
      :id="listId"
      ref="list"
      class="app-select-menu"
      role="listbox"
      :aria-label="label"
      :style="menuStyle"
    >
      <div
        v-for="(option, index) in options"
        :id="listId + '-' + index"
        :key="option.value"
        class="app-select-option"
        :class="{ 'app-select-active': activeIndex === index }"
        role="option"
        :aria-selected="option.value === value"
        @mousedown.prevent
        @mousemove="activeIndex = index"
        @click="choose(index)"
      >
        <span>{{ option.label }}</span>
        <svg v-if="option.value === value" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <path d="M5 12L9.66667 17L19 7" />
        </svg>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.app-select {
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
  min-height: 30px;
  padding: 0 8px;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: var(--surface);
  color: var(--text-secondary);
  font-size: 12px;
  line-height: 1.35;
  text-align: left;
}
.app-select:hover:not(:disabled) { background: var(--hover); border-color: #d1d5db; }
.app-select[aria-expanded="true"] { border-color: var(--accent); }
.app-select > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.app-select > svg { flex: none; color: var(--muted); }
.app-select[aria-expanded="true"] > svg { transform: rotate(180deg); }
.app-select-wide { width: 100%; min-height: 31px; }
.app-select-menu {
  position: fixed;
  z-index: 20;
  overflow: auto;
  overscroll-behavior: contain;
  scrollbar-width: thin;
  padding: 4px;
  border: 1px solid var(--line);
  border-radius: 7px;
  background: var(--surface);
  color: var(--text-secondary);
  box-shadow: 0 5px 16px #1826371f;
  font-size: 12px;
}
.app-select-option {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  min-height: 30px;
  padding: 5px 7px;
  border-radius: 5px;
  cursor: pointer;
}
.app-select-option > span { min-width: 0; overflow-wrap: anywhere; }
.app-select-option > svg { flex: none; }
.app-select-option[aria-selected="true"] { color: var(--accent); }
.app-select-active { background: var(--hover); }
.app-select-active[aria-selected="true"] { background: var(--accent-soft); }
</style>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import WorkbenchTabs from '../../components/WorkbenchTabs.vue'
import WorkbenchToolbar from '../../components/WorkbenchToolbar.vue'
import DeleteRecordButton from '../../components/DeleteRecordButton.vue'
import AppSelect from '../../components/AppSelect.vue'
import EquityRelationships from './EquityRelationships.vue'
import ConsolidationScope from './ConsolidationScope.vue'
import LedgerMappings from './LedgerMappings.vue'
import {
  BuildingOffice, ChevronDown, ChevronRight, CircleCheck, Database,
  Factory, GitBranch, Link, Search, Layers,
  Network, Close,
} from '../../icons/keyline'
import { entities as sampleEntities, type Entity, type EntityKind } from './organization'
import type { Unit, UnitInput } from '../../../bindings/audit-system/backend/internal/organization/models'

const props = defineProps<{ projectId?: number; auditYear?: number }>()
const period = defineModel<string>('period', { required: true })

const views = [
  { id: 'structure', label: '组织架构', icon: Network, description: '浏览集团、子集团及单体公司的层级关系。' },
  { id: 'ownership', label: '股权关系', icon: GitBranch, description: '查看上级组织、直接持股比例与合并方式。' },
  { id: 'scope', label: '合并范围', icon: Layers, description: '核对本期纳入合并的实体及处理方法。' },
  { id: 'accounts', label: '账套映射', icon: Link, description: '核对组织对应的账套，定位待映射公司。' },
] as const

type View = typeof views[number]['id']

const entityIcons: Record<EntityKind, typeof BuildingOffice> = {
  集团主体: BuildingOffice,
  子集团: Network,
  单体公司: Factory,
}
const entityTones: Record<EntityKind, string> = {
  集团主体: 'violet',
  子集团: 'teal',
  单体公司: 'slate',
}
const scopeOptions = [
  { value: 'all', label: '全部范围' },
  { value: 'in', label: '纳入合并' },
  { value: 'out', label: '未纳入' },
]
const accountOptions = [
  { value: 'all', label: '全部账套' },
  { value: 'in', label: '已映射' },
  { value: 'out', label: '待映射' },
]
const activeUnits = ref<Unit[]>([])
const kindOptions = ['集团主体', '子集团', '单体公司'].map(kind => ({ value: kind, label: kind }))
const loading = ref(false)
const loadError = ref('')
const editingId = ref<number | null>(null)
const draft = ref<UnitInput>({ code: '', name: '', kind: '集团主体', region: '', parentId: 0 })
const editorCode = ref<HTMLInputElement>()
const parentOptions = computed(() => [{ value: 0, label: '无上级' }, ...activeUnits.value.filter(item => item.id !== editingId.value).map(unit => ({ value: unit.id, label: unit.name + ' · ' + unit.code }))])
const saving = ref(false)
const saveError = ref('')
const notice = ref('')
const isLive = computed(() => props.projectId !== undefined)

const entities = computed<Entity[]>(() => {
  if (!isLive.value) return sampleEntities
  const codeByID = new Map(activeUnits.value.map(unit => [unit.id, unit.code]))
  return activeUnits.value.map(unit => ({
    id: unit.id, code: unit.code, name: unit.name, type: unit.kind as EntityKind,
    parent: codeByID.get(unit.parentId) ?? null, region: unit.region,
    ownership: null, included: false, account: null, method: '不纳入',
  }))
})
const byCode = computed(() => new Map(entities.value.map(entity => [entity.code, entity])))
const childrenByParent = computed(() => {
  const children = new Map<string | null, Entity[]>()
  for (const entity of entities.value) {
    const siblings = children.get(entity.parent) ?? []
    siblings.push(entity)
    children.set(entity.parent, siblings)
  }
  return children
})
const branches = computed(() => entities.value.filter(entity => childrenByParent.value.has(entity.code)).map(entity => entity.code))
const view = ref<View>('structure')
const query = ref('')
const filter = ref('all')
const expanded = ref(new Set(branches.value))
const selectedCode = ref('HQ')
const searchableQuery = computed(() => query.value.trim().toLocaleLowerCase())
const currentView = computed(() => views.find(item => item.id === view.value) ?? views[0])
const allExpanded = computed(() => branches.value.every(code => expanded.value.has(code)))

const matches = computed(() => entities.value.filter(entity =>
  [entity.name, entity.code, entity.region, entity.account ?? ''].some(value => value.toLocaleLowerCase().includes(searchableQuery.value)),
))

const treeVisible = computed(() => {
  if (!searchableQuery.value) return null
  const codes = new Set<string>()
  for (const entity of matches.value) {
    let cursor: Entity | undefined = entity
    while (cursor && !codes.has(cursor.code)) {
      codes.add(cursor.code)
      cursor = cursor.parent ? byCode.value.get(cursor.parent) : undefined
    }
  }
  return codes
})

const treeRows = computed(() => {
  const rows: { entity: Entity; depth: number; branch: boolean }[] = []
  function visit(parent: string | null, depth: number) {
    for (const entity of childrenByParent.value.get(parent) ?? []) {
      if (treeVisible.value && !treeVisible.value.has(entity.code)) continue
      const branch = childrenByParent.value.has(entity.code)
      rows.push({ entity, depth, branch })
      if (branch && (treeVisible.value || expanded.value.has(entity.code))) visit(entity.code, depth + 1)
    }
  }
  visit(null, 0)
  return rows
})

const tableRows = computed(() => matches.value.filter(entity => {
  if (view.value === 'ownership') return entity.ownership !== null
  if (view.value === 'accounts' && !entity.included) return false
  if (filter.value === 'all') return true
  const positive = view.value === 'scope' ? entity.included : !!entity.account
  return filter.value === 'in' ? positive : !positive
}))

const visibleEntities = computed(() => view.value === 'structure' ? treeRows.value.map(row => row.entity) : tableRows.value)
const selected = computed(() => visibleEntities.value.find(entity => entity.code === selectedCode.value) ?? visibleEntities.value[0])
const parentName = (entity: Entity) => byCode.value.get(entity.parent ?? '')?.name ?? '—'

function openView(id: View) {
  notice.value = ''
  editingId.value = null
  view.value = id
  filter.value = 'all'
  query.value = ''
}

function toggleBranch(code: string) {
  const next = new Set(expanded.value)
  if (next.has(code)) next.delete(code)
  else next.add(code)
  expanded.value = next
}
async function loadUnits() {
  if (props.projectId === undefined || loading.value) return
  loading.value = true
  loadError.value = ''
  try {
    const { ListOrganizationUnits } = await import('../../../bindings/audit-system/backend/app/workbench')
    activeUnits.value = await ListOrganizationUnits(props.projectId)
    expanded.value = new Set(branches.value)
  } catch (error) {
    console.error('Cannot load organization units', error)
    loadError.value = '集团组织加载失败，请重试。'
  } finally {
    loading.value = false
  }
}

function startEditing(entity?: Entity) {
  notice.value = ''
  const unit = entity && activeUnits.value.find(item => item.id === entity.id)
  editingId.value = unit?.id ?? 0
  saveError.value = ''
  draft.value = unit
    ? { code: unit.code, name: unit.name, kind: unit.kind, region: unit.region, parentId: unit.parentId }
    : { code: '', name: '', kind: activeUnits.value.length ? '单体公司' : '集团主体', region: '', parentId: selected.value?.id ?? 0 }
  nextTick(() => editorCode.value?.focus())
}

async function saveUnit() {
  if (props.projectId === undefined || editingId.value === null || saving.value) return
  saving.value = true
  saveError.value = ''
  try {
    const { SaveOrganizationUnit } = await import('../../../bindings/audit-system/backend/app/workbench')
    const unit = await SaveOrganizationUnit(props.projectId, editingId.value, draft.value)
    activeUnits.value = [...activeUnits.value.filter(item => item.id !== unit.id), unit].sort((left, right) => left.id - right.id)
    query.value = ''
    expanded.value = new Set(branches.value)
    selectedCode.value = unit.code
    editingId.value = null
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    const validationMessages = ['循环引用', '包含循环', '属于当前项目', '已使用此组织编号', '请输入', '请选择', '已不存在']
    if (validationMessages.some(fragment => message.includes(fragment))) saveError.value = message
    else {
      console.error('Cannot save organization unit', error)
      saveError.value = '组织保存失败，请重试。'
    }
  } finally {
    saving.value = false
  }
}

async function deleteUnit(id: number) {
  if (props.projectId === undefined) return
  notice.value = ''
  const { DeleteOrganizationUnit } = await import('../../../bindings/audit-system/backend/app/workbench')
  await DeleteOrganizationUnit(props.projectId, id)
  const parent = activeUnits.value.find(unit => unit.id === id)?.parentId
  activeUnits.value = activeUnits.value.filter(unit => unit.id !== id)
  selectedCode.value = activeUnits.value.find(unit => unit.id === parent)?.code ?? ''
  notice.value = '组织已删除。'
}

onMounted(loadUnits)
</script>

<template>
  <div class="org-page">
    <section class="org-workbench" aria-label="集团组织管理">
      <WorkbenchToolbar v-model="period" :read-only-period="isLive">
        <WorkbenchTabs :active="view" aria-label="集团组织功能">
          <button v-for="item in views" :key="item.id" class="org-tab" :aria-pressed="view === item.id" @click="openView(item.id)">
            <component :is="item.icon" :size="15" />{{ item.label }}
          </button>
        </WorkbenchTabs>
      </WorkbenchToolbar>

      <EquityRelationships v-if="projectId && auditYear && view === 'ownership'" :project-id="projectId" :audit-year="auditYear" :units="activeUnits" />
      <ConsolidationScope v-else-if="projectId && auditYear && view === 'scope'" :project-id="projectId" :audit-year="auditYear" :units="activeUnits" />
      <LedgerMappings v-else-if="projectId && auditYear && view === 'accounts'" :project-id="projectId" :audit-year="auditYear" :units="activeUnits" />
      <div v-else class="org-layout">
        <section class="org-list" :aria-label="currentView.label">
          <header class="org-list-heading">
            <div><h2>{{ currentView.label }}</h2><p>{{ currentView.description }}</p></div>
            <div class="org-heading-actions">
              <button v-if="isLive" type="button" class="button strong" :disabled="loading || saving || !!loadError" @click="startEditing()">新增组织</button>
              <button v-if="view === 'structure' && branches.length" class="button" :disabled="!!searchableQuery" @click="expanded = allExpanded ? new Set() : new Set(branches)">
                {{ allExpanded ? '全部收起' : '全部展开' }}
              </button>
            </div>
          </header>

          <div class="org-controls">
            <div class="org-search">
              <Search :size="16" />
              <input v-model="query" aria-label="搜索组织" placeholder="搜索公司、地区或账套">
              <button v-if="query" class="icon-button" aria-label="清除搜索" @click="query = ''"><Close :size="16" /></button>
            </div>
            <AppSelect v-if="view === 'scope' || view === 'accounts'" v-model="filter" :label="view === 'scope' ? '筛选合并范围' : '筛选账套状态'" :options="view === 'scope' ? scopeOptions : accountOptions" />
          </div>

          <p v-if="notice" class="org-state" role="status">{{ notice }}</p>
          <div v-if="loading" class="org-state" role="status">正在加载集团组织…</div>
          <div v-else-if="loadError" class="org-state">
            <p role="alert">{{ loadError }}</p><button type="button" class="button" @click="loadUnits">重新加载</button>
          </div>
          <div v-else-if="view === 'structure'" class="org-tree">
            <div v-for="row in treeRows" :key="row.entity.code" class="org-tree-row" :class="{ chosen: selected?.code === row.entity.code }" :style="{ '--tree-depth': row.depth }">
              <button v-if="row.branch" class="icon-button org-expand" :aria-expanded="expanded.has(row.entity.code) || !!searchableQuery" :aria-label="(expanded.has(row.entity.code) || searchableQuery ? '收起' : '展开') + row.entity.name" :disabled="!!searchableQuery" @click="toggleBranch(row.entity.code)">
                <component :is="expanded.has(row.entity.code) || searchableQuery ? ChevronDown : ChevronRight" :size="16" />
              </button>
              <span v-else class="org-leaf"></span>
              <button class="org-entity-button" :aria-pressed="selected?.code === row.entity.code" @click="selectedCode = row.entity.code">
                <span class="org-icon org-entity-icon" :class="entityTones[row.entity.type]"><component :is="entityIcons[row.entity.type]" :size="16" /></span>
                <span class="org-entity-name">{{ row.entity.name }}<small>{{ row.entity.code }}{{ row.entity.region ? ' · ' + row.entity.region : '' }}</small></span>
                <span class="org-type">{{ row.entity.type }}</span>
              </button>
            </div>
            <p v-if="!treeRows.length" class="org-empty">{{ isLive && !query ? '该项目还没有组织记录。' : '未找到符合条件的组织。' }}</p>
          </div>

          <div v-else class="org-table-scroll">
            <table class="org-table">
              <thead><tr>
                <th scope="col">组织</th>
                <template v-if="view === 'ownership'"><th scope="col">直接上级</th><th scope="col">直接持股</th></template>
                <template v-else-if="view === 'scope'"><th scope="col">合并状态</th><th scope="col">处理方式</th></template>
                <template v-else><th scope="col">账套编号</th><th scope="col">映射状态</th></template>
              </tr></thead>
              <tbody>
                <tr v-for="entity in tableRows" :key="entity.code" :class="{ chosen: selected?.code === entity.code }">
                  <td><button class="org-entity-button" :aria-pressed="selected?.code === entity.code" @click="selectedCode = entity.code"><span class="org-icon org-entity-icon" :class="entityTones[entity.type]"><component :is="entityIcons[entity.type]" :size="16" /></span><span>{{ entity.name }}</span></button></td>
                  <template v-if="view === 'ownership'"><td>{{ parentName(entity) }}</td><td class="org-number">{{ entity.ownership }}%</td></template>
                  <template v-else-if="view === 'scope'"><td><span class="org-status" :class="{ positive: entity.included }">{{ entity.included ? '纳入合并' : '未纳入' }}</span></td><td>{{ entity.method }}</td></template>
                  <template v-else><td class="org-number">{{ entity.account ?? '—' }}</td><td><span class="org-status" :class="entity.account ? 'positive' : 'waiting'">{{ entity.account ? '已映射' : '待映射' }}</span></td></template>
                </tr>
                <tr v-if="!tableRows.length"><td colspan="3" class="org-empty">未找到符合条件的组织。</td></tr>
              </tbody>
            </table>
          </div>
          <footer class="org-list-footer"><span>显示 {{ visibleEntities.length }} 个组织</span></footer>
        </section>

        <aside class="org-details" aria-label="组织详情">
          <template v-if="editingId !== null">
            <h3>{{ editingId === 0 ? '新增组织' : '编辑组织' }}</h3>
            <form class="org-editor" @submit.prevent="saveUnit">
              <label>组织编号<input ref="editorCode" v-model.trim="draft.code" required :disabled="saving"></label>
              <label>组织名称<input v-model.trim="draft.name" required :disabled="saving"></label>
              <div class="org-editor-field"><span>组织类型</span>
                <AppSelect v-model="draft.kind" label="组织类型" :options="kindOptions" :disabled="saving" full-width />
              </div>
              <div class="org-editor-field"><span>上级组织</span>
                <AppSelect v-model="draft.parentId" label="上级组织" :options="parentOptions" :disabled="saving" full-width />
              </div>
              <label>地区<input v-model.trim="draft.region" :disabled="saving"></label>
              <p v-if="saveError" class="org-editor-error" role="alert">{{ saveError }}</p>
              <div class="org-editor-actions">
                <button type="button" class="button" :disabled="saving" @click="editingId = null">取消</button>
                <button type="submit" class="button strong" :disabled="saving">{{ saving ? '正在保存…' : '保存组织' }}</button>
              </div>
            </form>
          </template>
          <template v-else-if="selected">
            <header class="org-details-header">
              <span class="org-icon" :class="entityTones[selected.type]"><component :is="entityIcons[selected.type]" :size="18" /></span>
              <div><span class="org-detail-caption">{{ selected.type }} · {{ selected.code }}</span><h3>{{ selected.name }}</h3></div>
            </header>
            <dl>
              <div><dt><Network :size="16" />上级组织</dt><dd>{{ parentName(selected) }}</dd></div>
              <div v-if="isLive"><dt>地区</dt><dd>{{ selected.region || '—' }}</dd></div>
              <template v-else>
              <div><dt><GitBranch :size="16" />直接持股</dt><dd class="org-number">{{ selected.ownership === null ? '—' : selected.ownership + '%' }}</dd></div>
              <div><dt><CircleCheck :size="16" />合并范围</dt><dd><span class="org-status" :class="{ positive: selected.included }">{{ selected.included ? '纳入合并' : '未纳入' }}</span></dd></div>
              <div><dt><Layers :size="16" />处理方式</dt><dd>{{ selected.method }}</dd></div>
              <div><dt><Database :size="16" />映射账套</dt><dd class="org-number">{{ selected.account ?? (selected.included ? '待映射' : '—') }}</dd></div>
              </template>
            </dl>
            <div v-if="isLive && selected.id" class="org-record-actions">
              <button type="button" class="button" :disabled="loading || saving" @click="startEditing(selected)">编辑组织</button>
              <DeleteRecordButton label="删除组织" :record-id="selected.id" :record-name="selected.name + ' · ' + selected.code" :remove="deleteUnit" :disabled="loading || saving" />
            </div>
          </template>
          <p v-else class="org-empty">选择一个组织查看详情。</p>
        </aside>
      </div>
    </section>
  </div>
</template>

<style src="../../components/workbench.css"></style>
<style scoped>
.org-heading-actions, .org-editor-actions { display: flex; flex-wrap: wrap; gap: 6px; }
.org-editor { display: grid; gap: 10px; margin-top: 12px; }
.org-editor label, .org-editor-field { display: grid; gap: 4px; font-size: 12px; color: var(--text-secondary); }
.org-editor input { min-width: 0; min-height: 31px; padding: 5px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.org-editor-actions { justify-content: flex-end; }
.org-editor-error { color: #a12d32; font-size: 12px; overflow-wrap: anywhere; }
.org-state { padding: 12px 18px; font-size: 12px; color: var(--muted); }
.org-state .button { margin-top: 8px; }
</style>

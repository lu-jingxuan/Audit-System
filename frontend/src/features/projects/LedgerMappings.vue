<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import DeleteRecordButton from '../../components/DeleteRecordButton.vue'
import AppSelect from '../../components/AppSelect.vue'
import { Link, Search, Close } from '../../icons/keyline'
import type { LedgerMapping, LedgerMappingInput, Unit } from '../../../bindings/audit-system/backend/internal/organization/models'

const props = defineProps<{ projectId: number; auditYear: number; units: Unit[] }>()
const mappings = ref<LedgerMapping[]>([])
const query = ref('')
const roleFilter = ref('')
const selectedId = ref<number>()
const editingId = ref<number | null>(null)
const draft = ref<LedgerMappingInput>()
const loading = ref(false)
const saving = ref(false)
const loadError = ref('')
const saveError = ref('')
const notice = ref('')

const unitOptions = computed(() => [{ value: 0, label: '请选择单位' }, ...props.units.map(unit => ({ value: unit.id, label: unit.name + ' · ' + unit.code }))])
const bookLayers = ['单体账', '客户合并账', '客户抵销账'].map(value => ({ value, label: value }))
const sourceKinds = ['只读直连', '备份恢复', '标准导出'].map(value => ({ value, label: value }))
const sourceRoles = ['主来源', '备选来源'].map(value => ({ value, label: value }))
const roleOptions = [
  { value: '', label: '全部来源' },
  ...sourceRoles,
  { value: 'uncovered', label: '主来源待确认' },
]
const uncovered = computed(() => mappings.value.filter(row => !row.primaryCovered).length)
const results = computed(() => {
  const term = query.value.trim().toLocaleLowerCase()
  return mappings.value.filter(row => {
    const matchesRole = !roleFilter.value || (roleFilter.value === 'uncovered' ? !row.primaryCovered : row.sourceRole === roleFilter.value)
    return matchesRole && [row.unitName, row.ledgerCode, row.accountingBasis, row.sourceRef, row.sourceLedger, row.sourceOrg]
      .some(value => value.toLocaleLowerCase().includes(term))
  })
})
const selected = computed(() => results.value.find(row => row.id === selectedId.value) ?? results.value[0])

async function load() {
  if (loading.value) return
  loading.value = true
  loadError.value = ''
  try {
    const { ListLedgerMappings } = await import('../../../bindings/audit-system/backend/app/workbench')
    mappings.value = await ListLedgerMappings(props.projectId)
  } catch (error) {
    console.error('Cannot load ledger mappings', error)
    loadError.value = '账套映射加载失败，请重试。'
  } finally {
    loading.value = false
  }
}

function edit(row?: LedgerMapping) {
  editingId.value = row?.id ?? 0
  saveError.value = ''
  notice.value = ''
  draft.value = row
    ? {
        unitId: row.unitId, ledgerCode: row.ledgerCode, accountingBasis: row.accountingBasis, bookLayer: row.bookLayer,
        sourceKind: row.sourceKind, sourceRef: row.sourceRef, sourceLedger: row.sourceLedger, sourceOrg: row.sourceOrg,
        effectiveFrom: row.effectiveFrom, effectiveTo: row.effectiveTo, sourceRole: row.sourceRole,
      }
    : {
        unitId: selected.value?.unitId ?? props.units[0]?.id ?? 0, ledgerCode: '', accountingBasis: '', bookLayer: '单体账',
        sourceKind: '只读直连', sourceRef: '', sourceLedger: '', sourceOrg: '', sourceRole: '主来源',
        effectiveFrom: props.auditYear + '-01-01', effectiveTo: props.auditYear + '-12-31',
      }
}

function cancelEdit() {
  editingId.value = null
  draft.value = undefined
  saveError.value = ''
}

async function save() {
  if (editingId.value === null || !draft.value || saving.value) return
  saving.value = true
  saveError.value = ''
  try {
    const { SaveLedgerMapping } = await import('../../../bindings/audit-system/backend/app/workbench')
    selectedId.value = await SaveLedgerMapping(props.projectId, editingId.value, draft.value)
    cancelEdit()
    query.value = ''
    roleFilter.value = ''
    await load()
    notice.value = loadError.value ? '账套映射已保存，请重新加载查看。' : '账套映射已保存。'
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    if (/[\u4e00-\u9fff]/.test(message) && !message.includes('constraint')) saveError.value = message
    else {
      console.error('Cannot save ledger mapping', error)
      saveError.value = '账套映射保存失败，请重试。'
    }
  } finally {
    saving.value = false
  }
}

async function deleteMapping(id: number) {
  notice.value = ''
  const { DeleteLedgerMapping } = await import('../../../bindings/audit-system/backend/app/workbench')
  await DeleteLedgerMapping(props.projectId, id)
  selectedId.value = undefined
  await load()
  notice.value = loadError.value ? '账套映射已删除，请重新加载查看。' : '账套映射已删除。'
}

onMounted(load)
</script>

<template>
  <div class="org-layout ledger-mapping">
    <section class="org-list" aria-label="账套映射列表">
      <header class="org-list-heading">
        <div><h2>账套映射</h2><p>{{ auditYear }} 年度 · 管理各单位的主来源和备选来源</p></div>
        <button type="button" class="button strong" :disabled="!units.length || loading || saving || !!draft || !!loadError" @click="edit()">新增映射</button>
      </header>
      <div class="org-controls">
        <div class="org-search">
          <Search :size="16" />
          <input v-model="query" aria-label="搜索账套映射" placeholder="搜索单位、账簿或来源">
          <button v-if="query" type="button" class="icon-button" aria-label="清除搜索" @click="query = ''"><Close :size="14" /></button>
        </div>
        <AppSelect v-model="roleFilter" label="筛选来源" :options="roleOptions" />
      </div>
      <div v-if="notice" class="ledger-state" role="status">{{ notice }}</div>
      <div v-if="loading" class="ledger-state" role="status">正在加载账套映射…</div>
      <div v-else-if="loadError" class="ledger-state">
        <p role="alert">{{ loadError }}</p><button type="button" class="button" @click="load">重新加载</button>
      </div>
      <template v-else>
        <div v-if="uncovered" class="ledger-state ledger-warning" role="status">
          <span>{{ uncovered }} 条备选来源的期间尚未被主来源覆盖。</span>
          <button type="button" class="button" @click="roleFilter = 'uncovered'">查看待确认</button>
        </div>
        <div class="org-table-scroll">
          <table class="org-table">
            <thead><tr><th scope="col">单位</th><th scope="col">项目账簿</th><th scope="col">源账套</th><th scope="col">来源方式</th><th scope="col">角色</th></tr></thead>
            <tbody>
              <tr v-for="row in results" :key="row.id" :class="{ chosen: selected?.id === row.id }">
                <td><button type="button" class="org-entity-button" :aria-pressed="selected?.id === row.id" :disabled="!!draft || saving" @click="selectedId = row.id">{{ row.unitName }}</button></td>
                <td>{{ row.ledgerCode }} · {{ row.accountingBasis }}</td>
                <td>{{ row.sourceLedger }}<span v-if="row.sourceOrg"> · {{ row.sourceOrg }}</span></td>
                <td>{{ row.sourceKind }}</td>
                <td><span class="org-status" :class="{ positive: row.sourceRole === '主来源', waiting: !row.primaryCovered }">{{ row.sourceRole }}</span></td>
              </tr>
              <tr v-if="!results.length">
                <td colspan="5" class="org-empty">{{ units.length ? '当前筛选条件下没有账套映射。' : '请先在组织架构中添加需要映射的单位。' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <footer class="org-list-footer">显示 {{ results.length }} 条映射</footer>
      </template>
    </section>

    <aside class="org-details" aria-label="账套映射详情">
      <template v-if="draft">
        <h3>{{ editingId === 0 ? '新增账套映射' : '编辑账套映射' }}</h3>
        <form class="ledger-editor" @submit.prevent="save">
          <div class="ledger-field"><span>单位</span><AppSelect v-model="draft.unitId" label="映射单位" :options="unitOptions" :disabled="saving" full-width /></div>
          <label>账簿编号<input v-model.trim="draft.ledgerCode" required :disabled="saving"></label>
          <label>会计基础<input v-model.trim="draft.accountingBasis" placeholder="例如企业会计准则" required :disabled="saving"></label>
          <div class="ledger-field"><span>账套层级</span><AppSelect v-model="draft.bookLayer" label="账套层级" :options="bookLayers" :disabled="saving" full-width /></div>
          <div class="ledger-field"><span>来源方式</span><AppSelect v-model="draft.sourceKind" label="账套来源方式" :options="sourceKinds" :disabled="saving" full-width /></div>
          <label>来源标识<input v-model.trim="draft.sourceRef" placeholder="例如总部财务库、备份批次" required :disabled="saving"></label>
          <label>源账套或账簿编号<input v-model.trim="draft.sourceLedger" required :disabled="saving"></label>
          <label>源核算组织编号<input v-model.trim="draft.sourceOrg" placeholder="账套服务多家公司时填写" :disabled="saving"></label>
          <div class="ledger-dates">
            <label>开始日期<input v-model="draft.effectiveFrom" type="date" required :disabled="saving"></label>
            <label>结束日期<input v-model="draft.effectiveTo" type="date" :min="draft.effectiveFrom" required :disabled="saving"></label>
          </div>
          <div class="ledger-field"><span>来源角色</span><AppSelect v-model="draft.sourceRole" label="来源角色" :options="sourceRoles" :disabled="saving" full-width /></div>
          <p v-if="saveError" class="ledger-error" role="alert">{{ saveError }}</p>
          <div class="ledger-actions">
            <button type="button" class="button" :disabled="saving" @click="cancelEdit">取消</button>
            <button type="submit" class="button strong" :disabled="saving">{{ saving ? '正在保存…' : '保存映射' }}</button>
          </div>
        </form>
      </template>
      <template v-else-if="selected && !loadError">
        <header class="org-details-header">
          <span class="org-icon violet"><Link :size="18" /></span>
          <div><span class="org-detail-caption">{{ selected.unitName }} · {{ selected.ledgerCode }}</span><h3>{{ selected.sourceLedger }}</h3></div>
        </header>
        <dl>
          <div><dt>会计基础</dt><dd>{{ selected.accountingBasis }}</dd></div>
          <div><dt>账套层级</dt><dd>{{ selected.bookLayer }}</dd></div>
          <div><dt>来源方式</dt><dd>{{ selected.sourceKind }}</dd></div>
          <div><dt>来源标识</dt><dd>{{ selected.sourceRef }}</dd></div>
          <div><dt>源核算组织</dt><dd>{{ selected.sourceOrg || '—' }}</dd></div>
          <div><dt>映射期间</dt><dd>{{ selected.effectiveFrom }} 至 {{ selected.effectiveTo }}</dd></div>
          <div><dt>来源角色</dt><dd>{{ selected.sourceRole }}</dd></div>
          <div v-if="!selected.primaryCovered"><dt>待确认</dt><dd>该备选期间未被主来源完整覆盖。</dd></div>
        </dl>
        <div class="org-record-actions">
          <button type="button" class="button" :disabled="saving || loading" @click="edit(selected)">编辑映射</button>
          <DeleteRecordButton label="删除映射" :record-id="selected.id" :record-name="selected.unitName + ' · ' + selected.ledgerCode + ' · ' + selected.sourceLedger" :remove="deleteMapping" :disabled="loading || saving" />
        </div>
      </template>
      <p v-else class="org-empty">选择一条账套映射查看详情。</p>
    </aside>
  </div>
</template>

<style scoped>
.ledger-state { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; padding: 10px 18px; color: var(--muted); font-size: 12px; }
.ledger-warning { margin: 0 12px 8px; border: 1px solid #fed7aa; border-radius: 6px; background: #fff7ed; color: #88420d; }
.ledger-editor { display: grid; gap: 8px; margin-top: 9px; }
.ledger-editor label, .ledger-field { display: grid; min-width: 0; gap: 4px; color: var(--text-secondary); font-size: 12px; }
.ledger-editor input { box-sizing: border-box; min-width: 0; width: 100%; min-height: 31px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.ledger-dates { display: grid; grid-template-columns: repeat(auto-fit, minmax(110px, 1fr)); gap: 7px; }
.ledger-actions { display: flex; flex-wrap: wrap; gap: 7px; }
.ledger-error { color: #a12d32; font-size: 12px; overflow-wrap: anywhere; }
</style>

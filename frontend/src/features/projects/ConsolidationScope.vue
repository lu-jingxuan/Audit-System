<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import DeleteRecordButton from '../../components/DeleteRecordButton.vue'
import AppSelect from '../../components/AppSelect.vue'
import type { ScopeMemberInput, ScopeVersion, Unit } from '../../../bindings/audit-system/backend/internal/organization/models'

const props = defineProps<{ projectId: number; auditYear: number; units: Unit[] }>()
const nodeId = ref(0)
const versions = ref<ScopeVersion[]>([])
const versionId = ref(0)
const draft = ref<ScopeMemberInput[] | null>(null)
const confirming = ref(false)
const reviewer = ref('')
const loading = ref(false)
const saving = ref(false)
const loadError = ref('')
const actionError = ref('')
const notice = ref('')

const selected = computed(() => versions.value.find(version => version.id === versionId.value) ?? versions.value[0])
const versionOptions = computed(() => versions.value.map(version => ({
  value: version.id,
  label: 'V' + version.number + (version.confirmedAt ? ' · 已确认' : ' · 草稿'),
})))
const nodeOptions = computed(() => props.units.map(unit => ({ value: unit.id, label: unit.name + ' · ' + unit.code })))
const unitOptions = computed(() => [{ value: 0, label: '请选择单位' }, ...nodeOptions.value])
const inputOptions = [{ value: 'standalone', label: '单体' }, { value: 'subgroup', label: '子集团合并结果' }]
const decisions = [{ value: 1, label: '纳入' }, { value: 0, label: '排除' }]

watch(() => props.units, units => {
  if (!nodeId.value && units.length) {
    nodeId.value = (units.find(unit => !unit.parentId && unit.kind === '集团主体') ?? units[0]).id
  }
}, { immediate: true })
watch(nodeId, () => {
  versions.value = []
  versionId.value = 0
  draft.value = null
  confirming.value = false
  notice.value = ''
  actionError.value = ''
  if (nodeId.value) void load()
}, { immediate: true })

async function load(preferredVersion = 0) {
  if (!nodeId.value || loading.value) return
  loading.value = true
  loadError.value = ''
  try {
    const { ListConsolidationScopes } = await import('../../../bindings/audit-system/backend/app/workbench')
    versions.value = await ListConsolidationScopes(props.projectId, nodeId.value)
    versionId.value = preferredVersion || versions.value[0]?.id || 0
  } catch (error) {
    console.error('Cannot load consolidation scope', error)
    loadError.value = '合并范围加载失败，请重试。'
  } finally {
    loading.value = false
  }
}

function makeMember(unitId: number, inputKind = 'standalone'): ScopeMemberInput {
  return {
    unitId, inputKind, included: true, basis: '',
    effectiveFrom: props.auditYear + '-01-01', effectiveTo: props.auditYear + '-12-31',
  }
}

function edit() {
  actionError.value = ''
  notice.value = ''
  const latest = versions.value[0]
  draft.value = latest
    ? latest.members.map(member => ({
        unitId: member.unitId, inputKind: member.inputKind, included: member.included,
        effectiveFrom: member.effectiveFrom, effectiveTo: member.effectiveTo, basis: member.basis,
      }))
    : [makeMember(nodeId.value), ...props.units.filter(unit => unit.parentId === nodeId.value)
        .map(unit => makeMember(unit.id, unit.kind === '子集团' ? 'subgroup' : 'standalone'))]
}

function chooseUnit(member: ScopeMemberInput, id: number) {
  member.unitId = id
  if (id === nodeId.value) member.inputKind = 'standalone'
}

function showActionError(error: unknown) {
  const message = error instanceof Error ? error.message : String(error)
  if (/[\u4e00-\u9fff]/.test(message) && !message.includes('constraint')) actionError.value = message
  else {
    console.error('Cannot save consolidation scope', error)
    actionError.value = '操作失败，请重试。'
  }
}

async function save() {
  if (!draft.value || saving.value) return
  saving.value = true
  actionError.value = ''
  try {
    const { SaveConsolidationScope } = await import('../../../bindings/audit-system/backend/app/workbench')
    const newId = await SaveConsolidationScope(props.projectId, nodeId.value, versions.value[0]?.id ?? 0, draft.value)
    draft.value = null
    await load(newId)
    notice.value = '合并范围草稿已保存。'
  } catch (error) {
    showActionError(error)
  } finally {
    saving.value = false
  }
}

async function deleteScope(id: number) {
  notice.value = ''
  const { DeleteConsolidationScope } = await import('../../../bindings/audit-system/backend/app/workbench')
  await DeleteConsolidationScope(props.projectId, nodeId.value, id)
  versions.value = versions.value.filter(version => version.id !== id)
  versionId.value = versions.value[0]?.id ?? 0
  await load()
  notice.value = loadError.value ? '合并范围已删除，请重新加载查看。' : '合并范围已删除。'
}

async function confirm() {
  if (!selected.value || saving.value) return
  const id = selected.value.id
  saving.value = true
  actionError.value = ''
  try {
    const { ConfirmConsolidationScope } = await import('../../../bindings/audit-system/backend/app/workbench')
    await ConfirmConsolidationScope(props.projectId, nodeId.value, id, reviewer.value)
    confirming.value = false
    reviewer.value = ''
    await load(id)
    notice.value = '范围已确认，版本已锁定。'
  } catch (error) {
    showActionError(error)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="scope-page">
    <section class="org-list" aria-label="合并范围">
      <header class="org-list-heading">
        <div><h2>合并范围</h2><p>{{ auditYear }} 年度 · 按合并节点维护</p></div>
        <div class="scope-actions">
          <AppSelect v-model="nodeId" label="合并节点" :options="nodeOptions" :disabled="loading || saving || !!draft || confirming" />
          <AppSelect v-if="versions.length" v-model="versionId" label="范围版本" :options="versionOptions" :disabled="loading || saving || !!draft || confirming" />
          <button v-if="!draft && !confirming" type="button" class="button strong" :disabled="!nodeId || loading || saving || !!loadError" @click="edit">
            {{ versions.length ? '新建范围草稿' : '建立范围草稿' }}
          </button>
          <DeleteRecordButton
            v-if="selected && !draft && !confirming" label="删除范围" :record-id="selected.id"
            :record-name="(nodeOptions.find(option => option.value === nodeId)?.label ?? '') + ' · V' + selected.number + (selected.confirmedAt ? ' · 已确认' : ' · 草稿')"
            :remove="deleteScope" :disabled="loading || saving || Boolean(loadError)"
          />
        </div>
      </header>
      <div v-if="notice" class="scope-state" role="status">{{ notice }}</div>
      <div v-if="loading" class="scope-state" role="status">正在读取范围版本…</div>
      <div v-else-if="loadError" class="scope-state">
        <p role="alert">{{ loadError }}</p><button type="button" class="button" @click="load()">重新加载</button>
      </div>
      <p v-else-if="!units.length" class="org-empty">请先在组织架构中登记单位。</p>

      <form v-else-if="draft" class="scope-form" @submit.prevent="save">
        <div v-for="(member, index) in draft" :key="index" class="scope-member-editor">
          <div class="scope-field"><span>单位</span><AppSelect :model-value="member.unitId" :label="'单位 ' + (index + 1)" :options="unitOptions" :disabled="saving" full-width @update:model-value="chooseUnit(member, $event)" /></div>
          <div class="scope-field"><span>合并输入</span><AppSelect v-model="member.inputKind" :label="'合并输入 ' + (index + 1)" :options="inputOptions" :disabled="saving || member.unitId === nodeId" full-width /></div>
          <div class="scope-field"><span>范围判断</span><AppSelect :model-value="member.included ? 1 : 0" :label="'范围判断 ' + (index + 1)" :options="decisions" :disabled="saving" full-width @update:model-value="member.included = $event === 1" /></div>
          <label>开始日期<input v-model="member.effectiveFrom" type="date" required :disabled="saving"></label>
          <label>结束日期<input v-model="member.effectiveTo" type="date" required :disabled="saving"></label>
          <label class="scope-basis">{{ member.included ? '纳入依据' : '排除原因' }}<input v-model.trim="member.basis" :disabled="saving"></label>
          <button type="button" class="button" :disabled="saving" @click="draft.splice(index, 1)">移除</button>
        </div>
        <div class="scope-actions">
          <button type="button" class="button" :disabled="saving" @click="draft.push(makeMember(0))">添加成员</button>
          <button type="button" class="button" :disabled="saving" @click="draft = null; actionError = ''">取消</button>
          <button type="submit" class="button strong" :disabled="saving">{{ saving ? '正在保存…' : '保存草稿' }}</button>
        </div>
        <p v-if="actionError" class="scope-error" role="alert">{{ actionError }}</p>
      </form>

      <template v-else-if="selected">
        <div class="scope-state">
          <template v-if="selected.confirmedAt">已确认 · {{ selected.confirmedBy }} · {{ new Date(selected.confirmedAt).toLocaleString('zh-CN') }}</template>
          <template v-else>草稿 · 确认后冻结本版本</template>
        </div>
        <div class="org-table-scroll">
          <table class="org-table">
            <thead><tr><th scope="col">单位</th><th scope="col">合并输入</th><th scope="col">范围判断</th><th scope="col">有效期间</th><th scope="col">依据或原因</th><th scope="col">子集团版本</th></tr></thead>
            <tbody>
              <tr v-for="member in selected.members" :key="member.id">
                <td>{{ member.unitName }}</td>
                <td>{{ member.inputKind === 'subgroup' ? '子集团合并结果' : '单体' }}</td>
                <td><span class="org-status" :class="{ positive: member.included }">{{ member.included ? '纳入' : '排除' }}</span></td>
                <td>{{ member.effectiveFrom }} 至 {{ member.effectiveTo }}</td>
                <td class="scope-reason">{{ member.basis || '待填写' }}</td>
                <td>{{ member.linkedVersionNumber ? 'V' + member.linkedVersionNumber : '—' }}</td>
              </tr>
              <tr v-if="!selected.members.length"><td colspan="6" class="org-empty">此草稿还没有成员。</td></tr>
            </tbody>
          </table>
        </div>
        <form v-if="confirming" class="scope-form scope-confirm" @submit.prevent="confirm">
          <label>确认人<input v-model.trim="reviewer" required :disabled="saving"></label>
          <div class="scope-actions">
            <button type="button" class="button" :disabled="saving" @click="confirming = false; actionError = ''">取消</button>
            <button type="submit" class="button strong" :disabled="saving">{{ saving ? '正在确认…' : '确认并锁定' }}</button>
          </div>
          <p v-if="actionError" class="scope-error" role="alert">{{ actionError }}</p>
        </form>
        <div v-else-if="selected.id === versions[0]?.id && !selected.confirmedAt" class="scope-state">
          <button type="button" class="button strong" @click="confirming = true">确认范围</button>
        </div>
      </template>
      <p v-else-if="nodeId && !loading && !loadError" class="org-empty">本节点还没有范围版本。</p>
    </section>
  </div>
</template>

<style scoped>
.scope-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; }
.scope-state { padding: 10px 18px; color: var(--muted); font-size: 12px; }
.scope-state .button { margin-top: 4px; }
.scope-form { display: grid; gap: 10px; padding: 12px 18px; }
.scope-member-editor { display: grid; grid-template-columns: repeat(auto-fit, minmax(118px, 1fr)); align-items: end; gap: 8px; padding: 10px; border: 1px solid var(--line); border-radius: 6px; }
.scope-member-editor > .button { justify-self: start; }
.scope-field, .scope-form label { min-width: 0; display: grid; gap: 4px; font-size: 12px; color: var(--text-secondary); }
.scope-form input { min-width: 0; width: 100%; min-height: 31px; padding: 5px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.scope-basis { grid-column: span 2; }
.scope-reason { min-width: 125px; max-width: 270px; white-space: normal; overflow-wrap: anywhere; }
.scope-confirm { border-top: 1px solid var(--line-soft); }
.scope-confirm label { width: min(190px, 100%); }
.scope-error { color: #a12d32; font-size: 12px; overflow-wrap: anywhere; }
@media (max-width: 430px) { .scope-basis { grid-column: auto; } }
</style>

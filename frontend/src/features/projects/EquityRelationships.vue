<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import DeleteRecordButton from '../../components/DeleteRecordButton.vue'
import AppSelect from '../../components/AppSelect.vue'
import { GitBranch } from '../../icons/keyline'
import type { EquityInput, EquityRegister, EquityRelationship, Unit } from '../../../bindings/audit-system/backend/internal/organization/models'

const props = defineProps<{ projectId: number; auditYear: number; units: Unit[] }>()
const period = ref(props.auditYear)
const sheet = ref<EquityRegister>({ relationships: [], cycles: [] })
const selectedId = ref<number>()
const editingId = ref<number | null>(null)
const draft = ref<EquityInput>({
  holderId: 0, investeeId: 0, directHolding: '', effectiveFrom: '', effectiveTo: '',
  controlDecision: '待判断', controlBasis: '',
})
const loading = ref(false)
const saving = ref(false)
const loadError = ref('')
const saveError = ref('')
const notice = ref('')

const periods = computed(() => [
  { label: props.auditYear + ' 年有效', value: props.auditYear },
  { label: '全部期间', value: 0 },
])
const controls = ['待判断', '控制', '不控制'].map(value => ({ value, label: value }))
const unitOptions = computed(() => props.units.map(unit => ({ value: unit.id, label: unit.name + ' · ' + unit.code })))
const holderOptions = computed(() => [{ value: 0, label: '请选择持股方' }, ...unitOptions.value])
const investeeOptions = computed(() => [
  { value: 0, label: '请选择被投资单位' },
  ...unitOptions.value.filter(unit => unit.value !== draft.value.holderId),
])
const selected = computed(() => sheet.value.relationships.find(item => item.id === selectedId.value) ?? sheet.value.relationships[0])

async function load() {
  if (loading.value) return
  loading.value = true
  loadError.value = ''
  try {
    const { ListEquityRelationships } = await import('../../../bindings/audit-system/backend/app/workbench')
    sheet.value = await ListEquityRelationships(props.projectId, period.value)
  } catch (error) {
    console.error('Cannot load equity relationships', error)
    loadError.value = '股权关系加载失败，请重试。'
  } finally {
    loading.value = false
  }
}

function changePeriod(year: number) {
  period.value = year
  selectedId.value = undefined
  notice.value = ''
  void load()
}

function edit(relation?: EquityRelationship) {
  editingId.value = relation?.id ?? 0
  saveError.value = ''
  notice.value = ''
  draft.value = relation
    ? {
        holderId: relation.holderId, investeeId: relation.investeeId, directHolding: relation.directHolding,
        effectiveFrom: relation.effectiveFrom, effectiveTo: relation.effectiveTo,
        controlDecision: relation.controlDecision, controlBasis: relation.controlBasis,
      }
    : {
        holderId: 0, investeeId: 0, directHolding: '', effectiveFrom: props.auditYear + '-01-01', effectiveTo: '',
        controlDecision: '待判断', controlBasis: '',
      }
}

function changeHolder(id: number) {
  draft.value.holderId = id
  if (draft.value.investeeId === id) draft.value.investeeId = 0
}

async function save() {
  if (editingId.value === null || saving.value) return
  saving.value = true
  saveError.value = ''
  try {
    const { SaveEquityRelationship } = await import('../../../bindings/audit-system/backend/app/workbench')
    selectedId.value = await SaveEquityRelationship(props.projectId, editingId.value, draft.value)
    editingId.value = null
    if (period.value && (draft.value.effectiveFrom > period.value + '-12-31' ||
      (draft.value.effectiveTo && draft.value.effectiveTo < period.value + '-01-01'))) period.value = 0
    await load()
    notice.value = loadError.value ? '股权关系已保存，请重新加载查看。' : '股权关系已保存。'
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    const validationMessages = ['请选择', '必须不同', '必须为', '生效日期', '终止日期', '请填写', '当前项目', '有效期重叠', '已不存在']
    if (validationMessages.some(fragment => message.includes(fragment))) saveError.value = message
    else {
      console.error('Cannot save equity relationship', error)
      saveError.value = '股权关系保存失败，请重试。'
    }
  } finally {
    saving.value = false
  }
}

async function deleteRelationship(id: number) {
  notice.value = ''
  const { DeleteEquityRelationship } = await import('../../../bindings/audit-system/backend/app/workbench')
  await DeleteEquityRelationship(props.projectId, id)
  selectedId.value = undefined
  await load()
  notice.value = loadError.value ? '股权关系已删除，请重新加载查看。' : '股权关系已删除。'
}

onMounted(load)
</script>

<template>
  <div class="org-layout equity-layout">
    <section class="org-list" aria-label="股权关系列表">
      <header class="org-list-heading">
        <div><h2>股权关系</h2><p>查看各单位的直接持股及控制判断。</p></div>
        <div class="equity-actions">
          <AppSelect :model-value="period" label="查看股权期间" :options="periods" :disabled="loading || editingId !== null || saving" @update:model-value="changePeriod" />
          <button type="button" class="button strong" :disabled="units.length < 2 || loading || saving || editingId !== null" @click="edit()">新增股权关系</button>
        </div>
      </header>
      <div v-if="notice" class="equity-state" role="status">{{ notice }}</div>
      <div v-if="loading" class="equity-state" role="status">正在加载股权关系…</div>
      <div v-else-if="loadError" class="equity-state">
        <p role="alert">{{ loadError }}</p><button type="button" class="button" @click="load">重新加载</button>
      </div>
      <template v-else>
        <div v-if="sheet.cycles.length" class="equity-cycles" role="status">
          <strong>发现同时有效的循环持股，请核对</strong>
          <ul>
            <li v-for="(cycle, index) in sheet.cycles" :key="index">{{ cycle.effectiveOn }} · {{ cycle.path.join(' → ') }}</li>
          </ul>
        </div>
        <div class="org-table-scroll">
          <table class="org-table">
            <thead><tr><th scope="col">持股方</th><th scope="col">被投资单位</th><th scope="col">直接持股</th><th scope="col">生效日期</th><th scope="col">控制判断</th></tr></thead>
            <tbody>
              <tr v-for="relation in sheet.relationships" :key="relation.id" :class="{ chosen: selected?.id === relation.id }">
                <td><button type="button" class="org-entity-button" :aria-pressed="selected?.id === relation.id" :disabled="editingId !== null || saving" @click="selectedId = relation.id">{{ relation.holderName }}</button></td>
                <td>{{ relation.investeeName }}</td>
                <td class="org-number">{{ relation.directHolding }}%</td>
                <td>{{ relation.effectiveFrom }}</td>
                <td><span class="org-status" :class="{ waiting: relation.controlDecision === '待判断' }">{{ relation.controlDecision }}</span></td>
              </tr>
              <tr v-if="!sheet.relationships.length">
                <td colspan="5" class="org-empty">{{ units.length < 2 ? '请先在组织架构中添加至少两个单位。' : '所选期间没有股权关系。' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <footer class="org-list-footer">显示 {{ sheet.relationships.length }} 条股权关系</footer>
      </template>
    </section>

    <aside class="org-details" aria-label="股权关系详情">
      <template v-if="editingId !== null">
        <h3>{{ editingId === 0 ? '新增股权关系' : '编辑股权关系' }}</h3>
        <form class="equity-editor" @submit.prevent="save">
          <div class="equity-field"><span>持股方</span><AppSelect :model-value="draft.holderId" label="持股方" :options="holderOptions" :disabled="saving" full-width @update:model-value="changeHolder" /></div>
          <div class="equity-field"><span>被投资单位</span><AppSelect v-model="draft.investeeId" label="被投资单位" :options="investeeOptions" :disabled="saving" full-width /></div>
          <label>直接持股比例（%）<input v-model.trim="draft.directHolding" inputmode="decimal" placeholder="例如 60.5" required :disabled="saving"></label>
          <label>生效日期<input v-model="draft.effectiveFrom" type="date" required :disabled="saving"></label>
          <label>终止日期（选填）<input v-model="draft.effectiveTo" type="date" :min="draft.effectiveFrom" :disabled="saving"></label>
          <div class="equity-field"><span>控制判断</span><AppSelect v-model="draft.controlDecision" label="控制判断" :options="controls" :disabled="saving" full-width /></div>
          <label>控制依据<textarea v-model.trim="draft.controlBasis" :required="draft.controlDecision !== '待判断'" :disabled="saving" rows="2"></textarea></label>
          <p v-if="saveError" class="equity-error" role="alert">{{ saveError }}</p>
          <div class="equity-actions">
            <button type="button" class="button" :disabled="saving" @click="editingId = null">取消</button>
            <button type="submit" class="button strong" :disabled="saving">{{ saving ? '正在保存…' : '保存股权关系' }}</button>
          </div>
        </form>
      </template>
      <template v-else-if="selected && !loadError">
        <header class="org-details-header">
          <span class="org-icon violet"><GitBranch :size="18" /></span>
          <div><span class="org-detail-caption">持股关系</span><h3>{{ selected.holderName }} → {{ selected.investeeName }}</h3></div>
        </header>
        <dl>
          <div><dt>直接持股</dt><dd>{{ selected.directHolding }}%</dd></div>
          <div><dt>生效日期</dt><dd>{{ selected.effectiveFrom }}</dd></div>
          <div><dt>终止日期</dt><dd>{{ selected.effectiveTo || '未登记' }}</dd></div>
          <div><dt>控制判断</dt><dd>{{ selected.controlDecision }}</dd></div>
          <div><dt>控制依据</dt><dd>{{ selected.controlBasis || '待补充' }}</dd></div>
        </dl>
        <div class="org-record-actions">
          <button type="button" class="button" :disabled="loading || saving" @click="edit(selected)">编辑股权关系</button>
          <DeleteRecordButton label="删除股权关系" :record-id="selected.id" :record-name="selected.holderName + ' → ' + selected.investeeName + ' · ' + selected.effectiveFrom" :remove="deleteRelationship" :disabled="loading || saving" />
        </div>
      </template>
      <p v-else class="org-empty">选择一条股权关系查看详情。</p>
    </aside>
  </div>
</template>

<style scoped>
.equity-actions { display: flex; flex-wrap: wrap; gap: 6px; }
.equity-state { padding: 10px 18px; color: var(--muted); font-size: 12px; }
.equity-state .button { margin-top: 8px; }
.equity-cycles { margin: 0 14px 10px; padding: 8px 10px; background: #fff7ed; border: 1px solid #fed7aa; border-radius: 6px; color: #88420d; font-size: 12px; overflow-wrap: anywhere; }
.equity-cycles ul { margin: 4px 0 0; padding-inline-start: 17px; }
.equity-editor { display: grid; gap: 9px; margin-top: 10px; }
.equity-editor label, .equity-field { display: grid; gap: 4px; color: var(--text-secondary); font-size: 12px; }
.equity-editor :is(input, textarea) { min-width: 0; width: 100%; min-height: 31px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.equity-editor textarea { resize: vertical; }
.equity-error { color: #a12d32; font-size: 12px; overflow-wrap: anywhere; }
.equity-editor .equity-actions { justify-content: flex-end; }
</style>

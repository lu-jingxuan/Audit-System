<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { ArrowRight, ChevronRight, Search, Close } from '../../icons/keyline'
import { companies } from './overview'
import { exampleProject, type Project } from './projectCatalog'

const props = defineProps<{
  projects: Project[]
  activeId: number
  writable: boolean
  loading: boolean
  loadError: string
  createProject: (name: string, auditYear: number) => Promise<Project>
  deleteProject: (project: Project) => Promise<void>
}>()
const emit = defineEmits<{ open: [project: Project]; reload: [] }>()

const query = ref('')
const selectedID = ref<number | undefined>(props.activeId || undefined)
const editing = ref(false)
const nameInput = ref<HTMLInputElement>()
const name = ref('')
const auditYear = ref<number | ''>(new Date().getFullYear())
const saving = ref(false)
const deleteTarget = ref<Project>()
const deleting = ref(false)
const deleteError = ref('')
const errorMessage = ref('')
const subgroupCount = companies.filter(company => company.type === '子集团').length

const results = computed(() => {
  const term = query.value.trim().toLocaleLowerCase()
  return props.projects.filter(project =>
    [project.name, String(project.auditYear), project.id === exampleProject.id ? '示例项目' : '集团年报审计']
      .some(value => value.toLocaleLowerCase().includes(term)),
  )
})
const selected = computed(() => results.value.find(project => project.id === selectedID.value) ?? results.value[0])

function showCreateForm() {
  deleteTarget.value = undefined
  name.value = ''
  auditYear.value = new Date().getFullYear()
  errorMessage.value = ''
  editing.value = true
  nextTick(() => nameInput.value?.focus())
}

function selectProject(project: Project) {
  deleteTarget.value = undefined
  selectedID.value = project.id
  editing.value = false
}

async function save() {
  if (!props.writable || props.loading || saving.value) return
  const projectName = name.value.trim()
  const year = Number(auditYear.value)
  if (!projectName) {
    errorMessage.value = '请输入项目名称。'
    nameInput.value?.focus()
    return
  }
  if (!Number.isInteger(year) || year < 1000 || year > 9999) {
    errorMessage.value = '请输入四位数的审计年度。'
    return
  }

  saving.value = true
  errorMessage.value = ''
  try {
    const project = await props.createProject(projectName, year)
    query.value = ''
    selectProject(project)
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    errorMessage.value = message.includes('已存在同名项目') ? '该审计年度已存在同名项目。' : '项目保存失败，请重试。'
    if (!message.includes('已存在同名项目')) console.error('Cannot save audit project', error)
  } finally {
    saving.value = false
  }
}

function requestDelete(project: Project) {
  if (!props.writable || project.id === exampleProject.id) return
  deleteError.value = ''
  deleteTarget.value = project
}

async function confirmDelete() {
  const project = deleteTarget.value
  if (!project || deleting.value) return
  deleting.value = true
  deleteError.value = ''
  try {
    await props.deleteProject(project)
    deleteTarget.value = undefined
    if (selectedID.value === project.id) selectedID.value = undefined
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    deleteError.value = message.includes('项目已不存在或发生变化')
      ? '项目列表已发生变化，请刷新列表。'
      : message.includes('项目已有集团组织') ? '该项目已有集团组织，暂不能删除。' : '项目删除失败，请重试。'
    console.error('Cannot delete audit project', error)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <section class="content project-picker" aria-labelledby="project-picker-title">
    <div class="picker-layout">
      <section class="picker-list" aria-labelledby="picker-list-title">
        <header class="picker-list-heading">
          <div class="picker-list-label"><h2 id="picker-list-title">项目列表</h2><span v-if="!loading">{{ results.length }} 个项目</span></div>
          <div class="picker-controls">
            <div class="picker-search">
              <Search :size="16" aria-hidden="true" />
              <input v-model="query" aria-label="搜索项目" placeholder="搜索项目名称或年度" type="search">
              <button v-if="query" type="button" class="icon-button" aria-label="清除项目搜索" @click="query = ''"><Close :size="14" aria-hidden="true" /></button>
            </div>
            <button type="button" class="button strong" :disabled="saving || deleting" @click="showCreateForm">新建项目</button>
          </div>
        </header>

        <div v-if="loading" class="picker-list-state" role="status">正在加载本地项目…</div>
        <div v-else-if="loadError" class="picker-list-state">
          <p role="alert">{{ loadError }}</p>
          <button type="button" class="button" @click="emit('reload')">重试加载</button>
        </div>
        <div v-if="results.length" class="picker-records">
          <button v-for="project in results" :key="project.id" type="button" class="picker-record" :aria-pressed="!editing && project.id === selected?.id" :disabled="saving || deleting" @click="selectProject(project)">
            <span class="picker-record-main"><strong>{{ project.name }}</strong><small>{{ project.id === exampleProject.id ? '示例项目' : '集团年报审计' }}</small></span>
            <span class="picker-record-year">{{ project.auditYear }} 年度</span>
            <ChevronRight :size="17" aria-hidden="true" />
          </button>
        </div>
        <div v-else-if="!loading" class="picker-empty">
          <p>未找到匹配的项目。</p>
          <button type="button" class="button" @click="query = ''">清除搜索</button>
        </div>
      </section>

      <aside class="picker-preview" :aria-label="editing ? '新建项目' : '项目详情'">
        <template v-if="editing">
          <div class="picker-form-heading"><h2>新建项目</h2></div>
          <form class="picker-form" @submit.prevent="save">
            <label>项目名称<input ref="nameInput" v-model="name" placeholder="输入集团或公司名称" :disabled="saving" required></label>
            <label>审计年度<input v-model.number="auditYear" type="number" min="1000" max="9999" step="1" :disabled="saving" required></label>
            <p v-if="!writable" class="picker-preview-note">在 Windows 桌面版中可以保存项目。</p>
            <p v-if="errorMessage" class="picker-form-error" role="alert">{{ errorMessage }}</p>
            <div class="picker-form-actions">
              <button type="button" class="button" :disabled="saving" @click="editing = false">取消</button>
              <button type="submit" class="button strong" :disabled="!writable || loading || saving">{{ saving ? '正在保存…' : '保存项目' }}</button>
            </div>
          </form>
        </template>
        <template v-else-if="selected">
          <div class="picker-preview-hero">
            <span v-if="selected.id === exampleProject.id" class="demo-label">示例项目</span>
            <h2>{{ selected.name }}</h2>
            <p>集团年报审计</p>
          </div>
          <dl class="picker-facts">
            <div><dt>审计年度</dt><dd>{{ selected.auditYear }} 年度</dd></div>
            <template v-if="selected.id === exampleProject.id">
              <div><dt>组织范围</dt><dd>集团及全部下属公司</dd></div>
              <div><dt>纳入范围</dt><dd>{{ companies.length }} 家，含 {{ subgroupCount }} 个子集团</dd></div>
            </template>
          </dl>
          <div class="picker-preview-action">
            <button type="button" class="button strong" :disabled="deleting" @click="emit('open', selected)">进入项目<ArrowRight :size="15" aria-hidden="true" /></button>
            <button
              type="button"
              class="button picker-delete-button"
              :disabled="!writable || selected.id === exampleProject.id || loading || deleting"
              :title="selected.id === exampleProject.id ? '示例项目不能删除' : undefined"
              @click="requestDelete(selected)"
            >删除项目</button>
            <div v-if="deleteTarget?.id === selected.id" class="picker-confirm-delete">
              <p>删除「{{ deleteTarget.name }}」{{ deleteTarget.auditYear }} 年度的项目？删除后无法恢复。</p>
              <p v-if="deleteError" class="picker-form-error" role="alert">{{ deleteError }}</p>
              <button v-if="deleteError.includes('刷新列表')" type="button" class="button" @click="deleteTarget = undefined; emit('reload')">刷新列表</button>
              <div class="picker-form-actions">
                <button type="button" class="button" :disabled="deleting" @click="deleteTarget = undefined">取消</button>
                <button type="button" class="button picker-confirm-action" :disabled="deleting" @click="confirmDelete">{{ deleting ? '正在删除…' : '确认删除' }}</button>
              </div>
            </div>
          </div>
        </template>
        <p v-else class="picker-empty-preview">匹配的项目详情会显示在这里。</p>
      </aside>
    </div>
  </section>
</template>

<style scoped>
.picker-layout { display: grid; grid-template-columns: minmax(0, 1.7fr) minmax(260px, 1fr); gap: 16px; align-items: start; }
.picker-list, .picker-preview { min-width: 0; overflow: hidden; border: 1px solid var(--line); border-radius: 10px; background: var(--surface); }
.picker-list-heading { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; justify-content: space-between; padding: 14px 18px; border-bottom: 1px solid var(--line-soft); }
.picker-list-label { display: flex; gap: 8px; align-items: center; }
.picker-list-label h2 { font-size: 14px; }
.picker-list-label > span { font-size: 11.5px; color: var(--muted); white-space: nowrap; }
.picker-search { display: flex; align-items: center; gap: 6px; min-width: 0; height: 30px; padding: 0 8px; border: 1px solid var(--line); border-radius: 6px; background: #fff; color: var(--muted); }
.picker-search input { min-width: 0; width: 150px; border: 0; background: transparent; font: inherit; color: var(--text); font-size: 12px; outline: none; }
.picker-search input::-webkit-search-cancel-button { appearance: none; }
.picker-search .icon-button { width: 20px; height: 20px; }
.picker-records { padding: 14px; }
.picker-record { position: relative; display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: 10px; width: 100%; padding: 14px 14px 14px 18px; border: 1px solid var(--accent-border); border-radius: 8px; background: var(--accent-soft); color: var(--accent); text-align: left; transition: background .12s, border-color .12s; }
.picker-record::before { position: absolute; inset: 10px auto 10px 0; width: 3px; border-radius: 4px; background: var(--accent); content: ""; }
.picker-record:hover { background: #e0effe; border-color: #93c5fd; }
.picker-record-main strong, .picker-record-main small { display: block; }
.picker-record-main strong { color: var(--text); font-size: 14px; font-weight: 600; }
.picker-record-main small { margin-top: 3px; color: var(--muted); font-size: 12px; }
.picker-record-year { color: var(--text-secondary); font-size: 12px; font-weight: 500; white-space: nowrap; }
.picker-preview { display: grid; align-content: start; }
.picker-preview-hero { padding: 18px; background: #fafbfc; border-bottom: 1px solid var(--line-soft); }
.picker-preview-hero h2 { margin-top: 8px; color: var(--text); font-size: 17px; line-height: 1.3; }
.picker-preview-hero p { margin-top: 4px; color: var(--muted); font-size: 12.5px; }
.picker-facts { margin: 0; padding: 6px 18px; }
.picker-facts > div { display: flex; gap: 8px; justify-content: space-between; padding: 10px 0; font-size: 12.5px; }
.picker-facts > div + div { border-top: 1px solid var(--line-soft); }
.picker-facts dt { color: var(--muted); }
.picker-facts dd { margin: 0; text-align: right; color: var(--text); font-weight: 500; }
.picker-preview-action { padding: 8px 18px 18px; }
.picker-preview-action button { width: 100%; justify-content: space-between; padding-inline: 12px; height: 34px; }
.picker-empty, .picker-empty-preview { padding: 24px 18px; color: var(--muted); font-size: 12.5px; }
.picker-empty p { margin-bottom: 10px; }
@media (max-width: 780px) { .picker-layout { grid-template-columns: minmax(0, 1fr); } }
.picker-controls { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.picker-records { display: grid; gap: 7px; }
.picker-record:not([aria-pressed="true"]) { border-color: var(--line); background: var(--surface); color: var(--muted); }
.picker-record:not([aria-pressed="true"]):hover { background: var(--hover); }
.picker-record:not([aria-pressed="true"])::before { content: none; }
.picker-record-main { min-width: 0; overflow-wrap: anywhere; }
.picker-list-state { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; padding: 11px 18px 0; color: var(--muted); font-size: 12px; }
.picker-form-heading { padding: 15px 18px; border-bottom: 1px solid var(--line-soft); }
.picker-form { display: grid; gap: 12px; padding: 15px 18px 18px; }
.picker-form label { display: grid; gap: 5px; color: var(--text-secondary); font-size: 12px; }
.picker-form input { min-width: 0; min-height: 34px; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; color: var(--text); font: inherit; background: var(--surface); }
.picker-form-actions { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 7px; }
.picker-form-error, .picker-preview-note { font-size: 12px; }
.picker-form-error { color: #9f332d; }
.picker-preview-note { color: var(--muted); }
.picker-preview-action { display: grid; gap: 7px; }
.picker-delete-button, .picker-confirm-action { color: #a12d32; border-color: #e9bdbe; background: #fff; }
.picker-delete-button:not(:disabled):hover, .picker-confirm-action:not(:disabled):hover { color: #8a2227; background: #fff0f0; }
.picker-confirm-delete { padding: 9px; border: 1px solid #efd2d1; border-radius: 6px; background: #fff7f7; color: #713c3d; font-size: 12px; overflow-wrap: anywhere; }
.picker-confirm-delete p { margin-bottom: 7px; }
.picker-preview-action .picker-confirm-delete button { width: auto; height: auto; }
</style>
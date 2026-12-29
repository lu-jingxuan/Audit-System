<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  DatabaseSyncCorner,
  ArrowDownToLine,
  ArrowLeft,
  Bell,
  BuildingOffice as Building2,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  CircleHelp,
  ClipboardCheck,
  Database,
  CircleCheck,
  Folder,
  Mail as Files,
  Merge,
  Minus,
  Expand,
  AuditDashboard,
  ClipboardList,
  Play,
  Search,
  Settings,
  Slider1,
  Network as Workflow,
  Close as X,
} from '../icons/keyline'
import { companies, statuses, statusClass, type Company } from '../features/projects/overview'
import GroupOrganization from '../features/projects/GroupOrganization.vue'
import ConfirmationWorkspace from '../features/projects/ConfirmationWorkspace.vue'
import GroupIntake from '../features/projects/GroupIntake.vue'
import { ledgerGroupItems, ledgerGroups, ledgerModuleLabel, type LedgerEntryRequest, type LedgerGroupId } from '../features/projects/ledgerNavigation'
import LedgerWorkspace from '../features/projects/LedgerWorkspace.vue'
import ProjectPicker from '../features/projects/ProjectPicker.vue'
import { exampleProject, type Project } from '../features/projects/projectCatalog'
import ModuleWorkbench from '../components/ModuleWorkbench.vue'
import AuditPeriodSelect from '../components/AuditPeriodSelect.vue'
import AppSelect from '../components/AppSelect.vue'
import { workbenchModules } from '../components/workbenchSamples'

const desktopMode = window.location.hostname === 'wails.localhost' || Boolean((window as Window & {
  _wails?: { environment?: { OS?: string } }
})._wails?.environment?.OS)
const backendStatus = ref(desktopMode ? '正在连接 Go 后端…' : '当前是浏览器预览。')

onMounted(async () => {
  if (!desktopMode) return
  try {
    const { Health } = await import('../../bindings/audit-system/backend/app/workbench')
    const health = await Health()
    backendStatus.value = 'Go 后端已连接 · SQLite ' + health.sqliteVersion
  } catch (error) {
    console.error('Audit System backend connection failed', error)
    backendStatus.value = 'Go 后端连接失败。'
  }
})

async function controlWindow(action: 'Minimise' | 'ToggleMaximise' | 'Close') {
  if (!desktopMode) return
  try {
    const { Window } = await import('@wailsio/runtime')
    await Window[action]()
  } catch (error) {
    console.error('Desktop window action failed', error)
    notify('窗口操作未完成')
  }
}


const groups = [
  { label: '工作区', entries: [
    { label: '集团工作台', icon: AuditDashboard },
    { label: '集团组织', icon: Workflow },
    { label: '集团取数', icon: Database },
  ] },
  { label: '审计模块', entries: [
    { label: ledgerModuleLabel, icon: Search },
    { label: '审计程序', icon: ClipboardCheck },
    { label: '函证管理', icon: Files },
    { label: '内部交易与合并', icon: Merge },
    { label: '底稿与成果', icon: Folder },
  ] },
]

const ready = companies.filter(company => company.status === '已完成').length
const inReview = companies.filter(company => company.status === '待复核').length
const regions = [
  { label: '总部', count: 1 },
  { label: '华东', count: 3 },
  { label: '华南', count: 2 },
  { label: '华中', count: 1 },
  { label: '西南', count: 1 },
]
const statusCounts = statuses.map(label => {
  const count = companies.filter(company => company.status === label).length
  return {
    label,
    tone: statusClass[label],
    count,
    percent: Math.round((count / companies.length) * 100),
  }
})
const averageProgress = Math.round(companies.reduce((sum, company) => sum + company.progress, 0) / companies.length)

const entityBreakdown = (['集团主体', '子集团', '单体公司'] as const).map(label => ({
  label,
  count: companies.filter(company => company.type === label).length,
}))
const recentCompanies = companies
  .filter(company => company.updated !== '—')
  .sort((left, right) => right.updated.localeCompare(left.updated, 'zh-CN', { numeric: true }))
  .slice(0, 3)

let sliceStart = 0
const companyPie = 'conic-gradient(' + statusCounts.map(item => {
  const sliceEnd = sliceStart + item.count / companies.length * 100
  const slice = 'var(--chart-' + item.tone + ') ' + sliceStart + '% ' + sliceEnd + '%'
  sliceStart = sliceEnd
  return slice
}).join(', ') + ')'

const mainScroll = ref<HTMLElement>()
const companySection = ref<HTMLElement>()

async function showReviews() {
  query.value = ''
  filter.value = '待复核'
  await nextTick()

  const viewport = mainScroll.value
  const table = companySection.value
  if (!viewport || !table) return
  const offset = table.getBoundingClientRect().top - viewport.getBoundingClientRect().top
  viewport.scrollTo({
    top: viewport.scrollTop + offset - 8,
    behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth',
  })
}

const actions = [
  { label: '全集团一键取数', shortLabel: '数据源', icon: Database, description: '选择数据源并查看集团取数范围。' },
  { label: '全集团一键生成', shortLabel: '一键生成', icon: Play, description: '预览生成单体底稿、子集团与最终集团合并成果的任务。' },
  { label: '全集团一键更新', shortLabel: '一键更新', icon: DatabaseSyncCorner, description: '查看账套更新影响范围与待重算成果。' },
  { label: '全集团一键导出', shortLabel: '导出', icon: ArrowDownToLine, description: '导出当前公司进度表，包含正在使用的过滤条件。' },
]

const current = ref('集团工作台')
const ledgerGroup = ref<LedgerGroupId>('books')
const activeLedgerGroup = computed(() => ledgerGroups[ledgerGroup.value])
const ledgerExpanded = ref(false)
const ledgerEntryRequest = ref<LedgerEntryRequest>()

function openLedgerGroup(group: LedgerGroupId) {
  ledgerGroup.value = group
  navigate(ledgerModuleLabel)
}

function toggleLedgerNav() {
  if (current.value === ledgerModuleLabel) ledgerExpanded.value = !ledgerExpanded.value
  else openLedgerGroup(ledgerGroup.value)
}

function openVoucherBatch(id: number) {
  ledgerEntryRequest.value = { tab: 'vouchers', batchId: id }
  openLedgerGroup('books')
}

function openBalances(id: number) {
  ledgerEntryRequest.value = { tab: 'balances', batchId: id }
  openLedgerGroup('books')
}
const projectPickerOpen = ref(desktopMode)
const activeProject = ref<Project>(exampleProject)
const savedProjects = ref<Project[]>([])
const projectListLoading = ref(false)
const projectLoadError = ref('')
const availableProjects = computed(() => [...savedProjects.value, exampleProject])
const isExampleProject = computed(() => activeProject.value.id === exampleProject.id)
const examplePeriod = ref(exampleProject.auditYear + ' 年度')
const period = computed({
  get: () => isExampleProject.value ? examplePeriod.value : activeProject.value.auditYear + ' 年度',
  set: (value: string) => { if (isExampleProject.value) examplePeriod.value = value },
})

async function loadProjects() {
  if (!desktopMode || projectListLoading.value) return
  projectListLoading.value = true
  projectLoadError.value = ''
  try {
    const { ListProjects } = await import('../../bindings/audit-system/backend/app/workbench')
    savedProjects.value = await ListProjects()
  } catch (error) {
    console.error('Cannot load audit projects', error)
    projectLoadError.value = '本地项目加载失败。'
  } finally {
    projectListLoading.value = false
  }
}

async function createProject(name: string, auditYear: number) {
  const { CreateProject } = await import('../../bindings/audit-system/backend/app/workbench')
  const project = await CreateProject(name, auditYear)
  savedProjects.value = [project, ...savedProjects.value]
  return project
}


async function deleteProject(project: Project) {
  const { DeleteProject } = await import('../../bindings/audit-system/backend/app/workbench')
  await DeleteProject(project.id, project.name, project.auditYear)
  savedProjects.value = savedProjects.value.filter(item => item.id !== project.id)
  if (activeProject.value.id === project.id) activeProject.value = exampleProject
  notify('项目已删除')
}

onMounted(loadProjects)
const query = ref('')
const quickQuery = ref('')
const quickInput = ref<HTMLInputElement>()
const quickPages = [
  { label: '项目选择', icon: Folder },
  ...groups.flatMap(group => group.entries),
  ...ledgerGroupItems,
]
const currentCrumbIcon = computed(() =>
  current.value === '集团工作台' ? Building2 : quickPages.find(item => item.label === current.value)?.icon ?? Building2,
)
const quickResults = computed(() => {
  const term = quickQuery.value.trim()
  return quickPages.filter(item => item.label.includes(term))
})

function openQuickSearch() {
  quickQuery.value = ''
  dialog.value = 'quick-search'
  nextTick(() => quickInput.value?.focus())
}

function openQuickResult(label: string) {
  projectPickerOpen.value = label === '项目选择'
  if (!projectPickerOpen.value) {
    const destination = ledgerGroupItems.find(group => group.label === label)
    if (destination) openLedgerGroup(destination.id)
    else navigate(label)
  }
  dialog.value = ''
}

function handleSearchShortcut(event: KeyboardEvent) {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
    event.preventDefault()
    openQuickSearch()
  }
}

onMounted(() => window.addEventListener('keydown', handleSearchShortcut))
onUnmounted(() => window.removeEventListener('keydown', handleSearchShortcut))

const filter = ref('全部状态')
const statusOptions = ['全部状态', ...statuses].map(status => ({ value: status, label: status }))
const page = ref(1)
const pageSize = 5
const dialog = ref('')
const chosenCompany = ref<Company>()
const notice = ref('')
let noticeTimer: ReturnType<typeof setTimeout> | undefined

const filtered = computed(() => {
  const search = query.value.trim().toLowerCase()
  return companies.filter(company =>
    (filter.value === '全部状态' || company.status === filter.value) &&
    (search === '' || [company.name, company.code, company.type].some(value => value.toLowerCase().includes(search))),
  )
})
const pages = computed(() => Math.max(1, Math.ceil(filtered.value.length / pageSize)))
const visible = computed(() => filtered.value.slice((page.value - 1) * pageSize, page.value * pageSize))
const action = computed(() => actions.find(item => item.label === dialog.value))
const currentModule = computed(() => workbenchModules.find(module => module.label === current.value))

watch([query, filter], () => { page.value = 1 })
watch([current, projectPickerOpen, ledgerGroup], () => mainScroll.value?.scrollTo({ top: 0 }), { flush: 'post' })

function navigate(label: string) {
  current.value = label
  ledgerExpanded.value = label === ledgerModuleLabel
  if (!ledgerExpanded.value) ledgerEntryRequest.value = undefined
}

function openWorkbench() {
  navigate('集团工作台')
  projectPickerOpen.value = false
}

function openProject(project: Project) {
  if (project.id !== activeProject.value.id) ledgerGroup.value = 'books'
  activeProject.value = project
  openWorkbench()
}

function notify(message: string) {
  notice.value = message
  clearTimeout(noticeTimer)
  noticeTimer = setTimeout(() => { notice.value = '' }, 3500)
}

function showCompany(company: Company) {
  chosenCompany.value = company
  dialog.value = 'company'
}

function exportProgress() {
  const escape = (value: string) => '"' + value.replaceAll('"', '""') + '"'
  const rows = [
    ['公司', '类型', '状态', '完成比例', '最近更新'],
    ...filtered.value.map(item => [item.name, item.type, item.status, item.progress + '%', item.updated]),
  ]
  const blob = new Blob(['\uFEFF', rows.map(row => row.map(escape).join(',')).join('\r\n')], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = '集团公司进度.csv'
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
  dialog.value = ''
  notify('公司进度表已导出')
}
</script>

<template>
  <div class="shell" :class="{ 'desktop-shell': desktopMode }" @keydown.esc="dialog = ''">
    <header class="project-header">
      <button type="button" class="workspace-search" aria-keyshortcuts="Control+K Meta+K" @click="openQuickSearch">
        <Search :size="14" /><span>搜索功能</span><kbd>Ctrl K</kbd>
      </button>

      <div class="header-actions">
        <button type="button" v-if="!projectPickerOpen && isExampleProject" class="header-pill" @click="dialog = '全集团一键取数'">快速开始</button>
        <button class="icon-button" aria-label="通知" title="通知" @click="dialog = '通知'"><Bell :size="15" /></button>
        <button class="icon-button" aria-label="帮助" title="帮助" @click="dialog = '帮助'"><CircleHelp :size="15" /></button>
        <span class="avatar" title="项目审计员">林</span>
        <div class="window-controls" role="group" aria-label="桌面窗口控制">
          <button type="button" class="icon-button" aria-label="最小化窗口" :disabled="!desktopMode" @click="controlWindow('Minimise')"><Minus :size="14" aria-hidden="true" /></button>
          <button type="button" class="icon-button" aria-label="最大化或还原窗口" :disabled="!desktopMode" @click="controlWindow('ToggleMaximise')"><Expand :size="14" aria-hidden="true" /></button>
          <button type="button" class="icon-button" aria-label="关闭窗口" :disabled="!desktopMode" @click="controlWindow('Close')"><X :size="14" aria-hidden="true" /></button>
        </div>
      </div>
    </header>

    <nav class="workspace-rail" aria-label="工作区切换">
      <button type="button" :class="{ active: projectPickerOpen }" :aria-pressed="projectPickerOpen" @click="projectPickerOpen = true">
        <span class="rail-icon-box"><Folder :size="17" /></span><span>项目</span>
      </button>
      <button type="button" :class="{ active: !projectPickerOpen }" :aria-pressed="!projectPickerOpen" @click="openWorkbench">
        <span class="rail-icon-box">
          <svg xmlns="http://www.w3.org/2000/svg" width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M3 3L3 19C3 20.1046 3.8954 21 5 21L21 21M8 11L8 8M13 17L13 11M18 17L18 13" />
            <path d="M17.5492 2.3739L18.1373 3.8648C18.3173 4.3213 18.6787 4.6827 19.1352 4.8627L20.6261 5.4508C20.8518 5.5397 21 5.7576 21 6C21 6.2424 20.8518 6.4603 20.6261 6.5492L19.1352 7.1373C18.6787 7.3173 18.3173 7.6787 18.1373 8.1352L17.5492 9.6261C17.4603 9.8518 17.2424 10 17 10C16.7576 10 16.5397 9.8518 16.4508 9.6261L15.8627 8.1352C15.6827 7.6787 15.3213 7.3173 14.8648 7.1373L13.3739 6.5492C13.1482 6.4603 13 6.2424 13 6C13 5.7576 13.1482 5.5397 13.3739 5.4508L14.8648 4.8627C15.3213 4.6827 15.6827 4.3213 15.8627 3.8648L16.4508 2.3739C16.5397 2.1482 16.7576 2 17 2C17.2424 2 17.4603 2.1482 17.5492 2.3739ZM8.2746 14.1869L8.5687 14.9324C8.6587 15.1607 8.8393 15.3413 9.0676 15.4313L9.8131 15.7254C9.9259 15.7698 10 15.8788 10 16C10 16.1212 9.9259 16.2302 9.8131 16.2746L9.0676 16.5687C8.8393 16.6587 8.6587 16.8393 8.5687 17.0676L8.2746 17.8131C8.2302 17.9259 8.1212 18 8 18C7.8788 18 7.7698 17.9259 7.7254 17.8131L7.4313 17.0676C7.3413 16.8393 7.1607 16.6587 6.9324 16.5687L6.1869 16.2746C6.0741 16.2302 6 16.1212 6 16C6 15.8788 6.0741 15.7698 6.1869 15.7254L6.9324 15.4313C7.1607 15.3413 7.3413 15.1607 7.4313 14.9324L7.7254 14.1869C7.7698 14.0741 7.8788 14 8 14C8.1212 14 8.2302 14.0741 8.2746 14.1869Z" fill="currentColor" stroke="none" />
          </svg>
        </span><span>审计</span>
      </button>
      <div class="workspace-rail-footer">
        <button type="button" @click="dialog = '设置'">
          <span class="rail-icon-box"><Settings :size="17" /></span><span>设置</span>
        </button>
        <span class="rail-version">v0.0.1</span>
      </div>
    </nav>

    <aside class="rail" aria-label="主导航">
      <div class="rail-head">
        <span class="rail-title">{{ projectPickerOpen ? '项目列表' : '集团审计' }}</span>
        <button type="button" class="icon-button rail-head-btn" aria-label="筛选视图" title="筛选视图" @click="openQuickSearch">
          <Slider1 :size="14" aria-hidden="true" />
        </button>
      </div>

      <button v-if="!projectPickerOpen && isExampleProject" type="button" class="rail-cta" @click="dialog = '全集团一键取数'">
        <Database :size="14" aria-hidden="true" /><span>全集团一键取数</span>
      </button>

      <nav class="navigation">
        <span v-if="projectPickerOpen" class="nav-item selected" aria-current="page"><Folder :size="16" aria-hidden="true" /><span>项目选择</span></span>
        <template v-else>
          <section v-for="group in groups" :key="group.label" :aria-label="group.label">
            <p class="nav-group-label"><span>{{ group.label }}</span><ChevronDown :size="12" aria-hidden="true" /></p>
            <template v-for="entry in group.entries" :key="entry.label">
              <template v-if="entry.label === ledgerModuleLabel">
                <button
                  type="button" class="nav-item ledger-nav-parent"
                  :class="{ selected: current === ledgerModuleLabel && !ledgerExpanded }"
                  :aria-expanded="ledgerExpanded" aria-controls="ledger-subnav" @click="toggleLedgerNav"
                >
                  <component :is="entry.icon" :size="16" aria-hidden="true" /><span>{{ entry.label }}</span>
                  <ChevronDown v-if="ledgerExpanded" :size="13" class="ledger-nav-chevron" aria-hidden="true" />
                  <ChevronRight v-else :size="13" class="ledger-nav-chevron" aria-hidden="true" />
                </button>
                <div v-show="ledgerExpanded" id="ledger-subnav" class="ledger-subnav" role="group" aria-label="查账与抽凭分组">
                  <button
                    v-for="item in ledgerGroupItems" :key="item.id" type="button" class="nav-item"
                    :class="{ selected: current === ledgerModuleLabel && ledgerGroup === item.id }"
                    :aria-current="current === ledgerModuleLabel && ledgerGroup === item.id ? 'page' : undefined"
                    @click="openLedgerGroup(item.id)"
                  >
                    <component :is="item.icon" :size="14" aria-hidden="true" /><span>{{ item.label }}</span>
                  </button>
                </div>
              </template>
              <button v-else type="button" class="nav-item" :class="{ selected: current === entry.label }" :aria-current="current === entry.label ? 'page' : undefined" @click="navigate(entry.label)">
                <component :is="entry.icon" :size="16" aria-hidden="true" /><span>{{ entry.label }}</span>
              </button>
            </template>
          </section>
        </template>
      </nav>

      <div class="rail-footer">
        <button v-if="!projectPickerOpen" type="button" class="nav-item" @click="projectPickerOpen = true"><ArrowLeft :size="16" aria-hidden="true" /><span>返回项目选择</span></button>
        <div v-if="!projectPickerOpen" class="rail-status-pill" :title="activeProject.name">
          <span>{{ isExampleProject ? '示例项目' : activeProject.name }} · {{ period }}</span>
        </div>
      </div>
    </aside>

    <main class="main">
      <header class="canvas-header">
        <div class="canvas-breadcrumb">
          <template v-if="projectPickerOpen">
            <Folder :size="15" aria-hidden="true" />
            <h1 id="project-picker-title" class="page-title">项目选择</h1>
          </template>
          <template v-else>
            <span class="crumb-root">
              <AuditDashboard :size="15" aria-hidden="true" />
              <span>{{ current === '集团工作台' ? '集团工作台' : '审计工作台' }}</span>
            </span>
            <ChevronRight :size="13" class="crumb-sep" aria-hidden="true" />
            <template v-if="current === ledgerModuleLabel">
              <span class="crumb-root">
                <Search :size="14" aria-hidden="true" /><span>{{ ledgerModuleLabel }}</span>
              </span>
              <ChevronRight :size="13" class="crumb-sep" aria-hidden="true" />
              <span class="crumb-current">
                <component :is="activeLedgerGroup.icon" :size="14" aria-hidden="true" />
                <h1 class="page-title">{{ activeLedgerGroup.label }}</h1>
              </span>
            </template>
            <span v-else class="crumb-current">
              <component :is="currentCrumbIcon" :size="14" aria-hidden="true" />
              <h1 class="page-title">{{ current === '集团工作台' ? activeProject.name + '年报审计驾驶舱' : current }}</h1>
            </span>
          </template>
        </div>

        <div v-if="!projectPickerOpen && isExampleProject && current === '集团工作台'" class="canvas-actions">
          <button v-for="item in actions" :key="item.label" type="button" class="button toolbar-btn" @click="dialog = item.label">
            <component :is="item.icon" :size="14" aria-hidden="true" /><span>{{ item.shortLabel }}</span>
          </button>
          <AuditPeriodSelect v-model="period" />
          <button type="button" class="button strong" @click="showReviews">
            <ClipboardList :size="14" aria-hidden="true" /><span>待复核 ({{ inReview }})</span>
          </button>
        </div>
        <span v-if="!projectPickerOpen && !isExampleProject" class="project-year">{{ period }}</span>
      </header>

      <div ref="mainScroll" class="workspace-scroll">
        <ProjectPicker
          v-if="projectPickerOpen"
          :projects="availableProjects"
          :active-id="activeProject.id"
          :writable="desktopMode"
          :loading="projectListLoading"
          :load-error="projectLoadError"
          :create-project="createProject"
          :delete-project="deleteProject"
          @open="openProject"
          @reload="loadProjects"
        />

        <div v-else-if="!isExampleProject && current === '集团组织'" class="content">
          <GroupOrganization :key="activeProject.id" :project-id="activeProject.id" :audit-year="activeProject.auditYear" v-model:period="period" />
        </div>
        <div v-else-if="!isExampleProject && current === '集团取数'" class="content">
          <GroupIntake :key="activeProject.id" :project-id="activeProject.id" @open-batch="openVoucherBatch" @open-balances="openBalances" />
        </div>
        <div v-else-if="current === ledgerModuleLabel" class="content">
          <LedgerWorkspace
            :key="activeProject.id" :project-id="isExampleProject ? undefined : activeProject.id"
            :entry-request="ledgerEntryRequest" v-model:group="ledgerGroup" v-model:period="period"
          />
        </div>
        <div v-else-if="!isExampleProject && current === '函证管理'" class="content">
          <ConfirmationWorkspace :key="activeProject.id" :project-id="activeProject.id" :default-date="activeProject.auditYear + '-12-31'" />
        </div>
        <div v-else-if="!isExampleProject" class="content">
          <section class="panel project-empty-state">
            <h2>{{ current === '集团工作台' ? '项目已建立' : current }}</h2>
            <p>{{ current === '集团工作台' || current === '集团组织' ? '可在集团组织管理本项目的组织树。' : '该项目在本模块还没有记录。' }}</p>
            <button v-if="current === '集团工作台'" type="button" class="button" @click="navigate('集团组织')">查看集团组织</button>
          </section>
        </div>

        <div v-else class="content">
          <template v-if="current === '集团工作台'">
            <section class="insights" aria-label="审计驾驶舱图表">
              <div class="charts">
                <!-- Card 1: Pie Chart (Work Items by State) -->
                <article class="chart panel">
                  <h3>公司处理状态</h3>
                  <div class="chart-split">
                    <div class="company-pie" :style="{ background: companyPie }" aria-hidden="true"></div>
                    <ul class="chart-legend">
                      <li v-for="item in statusCounts" :key="item.label">
                        <i :class="item.tone"></i>
                        <span>{{ item.label }}</span>
                        <strong>{{ item.count }}</strong>
                      </li>
                    </ul>
                  </div>
                </article>

                <!-- Card 2: Sky-Blue Bar Chart (Work Items by Priority) -->
                <article class="chart panel">
                  <h3>公司地区分布</h3>
                  <div class="bar-plot-wrap">
                    <div class="bar-yaxis" aria-hidden="true"><span>3</span><span>2</span><span>1</span><span>0</span></div>
                    <div class="bar-plot" aria-label="各地区公司数">
                      <div v-for="region in regions" :key="region.label" class="bar-column">
                        <div class="bar-slot">
                          <div class="bar" :style="{ height: (region.count / 3) * 86 + '%' }">
                            <span>{{ region.count }}</span>
                          </div>
                        </div>
                        <span class="bar-label">{{ region.label }}</span>
                      </div>
                    </div>
                  </div>
                  <div class="chart-bottom-legend"><i class="sky"></i><span>公司数量</span></div>
                </article>

                <!-- Card 3: Indigo Donut Chart (Work Items by Type) -->
                <article class="chart panel">
                  <h3>纳入审计范围</h3>
                  <div class="chart-split">
                    <div class="review-donut" :style="{ '--review-percent': (ready / companies.length) * 100 + '%' }" aria-hidden="true">
                      <strong>{{ companies.length }}</strong>
                    </div>
                    <ul class="chart-legend">
                      <li v-for="item in entityBreakdown" :key="item.label">
                        <i class="indigo"></i>
                        <span>{{ item.label }}</span>
                        <strong>{{ item.count }}</strong>
                      </li>
                    </ul>
                  </div>
                </article>

                <!-- Card 4: Cycle Progress Card -->
                <article class="chart panel cycle-card">
                  <h3>集团审计周期进度</h3>
                  <div class="cycle-head">
                    <strong>{{ period }} · 集团合并审计</strong>
                    <span class="cycle-tag">平均完成 {{ averageProgress }}%</span>
                  </div>
                  <div class="cycle-bar-track" role="progressbar" :aria-valuenow="averageProgress" aria-valuemin="0" aria-valuemax="100" aria-label="公司平均完成度">
                    <div class="cycle-bar-fill" :style="{ width: averageProgress + '%' }"></div>
                  </div>
                  <div class="cycle-stats">
                    <div v-for="item in statusCounts" :key="item.label" class="cycle-stat">
                      <span class="cycle-stat-label"><i :class="item.tone"></i>{{ item.label }}</span>
                      <span class="cycle-stat-val"><strong>{{ item.count }}</strong> <small>{{ item.percent }}%</small></span>
                    </div>
                  </div>
                </article>

                <!-- Card 5: Organization Composition (Projects card style) -->
                <article class="chart panel">
                  <h3>组织层级构成</h3>
                  <ul class="composition-list">
                    <li v-for="item in entityBreakdown" :key="item.label">
                      <span>{{ item.label }}</span>
                      <span class="composition-bar" aria-hidden="true"><i :style="{ width: (item.count / companies.length) * 100 + '%' }"></i></span>
                      <strong>{{ item.count }} 家</strong>
                    </li>
                  </ul>
                  <div class="chart-bottom-legend"><i class="magenta"></i><span>集团及下属主体</span></div>
                </article>

                <!-- Card 6: Completed Count & Recent Activity -->
                <article class="chart panel completed-card">
                  <div class="completed-top">
                    <div>
                      <h3>已完成公司</h3>
                      <div class="big-kpi">{{ ready }}</div>
                    </div>
                    <div class="recent-mini">
                      <span class="recent-mini-title">最近处理记录</span>
                      <ul class="activity-list">
                        <li v-for="company in recentCompanies" :key="company.code">
                          <button type="button" @click="showCompany(company)">
                            <span class="activity-name">{{ company.name }}</span>
                            <time>{{ company.updated }}</time>
                            <ChevronRight :size="13" />
                          </button>
                        </li>
                      </ul>
                    </div>
                  </div>
                </article>
              </div>
            </section>

            <section ref="companySection" class="panel company-panel">
              <div class="section-heading company-heading">
                <div><h2>公司处理进度</h2></div>
                <div class="filters">
                  <label class="search"><Search :size="14" /><input v-model="query" aria-label="搜索公司" placeholder="搜索公司"></label>
                  <AppSelect v-model="filter" label="状态筛选" :options="statusOptions" />
                </div>
              </div>
              <div class="table-scroll">
                <table>
                  <thead><tr><th>公司／子集团</th><th>组织类型</th><th>处理状态</th><th>完成进度</th><th>最近更新</th><th><span class="sr-only">详情</span></th></tr></thead>
                  <tbody>
                    <tr v-for="company in visible" :key="company.code">
                      <td><button class="company-name" @click="showCompany(company)"><span class="company-symbol"><Building2 :size="14" /></span>{{ company.name }}</button></td>
                      <td>{{ company.type }}</td>
                      <td><span class="badge" :class="statusClass[company.status]">{{ company.status }}</span></td>
                      <td><div class="progress"><div class="progress-track"><span :style="{ width: company.progress + '%' }"></span></div><span>{{ company.progress }}%</span></div></td>
                      <td class="muted-cell">{{ company.updated }}</td>
                      <td><button class="icon-button row-link" :aria-label="'查看' + company.name" @click="showCompany(company)"><ChevronRight :size="15" /></button></td>
                    </tr>
                    <tr v-if="visible.length === 0"><td colspan="6" class="empty">没有符合条件的公司。</td></tr>
                  </tbody>
                </table>
              </div>
              <div class="table-footer">
                <span>共 {{ filtered.length }} 家</span>
                <div>
                  <button class="icon-button" aria-label="上一页" :disabled="page === 1" @click="page--"><ChevronLeft :size="15" /></button>
                  <span>{{ page }} / {{ pages }}</span>
                  <button class="icon-button" aria-label="下一页" :disabled="page === pages" @click="page++"><ChevronRight :size="15" /></button>
                </div>
              </div>
            </section>
          </template>

          <GroupOrganization v-else-if="current === '集团组织'" v-model:period="period" />

          <ModuleWorkbench v-else-if="currentModule" :key="current" :module="currentModule" v-model:period="period" />
        </div>
      </div>
    </main>

    <div v-if="dialog" class="overlay" @click.self="dialog = ''">
      <section class="dialog" role="dialog" aria-modal="true" aria-labelledby="dialog-title">
        <button class="icon-button close" aria-label="关闭" @click="dialog = ''"><X :size="18" /></button>
        <template v-if="dialog === 'quick-search'">
          <h2 id="dialog-title">搜索功能</h2>
          <label class="quick-search-field">
            <Search :size="15" />
            <input ref="quickInput" v-model="quickQuery" placeholder="输入功能名称" aria-label="功能名称" @keydown.enter="quickResults[0] && openQuickResult(quickResults[0].label)">
          </label>
          <ul v-if="quickResults.length" class="quick-results">
            <li v-for="item in quickResults" :key="item.label">
              <button type="button" @click="openQuickResult(item.label)"><component :is="item.icon" :size="15" />{{ item.label }}<ChevronRight :size="14" /></button>
            </li>
          </ul>
          <p v-else>没有找到匹配的功能。</p>
        </template>
        <template v-else-if="action">
          <h2 id="dialog-title">{{ action.label }}</h2>
          <p>{{ action.description }}</p>
          <p class="dialog-context">{{ activeProject.name }} · {{ period }}</p>
          <template v-if="action.label === '全集团一键导出'">
            <button class="button strong" @click="exportProgress"><ArrowDownToLine :size="15" />下载示例进度表</button>
          </template>
          <template v-else>
            <p>当前为界面预览。取数与计算任务将在接入 Go 后端后启用。</p>
          </template>
        </template>
        <template v-else-if="dialog === 'company' && chosenCompany">
          <h2 id="dialog-title">{{ chosenCompany.name }}</h2>
          <p>{{ chosenCompany.type }} · {{ chosenCompany.code }}</p>
          <dl>
            <div><dt>处理状态</dt><dd>{{ chosenCompany.status }}</dd></div>
            <div><dt>完成进度</dt><dd>{{ chosenCompany.progress }}%</dd></div>
            <div><dt>最近更新</dt><dd>{{ chosenCompany.updated }}</dd></div>
          </dl>
        </template>
        <template v-else>
          <h2 id="dialog-title">{{ dialog }}</h2>
          <p v-if="dialog === '通知'">暂无新通知。</p>
          <template v-else-if="dialog === '设置'">
            <p>{{ projectPickerOpen ? '从项目列表选择要进入的审计项目。' : activeProject.name + ' · ' + period }}</p>
            <p class="dialog-context" role="status">{{ backendStatus }}</p>
          </template>
          <p v-else>{{ projectPickerOpen ? '可按名称或年度搜索项目，选择项目后进入工作台。' : '使用左侧导航切换模块，或选择任意公司查看处理详情。' }}</p>
        </template>
      </section>
    </div>
    <div v-if="notice" class="toast" role="status">{{ notice }}</div>
  </div>
</template>

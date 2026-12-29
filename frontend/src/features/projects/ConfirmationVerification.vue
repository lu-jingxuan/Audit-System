<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue'
import { Close } from '../../icons/keyline'
import AppSelect from '../../components/AppSelect.vue'
import type { ConfirmationBatch, ConfirmationVerification, ConfirmationVerificationInput, ConfirmationVerificationPage } from '../../../bindings/audit-system/backend/internal/dataimport/models'

const props = defineProps<{ projectId: number; initialBatchId?: number }>()
const emit = defineEmits<{ letters: [batchId: number] }>()
const batches = ref<ConfirmationBatch[]>([])
const batchId = ref(0)
const query = ref('')
const status = ref('')
const appliedQuery = ref('')
const appliedStatus = ref('')
const page = ref<ConfirmationVerificationPage>()
const offset = ref(0)
const loading = ref(false)
const error = ref('')
const notice = ref('')
const drawer = ref<HTMLDialogElement>()
const drawerTitle = useId()
const selected = ref<ConfirmationVerification>()
const fields = ref<ConfirmationVerificationInput>()
const baseline = ref('')
const saving = ref(false)
const editError = ref('')
const confirmDiscard = ref(false)
const pageSize = 100

const current = computed(() => batches.value.find(batch => batch.id === batchId.value))
const options = computed(() => batches.value.map(batch => ({ value: batch.id, label: batch.name + ' · ' + batch.cutoff })))
const statuses = [{ value: '', label: '全部状态' }, ...['待核验', '草稿', '缺项', '重复', '已核验'].map(value => ({ value, label: value }))]
const dirty = computed(() => Boolean(fields.value && JSON.stringify(fields.value) !== baseline.value))

function message(failure: unknown) {
  const text = failure instanceof Error ? failure.message : String(failure)
  return /[\u4e00-\u9fff]/.test(text) ? text : '函证信息核验操作失败，请重试。'
}

async function loadBatches() {
  loading.value = true
  error.value = ''
  try {
    const { ListConfirmationBatches } = await import('../../../bindings/audit-system/backend/app/workbench')
    batches.value = (await ListConfirmationBatches(props.projectId)).filter(batch => batch.lockedAt)
    batchId.value = batches.value.find(batch => batch.id === (batchId.value || props.initialBatchId))?.id ?? batches.value[0]?.id ?? 0
  } catch (failure) {
    error.value = message(failure)
  } finally {
    loading.value = false
  }
  if (!error.value && batchId.value) await load(0)
}

async function load(from: number) {
  if (!batchId.value || loading.value) return
  loading.value = true
  error.value = ''
  try {
    const { ListConfirmationVerification } = await import('../../../bindings/audit-system/backend/app/workbench')
    page.value = await ListConfirmationVerification(props.projectId, batchId.value, appliedQuery.value, appliedStatus.value, from)
    offset.value = from
  } catch (failure) {
    error.value = message(failure)
  } finally {
    loading.value = false
  }
}

function filter() {
  appliedQuery.value = query.value
  appliedStatus.value = status.value
  return load(0)
}

function chooseBatch(id: number) {
  batchId.value = id
  page.value = undefined
  notice.value = ''
  return load(0)
}

function open(row: ConfirmationVerification) {
  selected.value = row
  fields.value = { ...row.fields }
  baseline.value = JSON.stringify(fields.value)
  editError.value = ''
  confirmDiscard.value = false
  drawer.value?.showModal()
}

function requestClose() {
  if (saving.value) return
  if (dirty.value) confirmDiscard.value = true
  else drawer.value?.close()
}

async function save(approve: boolean) {
  const row = selected.value
  if (!fields.value || !row || saving.value) return
  saving.value = true
  editError.value = ''
  try {
    const { SaveConfirmationVerification } = await import('../../../bindings/audit-system/backend/app/workbench')
    await SaveConfirmationVerification(props.projectId, batchId.value, row.candidate.id, row.updatedAt, fields.value, approve)
    baseline.value = JSON.stringify(fields.value)
    notice.value = approve ? '函证信息已通过核验。' : '函证信息草稿已保存。'
    drawer.value?.close()
    await load(0)
  } catch (failure) {
    editError.value = message(failure)
  } finally {
    saving.value = false
  }
}

onMounted(loadBatches)
</script>

<template>
  <div class="org-workbench">
    <section class="panel verification-panel" aria-label="函证信息核验">
      <header class="verification-header">
        <div><h2>函证信息核验</h2><p>核对已锁定批次中的选入对象，登记独立来源与证据。</p></div>
        <div v-if="batches.length" class="verification-footer-actions">
          <AppSelect :model-value="batchId" label="已锁定函证批次" :options="options" :disabled="loading" @update:model-value="chooseBatch" />
          <button v-if="page?.verified" class="button strong" type="button" :disabled="loading" @click="emit('letters', batchId)">前往函件草稿</button>
        </div>
      </header>
      <p v-if="notice" class="verification-note" role="status">{{ notice }}</p>
      <p v-if="error" class="verification-note verification-error" role="alert">{{ error }} <button type="button" class="button" :disabled="loading" @click="loadBatches">重新加载</button></p>
      <p v-else-if="loading" class="verification-note" role="status">正在读取核验记录…</p>
      <p v-else-if="!current" class="verification-note">请先在「函证选样」锁定函证总体。</p>
      <template v-if="current">
        <form class="verification-toolbar" @submit.prevent="filter">
          <input v-model.trim="query" placeholder="搜索对象、单位或账户" aria-label="搜索核验对象" :disabled="loading">
          <AppSelect v-model="status" label="核验状态筛选" :options="statuses" :disabled="loading" @update:model-value="filter" />
          <button type="submit" class="button" :disabled="loading">查询</button>
          <span v-if="page">{{ page.population }} 项选入 · {{ page.verified }} 项已核验 · {{ page.missing }} 项有缺项 · {{ page.duplicates }} 项提示重复</span>
        </form>
        <div v-if="page?.records.length" class="table-scroll">
          <table aria-label="函证核验对象">
            <thead><tr><th>单位</th><th>选入对象</th><th>类型</th><th>账户／科目</th><th>币种</th><th>余额</th><th>核验状态</th><th>核验问题</th><th>操作</th></tr></thead>
            <tbody><tr v-for="row in page.records" :key="row.candidate.id">
              <td>{{ row.candidate.unitName }}</td><td>{{ row.candidate.name }} · {{ row.candidate.code }}</td><td>{{ row.candidate.kind }}</td>
              <td>{{ row.candidate.account }}</td><td>{{ row.candidate.currency }}</td><td>{{ row.candidate.balance }}</td>
              <td><span class="org-status" :class="{ positive: row.status === '已核验', waiting: row.status === '缺项' || row.status === '重复' }">{{ row.status }}</span></td>
              <td class="verification-issue"><span v-if="row.missing.length">缺项 {{ row.missing.length }}</span><span v-if="row.duplicates.length"> · 重复</span><span v-if="!row.missing.length && !row.duplicates.length">—</span></td>
              <td><button type="button" class="button" :disabled="loading" :aria-label="'核验 ' + row.candidate.name + ' ' + row.candidate.account" @click="open(row)">核验</button></td>
            </tr></tbody>
          </table>
        </div>
        <p v-else-if="page && !loading" class="verification-note">当前条件下没有核验对象。</p>
        <footer v-if="page && (offset || page.total > pageSize)" class="verification-toolbar">
          <button type="button" class="button" :disabled="loading || offset === 0" @click="load(offset - pageSize)">上一页</button>
          <button type="button" class="button" :disabled="loading || offset + pageSize >= page.total" @click="load(offset + pageSize)">下一页</button>
        </footer>
      </template>
    </section>

    <dialog ref="drawer" class="verification-drawer" :aria-labelledby="drawerTitle" @cancel.prevent="requestClose" @keydown.esc.stop @click.self="requestClose">
      <div v-if="selected && fields" class="verification-drawer-layout">
        <header class="verification-header verification-drawer-header">
          <div>
            <h2 :id="drawerTitle">信息核验 · {{ selected.candidate.name }}</h2>
            <p>{{ selected.candidate.unitName }} · {{ selected.candidate.kind }} · {{ selected.candidate.account }} · {{ selected.candidate.balance }} {{ selected.candidate.currency }}</p>
          </div>
          <button class="icon-button" type="button" aria-label="关闭函证核验" :disabled="saving" autofocus @click="requestClose"><Close :size="18" /></button>
        </header>
        <div class="verification-drawer-content">
          <section v-if="selected.missing.length || selected.duplicates.length" class="verification-flags" aria-label="核验问题">
            <p v-if="selected.missing.length">待补齐：{{ selected.missing.join('、') }}</p>
            <p v-if="selected.duplicates.length">重复提示：{{ selected.duplicates.join('；') }}</p>
          </section>
          <div class="verification-fields">
            <label>对象名称<input v-model.trim="fields.recipient" :disabled="saving"></label>
            <label>函证基准日<input v-model="fields.confirmationDate" type="date" readonly></label>
            <label>联系人<input v-model.trim="fields.contact" :disabled="saving"></label>
            <label>联系方式（选填）<input v-model.trim="fields.contactDetail" :disabled="saving"></label>
          </div>
          <label class="verification-field">地址<textarea v-model.trim="fields.address" rows="2" :disabled="saving"></textarea></label>
          <label class="verification-field">{{ selected.candidate.kind === '银行' ? '银行账号' : '对方账号（选填）' }}<input v-model.trim="fields.accountNumber" :disabled="saving"></label>
          <label class="verification-field">函证事项<textarea v-model.trim="fields.matters" rows="2" :disabled="saving"></textarea></label>
          <div class="verification-fields">
            <label>核验人<input v-model.trim="fields.verifiedBy" :disabled="saving"></label>
            <label>证据编号或存放位置<input v-model.trim="fields.evidence" :disabled="saving"></label>
          </div>
          <label class="verification-field">独立信息来源<textarea v-model.trim="fields.independentSource" rows="2" :disabled="saving"></textarea></label>
        </div>
        <footer class="verification-drawer-footer">
          <p v-if="editError" class="verification-error" role="alert">{{ editError }}</p>
          <div v-if="confirmDiscard" class="verification-discard" role="group" aria-label="未保存修改">
            <p>有未保存的修改。</p>
            <button type="button" class="button" :disabled="saving" @click="confirmDiscard = false">继续编辑</button>
            <button type="button" class="button" :disabled="saving" @click="drawer?.close()">放弃修改</button>
          </div>
          <div class="verification-footer-actions">
            <button type="button" class="button" :disabled="saving" @click="save(false)">保存草稿</button>
            <button type="button" class="button strong" :disabled="saving" @click="save(true)">通过核验</button>
          </div>
        </footer>
      </div>
    </dialog>
  </div>
</template>

<style scoped>
.verification-panel { min-width: 0; }
.verification-header { display: flex; justify-content: space-between; align-items: center; gap: 8px; flex-wrap: wrap; padding: 12px 18px; }
.verification-header p { margin: 4px 0 0; color: var(--muted); font-size: 12px; }
.verification-toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; padding: 8px 18px; color: var(--muted); font-size: 12px; }
.verification-toolbar > input { width: min(180px, 100%); }
.verification-note { margin: 0; padding: 8px 18px; color: var(--muted); font-size: 12px; }
.verification-error { color: #a12d32; }
.verification-issue { max-width: 180px; white-space: normal; overflow-wrap: anywhere; }
.verification-drawer { position: fixed; inset: 0 0 0 auto; width: min(580px, 100vw); max-width: 100vw; height: 100dvh; max-height: 100dvh; margin: 0; padding: 0; border: 0; border-left: 1px solid var(--line); overflow: hidden; background: var(--surface); color: var(--text); box-shadow: -8px 0 26px #18263721; }
.verification-drawer::backdrop { background: #18263740; }
.verification-drawer-layout { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; height: 100%; }
.verification-drawer-header { border-bottom: 1px solid var(--line); align-items: start; }
.verification-drawer-content { display: grid; align-content: start; gap: 9px; overflow: auto; overscroll-behavior: contain; scrollbar-width: thin; padding: 13px 18px; }
.verification-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 8px; }
.verification-field, .verification-fields label { display: grid; gap: 4px; min-width: 0; color: var(--text-secondary); font-size: 12px; }
.verification-toolbar input, .verification-drawer input, .verification-drawer textarea { box-sizing: border-box; min-width: 0; min-height: 30px; padding: 4px 7px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--text); font: inherit; }
.verification-drawer input[readonly] { background: var(--hover); color: var(--muted); }
.verification-drawer textarea { resize: vertical; }
.verification-flags { padding: 7px 9px; border-radius: 6px; background: #fff7ed; color: #88420d; font-size: 12px; overflow-wrap: anywhere; }
.verification-flags p, .verification-drawer-footer p { margin: 0; }
.verification-flags p + p { margin-top: 4px; }
.verification-drawer-footer { display: grid; gap: 8px; padding: 10px 18px; border-top: 1px solid var(--line); font-size: 12px; }
.verification-footer-actions, .verification-discard { display: flex; flex-wrap: wrap; align-items: center; gap: 7px; justify-content: flex-end; }
</style>

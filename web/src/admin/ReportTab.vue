<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <h3>数据上报（数据中心）</h3>
      <div class="form-row">
        <label>上报地址</label>
        <div class="ctl" style="max-width: 520px">
          <n-input v-model:value="reportUrl" placeholder="https://tzpython.xuyue.cc/api/report" />
        </div>
      </div>
      <div class="form-row">
        <label>机房绑定</label>
        <div class="ctl" style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap">
          <span class="badge" :class="bindBadgeClass">{{ bindBadgeText }}</span>
          <span v-if="bindState" class="bind-room">
            {{ bindState.school || '—' }} / {{ bindState.room_name || '—' }}
            <span v-if="bindState.room_id" class="mono muted" style="font-size: 11px">{{ bindState.room_id }}</span>
          </span>
          <n-button size="small" :loading="bindLoading" @click="openBindModal">
            {{ bindButtonText }}
          </n-button>
        </div>
      </div>
      <div v-if="bindHint" class="form-hint" style="margin-bottom: 10px">{{ bindHint }}</div>
      <n-alert v-if="reportMsg" type="success" :bordered="false" :show-icon="false" style="margin-bottom: 12px">{{ reportMsg }}</n-alert>
      <div class="row">
        <n-button :disabled="reportBusy" @click="saveReportUrl">保存上报地址</n-button>
        <n-button type="primary" :disabled="reportBusy" @click="pushNow">立即上报</n-button>
        <n-button @click="loadLogs">刷新日志</n-button>
      </div>
    </div>

    <div class="panel">
      <h3>上报日志</h3>
      <div class="table-wrap" style="max-height: 300px; overflow-y: auto">
        <table>
          <thead><tr><th style="width: 56px">序号</th><th>时间</th><th>类型</th><th>条数</th><th>结果</th><th>错误信息</th><th>批次</th></tr></thead>
          <tbody>
            <tr v-for="(l, idx) in logs" :key="l.id">
              <td class="muted">{{ idx + 1 }}</td>
              <td class="muted" style="font-size: 12px">{{ fmtDateTime(l.created_at) }}</td>
              <td>{{ l.kind }}</td>
              <td>{{ l.count }}</td>
              <td><span class="badge" :class="l.status === 'ok' ? 'ok' : 'err'">{{ l.status === 'ok' ? '成功' : '失败' }}</span></td>
              <td class="wrap-cell" style="color: var(--err); font-size: 13px; max-width: 360px; word-break: break-word">{{ l.error || '-' }}</td>
              <td class="mono muted" style="font-size: 11px">{{ l.payload_id }}</td>
            </tr>
            <tr v-if="logs.length === 0"><td colspan="7" class="empty">暂无上报记录</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <n-modal v-model:show="showBind" preset="card" title="绑定数据中心机房" style="max-width: 560px; width: calc(100% - 32px)">
      <div class="row" style="align-items: center; flex-wrap: wrap; margin-bottom: 12px">
        <span class="badge" :class="netBadgeClass">{{ netBadgeText }}</span>
        <n-button size="small" :loading="pulling" :disabled="pulling" @click="pullDirectory">刷新机房列表</n-button>
      </div>
      <div class="form-row">
        <label>学校名称</label>
        <div class="ctl" style="max-width: 380px">
          <n-select v-model:value="pickSchool" :options="schoolOptions" :loading="pulling" filterable placeholder="选择学校" />
        </div>
      </div>
      <div class="form-row">
        <label>机房名称</label>
        <div class="ctl" style="max-width: 380px">
          <n-select v-model:value="pickRoomName" :options="roomOptions" :loading="pulling" :disabled="!pickSchool" filterable placeholder="选择机房" />
        </div>
      </div>
      <div class="form-hint">提交后需数据中心管理员在「学校与机房」中确认，确认后本机自动完成绑定。</div>
      <template #footer>
        <div style="display: flex; justify-content: flex-end; gap: 10px">
          <n-button :disabled="bindSubmitting" @click="showBind = false">取消</n-button>
          <n-button type="primary" :loading="bindSubmitting" :disabled="bindSubmitting || !pickSchool || !pickRoomName" @click="submitBind">
            提交绑定申请
          </n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import { adminApi, fmtDateTime } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()

const error = ref('')
const defaultReportURL = 'https://tzpython.xuyue.cc/api/report'
const reportUrl = ref(defaultReportURL)
const reportBusy = ref(false)
const reportMsg = ref('')
const logs = ref<any[]>([])

const bindState = ref<any>(null)
const bindLoading = ref(false)
const bindNotice = ref('')
let pollTimer: number | null = null
let autoBindTried = false

const showBind = ref(false)
const pickSchool = ref<string | null>(null)
const pickRoomName = ref<string | null>(null)
const dirSchools = ref<string[]>([])
const dirRooms = ref<{ room_id: string; school: string; room_name: string }[]>([])
const pulling = ref(false)
const dirLoaded = ref(false)
const bindSubmitting = ref(false)

const bindBadgeClass = computed(() => {
  switch (bindState.value?.status) {
    case 'approved':
      return 'ok'
    case 'pending':
      return 'warn'
    case 'rejected':
    case 'revoked':
      return 'err'
    default:
      return 'info'
  }
})

const bindBadgeText = computed(() => {
  switch (bindState.value?.status) {
    case 'approved':
      return '已绑定'
    case 'pending':
      return '等待管理员确认'
    case 'rejected':
      return '申请被拒绝'
    case 'revoked':
      return '绑定已失效'
    default:
      return '未绑定'
  }
})

const bindButtonText = computed(() => {
  switch (bindState.value?.status) {
    case 'approved':
      return '重新绑定'
    case 'pending':
      return '重新申请'
    default:
      return bindState.value?.status === 'approved' ? '重新绑定' : '绑定机房'
  }
})

const bindHint = computed(() => {
  if (bindNotice.value) return bindNotice.value
  const st = bindState.value
  if (!st) return ''
  if (st.message) return st.message
  if (st.status === 'pending') {
    return '已向数据中心提交绑定申请，请数据中心管理员在「学校与机房」中确认，本页会自动刷新状态。'
  }
  if (st.status === 'unbound') {
    return '绑定机房后才能上报成绩和获取中心试卷答案，整个过程不需要填写任何码。'
  }
  return ''
})

const netBadgeClass = computed(() => {
  if (dirLoaded.value) return 'ok'
  return pulling.value ? 'info' : 'err'
})
const netBadgeText = computed(() => {
  if (dirLoaded.value) return `已拉取 ${dirSchools.value.length} 所学校、${dirRooms.value.length} 个机房`
  return pulling.value ? '正在从数据中心拉取机房列表…' : '未能从数据中心拉取机房列表'
})

const schoolOptions = computed(() => {
  const set = new Set<string>()
  for (const s of dirSchools.value) if (s) set.add(s)
  for (const r of dirRooms.value) if (r.school) set.add(r.school)
  return [...set].map((v) => ({ label: v, value: v }))
})

const roomOptions = computed(() => {
  const sch = (pickSchool.value || '').trim()
  const set = new Set<string>()
  for (const r of dirRooms.value) {
    if ((r.school || '').trim() === sch && r.room_name) set.add(r.room_name)
  }
  return [...set].map((v) => ({ label: v, value: v }))
})

function stopPoll() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

function startPoll() {
  stopPoll()
  pollTimer = window.setInterval(() => {
    void loadBinding()
  }, 2000)
}

async function autoBindFromSettings(st: any) {
  if (autoBindTried || !st || st.status !== 'unbound') return
  const school = (st.school || '').trim()
  const roomName = (st.room_name || '').trim()
  if (!school || !roomName) return
  autoBindTried = true
  bindLoading.value = true
  try {
    const next = await adminApi<any>('POST', '/api/admin/report/binding', {
      school,
      room_name: roomName,
      room_id: st.room_id || '',
    })
    bindState.value = next
    bindNotice.value = ''
    if (next?.status === 'pending' && pollTimer === null) startPoll()
  } catch (e: any) {
    bindNotice.value = `已保存的学校/机房自动申请绑定失败：${e?.message || '未知错误'}。请确认数据中心已登记并启用该机房，然后点击「绑定机房」重试。`
  } finally {
    bindLoading.value = false
  }
}

async function loadBinding() {
  try {
    const st = await adminApi<any>('GET', '/api/admin/report/binding')
    bindState.value = st
    if (st?.status === 'pending') {
      if (pollTimer === null) startPoll()
    } else {
      stopPoll()
      if (st?.status !== 'unbound') bindNotice.value = ''
      if (st?.status === 'unbound') void autoBindFromSettings(st)
    }
  } catch (e: any) {
    stopPoll()
    error.value = e.message || '查询机房绑定状态失败'
  }
}

async function loadReport() {
  try {
    const c = await adminApi<any>('GET', '/api/admin/report/config')
    reportUrl.value = c.url || defaultReportURL
  } catch (e: any) {
    error.value = e.message || '加载失败'
  }
}

async function saveReportUrl() {
  if (reportBusy.value) return
  reportBusy.value = true
  reportMsg.value = ''
  try {
    const c = await adminApi<any>('POST', '/api/admin/report/config', {
      url: reportUrl.value.trim() || defaultReportURL,
    })
    reportUrl.value = c.url || defaultReportURL
    reportMsg.value = '上报地址已保存'
  } catch (e: any) {
    fb.error(e.message || '保存失败')
  } finally {
    reportBusy.value = false
  }
}

async function pullDirectory() {
  pulling.value = true
  try {
    const d = await adminApi<any>('GET', '/api/admin/report/directory')
    dirSchools.value = Array.isArray(d.schools) ? d.schools : []
    dirRooms.value = Array.isArray(d.rooms) ? d.rooms : []
    dirLoaded.value = true
  } catch (e: any) {
    dirLoaded.value = false
    fb.error(e.message || '拉取机房列表失败')
  } finally {
    pulling.value = false
  }
}

function openBindModal() {
  pickSchool.value = (bindState.value?.school || '').trim() || null
  pickRoomName.value = (bindState.value?.room_name || '').trim() || null
  showBind.value = true
  dirLoaded.value = false
  void pullDirectory()
}

async function submitBind() {
  const school = (pickSchool.value || '').trim()
  const roomName = (pickRoomName.value || '').trim()
  if (!school || !roomName) return
  const found = dirRooms.value.find((r) => (r.school || '').trim() === school && (r.room_name || '').trim() === roomName)
  bindSubmitting.value = true
  try {
    const st = await adminApi<any>('POST', '/api/admin/report/binding', {
      school,
      room_name: roomName,
      room_id: found?.room_id || '',
    })
    bindState.value = st
    bindNotice.value = ''
    showBind.value = false
    reportMsg.value = ''
    if (st?.status === 'pending') startPoll()
    fb.ok('已提交绑定申请，等待数据中心管理员确认')
  } catch (e: any) {
    fb.error(e.message || '提交绑定申请失败')
  } finally {
    bindSubmitting.value = false
  }
}

async function pushNow() {
  reportBusy.value = true
  reportMsg.value = ''
  try {
    const res = await adminApi<any>('POST', '/api/admin/report/push')
    reportMsg.value = res.message || `已上报 ${res.count} 条`
    await loadLogs()
  } catch (e: any) {
    reportMsg.value = e.message || '上报失败'
    fb.error(reportMsg.value)
    await loadLogs()
  } finally {
    reportBusy.value = false
  }
}

async function loadLogs() {
  try {
    logs.value = await adminApi<any[]>('GET', '/api/admin/report/logs')
  } catch (e) {
    /* ignore */
  }
}

onMounted(async () => {
  await Promise.all([loadReport(), loadBinding(), loadLogs()])
})

onBeforeUnmount(stopPoll)
</script>

<style scoped>
.bind-room {
  font-size: 13px;
  font-weight: 600;
}
</style>

<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <div class="toolbar" style="margin-bottom: 0">
        <n-select :value="sessionId" :options="sessionOptions" placeholder="选择场次" style="width: 340px" @update:value="onSessionChange" />
        <n-button size="small" :loading="loading" @click="loadMonitor(true)">刷新</n-button>
        <span class="grow"></span>
        <span v-if="selectedSession" class="muted" style="font-size: 13px">
          {{ fmtDateTime(selectedSession.start_at) }} 至 {{ fmtDateTime(selectedSession.end_at) }}
          <template v-if="monitor?.login_opens_at">｜{{ fmtDateTime(monitor.login_opens_at) }} 起可登录</template>
        </span>
      </div>
      <p class="form-hint" style="margin: 10px 0 0">
        同一场次内一个机位只绑定一个考号、一个考号只绑定一个机位；学生换机或重装浏览器需在此处解除绑定后重新登录。登录审计记录成功登录与机位冲突等被拒绝的尝试。
      </p>
    </div>

    <template v-if="monitor">
      <div class="grid-stats">
        <div class="stat-card"><div class="num">{{ monitor.student_count }}</div><div class="lbl">本场考生</div></div>
        <div class="stat-card"><div class="num">{{ monitor.bound_count }}</div><div class="lbl">已绑定机位</div></div>
        <div class="stat-card"><div class="num">{{ monitor.online_count }}</div><div class="lbl">当前在线</div></div>
        <div class="stat-card"><div class="num">{{ monitor.submitted_count }}</div><div class="lbl">已提交</div></div>
      </div>

      <div class="panel">
        <div class="panel-title-row">
          <h3>考生机位与在线状态</h3>
          <span class="badge" :class="sessionStatusBadge(monitor.status)">{{ sessionStatusLabel(monitor.status) }}</span>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th style="width: 56px">序号</th><th>准考证号</th><th>姓名</th><th>班级</th><th>登录机位 IP</th><th>绑定时间</th><th>在线</th><th>作答状态</th><th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(s, idx) in monitor.students" :key="s.exam_no">
                <td class="muted">{{ idx + 1 }}</td>
                <td class="mono">{{ s.exam_no }}</td>
                <td>{{ s.name || '-' }}</td>
                <td>{{ s.class_name || '-' }}</td>
                <td class="mono">{{ s.ip || '未绑定' }}</td>
                <td class="muted" style="font-size: 12px">{{ s.bound_at ? fmtDateTime(s.bound_at) : '-' }}</td>
                <td>
                  <span v-if="s.online" class="badge ok">在线</span>
                  <span v-else class="badge">离线</span>
                </td>
                <td>
                  <span v-if="s.submitted" class="badge info">已提交</span>
                  <span v-else-if="s.status === 'draft'" class="badge warn">作答中</span>
                  <span v-else class="muted">未作答</span>
                </td>
                <td>
                  <n-button v-if="s.ip" size="small" type="warning" secondary :disabled="unbinding === s.exam_no" :loading="unbinding === s.exam_no" @click="unbind(s)">
                    解除绑定
                  </n-button>
                  <span v-else class="muted">-</span>
                </td>
              </tr>
              <tr v-if="monitor.students.length === 0"><td colspan="9" class="empty">本场暂无考生</td></tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="panel">
        <div class="panel-title-row">
          <h3>登录审计</h3>
          <span class="muted" style="font-size: 12px">最近 {{ monitor.events.length }} 条</span>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>时间</th><th>准考证号</th><th>姓名</th><th>来源 IP</th><th>结果</th><th>说明</th><th>User-Agent</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="ev in monitor.events" :key="ev.id">
                <td class="muted" style="font-size: 12px">{{ fmtDateTime(ev.created_at) }}</td>
                <td class="mono">{{ ev.exam_no || '-' }}</td>
                <td>{{ ev.name || '-' }}</td>
                <td class="mono">{{ ev.ip || '-' }}</td>
                <td><span class="badge" :class="ev.result === 'ok' ? 'ok' : 'err'">{{ ev.result === 'ok' ? '成功' : '拒绝' }}</span></td>
                <td>{{ ev.reason }}</td>
                <td class="muted mono" style="font-size: 11px; max-width: 260px; overflow: hidden; text-overflow: ellipsis" :title="ev.ua">{{ ev.ua || '-' }}</td>
              </tr>
              <tr v-if="monitor.events.length === 0"><td colspan="7" class="empty">暂无登录记录</td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>
    <div v-else-if="!loading" class="empty">请选择场次</div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { adminApi, fmtDateTime } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const route = useRoute()
const fb = useFeedback()
const sessions = ref<any[]>([])
const sessionId = ref('')
const monitor = ref<any>(null)
const loading = ref(false)
const unbinding = ref('')
const error = ref('')
let timer: number | undefined

const sessionOptions = computed(() =>
  sessions.value.map((s) => ({
    label: `${s.name}｜${s.exam_title}｜${sessionStatusLabel(s.status)}`,
    value: s.id,
  })),
)
const selectedSession = computed(() => sessions.value.find((s) => s.id === sessionId.value) || null)

function sessionStatusLabel(s: string) {
  const m: Record<string, string> = { scheduled: '未开始', running: '进行中', closing: '收卷中', ended: '已结束' }
  return m[s] || s
}
function sessionStatusBadge(s: string) {
  return s === 'running' ? 'ok' : s === 'scheduled' ? 'info' : s === 'closing' ? 'warn' : ''
}

let requestSeq = 0
let pending = false
let disposed = false

// 场次列表和监考详情共用序号，切回同一场次也不能采用上次的响应。
async function loadMonitor(refreshSessions = false) {
  if (disposed) return
  const seq = ++requestSeq
  pending = true
  loading.value = refreshSessions
  try {
    if (refreshSessions) {
      const list = await adminApi<any[]>('GET', '/api/admin/sessions')
      if (seq !== requestSeq) return
      sessions.value = list
      if (!list.some((s) => s.id === sessionId.value)) {
        const preferred = list.find((s) => s.status === 'running' || s.status === 'closing') || list[0]
        sessionId.value = preferred?.id || ''
        monitor.value = null
        error.value = ''
      }
    }
    const id = sessionId.value
    if (!id) return
    const data = await adminApi<any>('GET', `/api/admin/sessions/${id}/monitor`)
    if (seq !== requestSeq || id !== sessionId.value) return
    monitor.value = data
    error.value = ''
  } catch (e: any) {
    if (seq === requestSeq) error.value = e.message || '加载监考信息失败'
  } finally {
    if (seq === requestSeq) {
      pending = false
      loading.value = false
    }
  }
}

function onSessionChange(id: string) {
  sessionId.value = id
  monitor.value = null
  error.value = ''
  void loadMonitor()
}

async function unbind(s: any) {
  const id = sessionId.value
  if (!id) return
  if (!(await fb.confirm(`解除 ${s.name || s.exam_no}（${s.exam_no}）在当前场次的机位绑定 ${s.ip}，并使其当前登录下线？解除后学生可在新机位重新登录。`, '解除机位绑定？'))) return
  if (disposed || id !== sessionId.value) return
  unbinding.value = s.exam_no
  try {
    await adminApi('DELETE', `/api/admin/sessions/${id}/bindings/${encodeURIComponent(s.exam_no)}`)
    if (disposed || id !== sessionId.value) return
    fb.ok('已解除绑定')
    await loadMonitor()
  } catch (e: any) {
    if (!disposed && id === sessionId.value) fb.error(e.message || '解除绑定失败')
  } finally {
    unbinding.value = ''
  }
}

onMounted(async () => {
  const qid = (route.query.session_id as string) || ''
  if (qid) sessionId.value = qid
  await loadMonitor(true)
  if (disposed) return
  timer = window.setInterval(() => {
    if (document.hidden || pending) return
    loadMonitor()
  }, 5000)
})
onBeforeUnmount(() => {
  disposed = true
  requestSeq++
  if (timer) window.clearInterval(timer)
})
</script>

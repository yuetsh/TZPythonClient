<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <div class="panel-title-row">
        <h3>学生访问地址</h3>
        <n-button size="small" @click="load">刷新</n-button>
      </div>
      <div v-if="info" class="stack">
        <div v-for="u in info.student_urls" :key="u" class="url-box">
          <span class="mono">{{ u }}</span>
          <div class="url-actions">
            <n-button size="small" @click="downloadEntry(u)">下载入口</n-button>
            <n-button size="small" @click="copy(u)">复制</n-button>
          </div>
        </div>
      </div>
      <div v-else class="empty">加载中…</div>
    </div>

    <div class="grid-stats" v-if="info">
      <div class="stat-card"><div class="num">{{ info.student_count }}</div><div class="lbl">学生总数</div></div>
      <div class="stat-card"><div class="num">{{ info.class_count }}</div><div class="lbl">班级数</div></div>
      <div class="stat-card"><div class="num">{{ info.exam_count }}</div><div class="lbl">试卷数</div></div>
      <div class="stat-card"><div class="num">{{ info.submission_count }}</div><div class="lbl">已提交答卷</div></div>
    </div>

    <div class="panel" v-if="info">
      <div class="panel-title-row">
        <h3>当前考试</h3>
        <n-button size="small" @click="emit('navigate', 'exams')">前往试卷与考试</n-button>
      </div>
      <template v-if="info.current_session">
        <div class="row" style="margin-bottom: 8px; flex-wrap: wrap">
          <strong style="font-size: 16px">{{ info.current_session.exam_title }}</strong>
          <span class="tag">{{ info.current_session.name }}</span>
          <span class="badge" :class="statusClass(info.current_session.status)">{{ sessionLabel(info.current_session.status) }}</span>
          <span class="muted">考生 {{ info.current_session.student_count }} 人</span>
        </div>
        <div class="muted" style="font-size: 13px; margin-bottom: 10px">
          考试时间：{{ fmtDateTime(info.current_session.start_at) }} ~ {{ fmtDateTime(info.current_session.end_at) }}
        </div>
        <div class="row" v-if="info.current_session.status === 'running'">
          <span>剩余时间：<strong class="mono" style="font-size: 18px; color: var(--primary)">{{ fmtTime(remaining) }}</strong></span>
          <span class="muted">已提交 {{ info.current_session.submitted_count }} / 草稿 {{ Math.max(0, info.current_session.submission_count - info.current_session.submitted_count) }}</span>
          <span style="flex: 1"></span>
          <n-button size="small" @click="extend(10)">延时 10 分钟</n-button>
          <n-button size="small" type="error" secondary @click="endExam">结束考试</n-button>
        </div>
        <div class="row" v-else-if="info.current_session.status === 'scheduled'">
          <span class="muted">场次尚未开始，到达开始时间后学生端自动进入答题。</span>
          <span style="flex: 1"></span>
          <n-button size="small" type="error" secondary @click="endExam">取消场次</n-button>
        </div>
        <div class="row" v-else>
          <span class="muted">已结束｜已提交 {{ info.current_session.submitted_count }} 份</span>
          <n-button size="small" @click="emit('navigate', 'grading')">查看提交与成绩</n-button>
        </div>
      </template>
      <template v-else-if="info.current_exam">
        <div class="row">
          <strong style="font-size: 16px">{{ info.current_exam.title }}</strong>
          <span class="muted">尚未安排场次。请到“试卷与考试”中点击“安排场次”。</span>
        </div>
      </template>
      <div v-else class="empty">还没有试卷，请先到“试卷与考试”中从数据中心拉取试卷。</div>
    </div>

    <div class="panel" v-if="info">
      <div class="panel-title-row">
        <h3>Python 运行监控</h3>
        <n-button size="small" @click="load">刷新</n-button>
      </div>
      <div class="grid-stats">
        <div class="stat-card"><div class="num">{{ info.python_runtime.running }} / {{ info.python_runtime.capacity }}</div><div class="lbl">正在执行 / 并发上限</div></div>
        <div class="stat-card"><div class="num" :style="{ color: info.python_runtime.queued > 0 ? 'var(--warn)' : '' }">{{ info.python_runtime.queued }}</div><div class="lbl">排队等待</div></div>
        <div class="stat-card"><div class="num">{{ info.python_runtime.trial_running }} / {{ info.python_runtime.trial_queued }}</div><div class="lbl">试运行 执行 / 排队</div></div>
        <div class="stat-card"><div class="num">{{ info.python_runtime.grading_running }} / {{ info.python_runtime.grading_queued }}</div><div class="lbl">正式判题 执行 / 排队</div></div>
        <div class="stat-card"><div class="num" :style="{ color: info.pending_grade > 0 ? 'var(--warn)' : '' }">{{ info.pending_grade }}</div><div class="lbl">未完成判分题目</div></div>
      </div>
      <div class="muted" style="font-size: 13px; margin-top: 10px">
        Python 并发名额按教师机 CPU 自动调整（{{ info.python_runtime.capacity }} 个，上限 8 个）。正式判题优先；容量大于 1 时至少保留 1 个名额给试运行，避免集中判题时学生无法自测。
      </div>
    </div>

    <div class="panel" v-if="info">
      <h3>运行环境</h3>
      <table>
        <tbody>
          <tr><td style="width: 150px">数据目录</td><td class="mono">{{ info.data_dir }}</td></tr>
          <tr><td>Python 运行环境</td><td><span v-if="info.python_initializing" class="badge warn">初始化中</span><span v-else-if="info.python_ok" class="badge ok">{{ info.python_path || 'Python' }}</span><span v-else class="badge err">不可用：{{ info.python_error }}</span></td></tr>
          <tr><td>本机学校 / 机房</td><td><span v-if="info.school">{{ info.school }} / </span>{{ info.room_name || info.room_id || '未设置' }}</td></tr>
          <tr><td>版本</td><td>{{ info.app_name }} v{{ info.version }}</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { h, ref, onMounted, onBeforeUnmount } from 'vue'
import { NInputNumber } from 'naive-ui'
import { adminApi, fmtDateTime } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()

const emit = defineEmits<{ (e: 'navigate', tab: string): void }>()

const info = ref<any>(null)
const error = ref('')
const remaining = ref(0)
let timer: any = null
let loadTimer: any = null

function sessionLabel(s: string) {
  const m: Record<string, string> = { scheduled: '未开始', running: '进行中', closing: '收卷中', ended: '已结束' }
  return m[s] || s
}
function statusClass(s: string) {
  return s === 'running' ? 'ok' : s === 'ended' ? '' : 'warn'
}
function fmtTime(sec: number) {
  sec = Math.max(0, Math.floor(sec))
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = sec % 60
  const p = (n: number) => String(n).padStart(2, '0')
  return h > 0 ? `${h}:${p(m)}:${p(s)}` : `${p(m)}:${p(s)}`
}

async function load() {
  try {
    info.value = await adminApi<any>('GET', '/api/admin/info')
    error.value = ''
    if (info.value.current_session && info.value.current_session.status === 'running') {
      remaining.value = info.value.current_session.remaining_seconds || 0
    }
  } catch (e: any) {
    error.value = e.message || '加载失败'
  }
}

function downloadEntry(u: string) {
  const safeUrl = JSON.stringify(u).replace(/</g, '\\u003c')
  const html = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta http-equiv="refresh" content="0;url=${u}">
<title>正在打开答题系统…</title>
<script>location.replace(${safeUrl})<\/script>
</head>
<body>
<p>正在打开答题系统，如果没有自动跳转，请点击：<a href="${u}">${u}</a></p>
</body>
</html>
`
  const blob = new Blob([html], { type: 'text/html;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  let host = ''
  try {
    host = new URL(u).hostname
  } catch {}
  a.href = url
  a.download = `答题系统${host ? '-' + host : ''}.html`
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
  } catch (e) {
    fb.info('地址：' + text)
  }
}

async function extend(minutes: number) {
  const cur = info.value?.current_session
  if (!cur) return
  const n = ref(minutes)
  fb.dialog.create({
    title: '延时',
    content: () =>
      h('div', { style: 'display: flex; align-items: center; gap: 8px; margin-top: 12px' }, [
        h('span', null, '延长'),
        h(NInputNumber, {
          value: n.value,
          min: 1,
          max: 600,
          'onUpdate:value': (v: number | null) => {
            n.value = v || 0
          },
        }),
        h('span', null, '分钟'),
      ]),
    positiveText: '确定',
    negativeText: '取消',
    onPositiveClick: async () => {
      const minutesNum = n.value
      if (!minutesNum || minutesNum <= 0) return
      try {
        await adminApi('POST', `/api/admin/sessions/${cur.id}/extend`, { minutes: minutesNum })
        await load()
      } catch (e: any) {
        fb.error(e.message || '延时失败')
      }
    },
  })
}

async function endExam() {
  const cur = info.value?.current_session
  if (!cur) return
  if (!(await fb.confirm('确定结束考试吗？未提交的草稿将自动转为已提交，之后学生不能再提交。'))) return
  try {
    await adminApi('POST', `/api/admin/sessions/${cur.id}/end`)
    await load()
  } catch (e: any) {
    fb.error(e.message || '操作失败')
  }
}

onMounted(() => {
  load()
  timer = setInterval(() => {
    if (remaining.value > 0) remaining.value--
  }, 1000)
  loadTimer = setInterval(load, 4000)
})
onBeforeUnmount(() => {
  clearInterval(timer)
  clearInterval(loadTimer)
})
</script>

<style scoped>
.url-box { display: flex; align-items: center; justify-content: space-between; gap: 12px; background: #eff6ff; border: 1px solid #bfdbfe; border-radius: 10px; padding: 10px 14px; font-size: 17px; font-weight: 600; color: #1d4ed8; }
.url-actions { display: flex; gap: 8px; flex-shrink: 0; }
</style>

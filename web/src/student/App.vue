<template>
  <div class="s-page">
    <!-- 被踢下线 -->
    <n-modal :show="kicked" preset="card" title="登录已失效" :closable="false" :mask-closable="false" style="max-width: 380px; width: calc(100% - 32px)">
      <p style="margin: 0 0 16px">{{ kickedMsg }}</p>
      <n-button type="primary" block @click="backToLogin">重新登录</n-button>
    </n-modal>

    <!-- 启动加载 -->
    <div v-if="!booted" class="center-box full">
      <p>正在加载…</p>
    </div>

    <!-- 登录页 -->
    <div v-else-if="!exam" class="login-wrap">
      <div class="login-card card">
        <div class="brand">
          <div class="logo">Py</div>
          <h1>台州市中职Python技能测试程序</h1>
          <p class="sub">学生登录</p>
        </div>
        <form @submit.prevent="doLogin">
          <div class="form-label class-label">
            <span>班级</span>
            <n-button text type="primary" attr-type="button" :disabled="loadingStudents || loggingIn" @click="loadStudents">刷新名单</n-button>
          </div>
          <div v-if="loadingStudents" class="name-hint">正在加载学生名单…</div>
          <div v-else-if="!students.length && !loginError" class="name-hint">暂无可登录的场次名单，请联系监考老师。</div>
          <template v-else-if="students.length">
            <div class="name-grid class-grid" role="group" aria-label="班级">
              <button
                v-for="cls in loginClasses" :key="cls" type="button" class="name-chip"
                :class="{ active: login.selectedClass === cls }" :aria-pressed="login.selectedClass === cls"
                :disabled="loggingIn" @click="selectLoginClass(cls)"
              >{{ cls }}</button>
            </div>
            <span class="form-label">姓名</span>
            <div v-if="!login.selectedClass" class="name-hint">请先选择班级</div>
            <div v-else class="name-grid" role="group" aria-label="姓名">
              <button
                v-for="name in loginNames" :key="name" type="button" class="name-chip"
                :class="{ active: login.name === name }" :aria-pressed="login.name === name"
                :disabled="loggingIn" @click="selectLoginName(name)"
              >{{ name }}</button>
            </div>
            <label class="form-label" for="exam-no">准考证号</label>
            <n-input v-model:value="login.exam_no" :input-props="{ id: 'exam-no' }" autocomplete="off" placeholder="请输入准考证号" :disabled="!login.name || loggingIn" @keyup.enter="doLogin" />
          </template>
          <n-alert v-if="loginError" type="error" :bordered="false" style="margin-top: 12px">{{ loginError }}</n-alert>
          <n-button v-if="students.length" type="primary" block attr-type="submit" style="margin-top: 18px" :disabled="loggingIn" :loading="loggingIn">
            {{ loggingIn ? '登录中…' : '登 录' }}
          </n-button>
        </form>
      </div>
      <p class="foot">请使用 Chrome 浏览器访问｜如名单中没有你的姓名，请联系监考老师</p>
    </div>

    <!-- 已登录 -->
    <template v-else>
      <header ref="topbarRef" class="exam-header">
        <div class="topbar">
          <div class="tb-left">
            <strong class="tb-title">{{ exam.title || '考试' }}</strong>
            <span v-if="exam.session_name" class="tb-session">{{ exam.session_name }}</span>
            <span class="tb-student">{{ exam.student_name }}｜{{ exam.exam_no }}</span>
          </div>
          <div class="tb-right">
            <template v-if="canEdit">
              <span class="save-status" :class="saveStatus">{{ saveText }}</span>
              <button type="button" class="sheet-toggle" @click="sheetOpen = true">
                答题卡<span v-if="totalQuestions">（{{ answeredCount }}/{{ totalQuestions }}）</span>
              </button>
            </template>
            <span v-if="exam.status === 'running'" class="timer" :class="{ warn: remaining <= 300 }">{{ fmtTime(remaining) }}</span>
            <span class="badge status-badge" :class="submitted ? 'ok' : ''">{{ submitted ? '已提交' : '未提交' }}</span>
            <n-button v-if="canEdit" type="primary" size="small" :disabled="submitting" :loading="submitting" @click="submitNow(false)">
              {{ submitting ? '提交中…' : '提交试卷' }}
            </n-button>
            <n-button size="small" @click="logout">退出</n-button>
          </div>
        </div>
        <div v-if="updatedQuestions.length && canEdit" class="paper-update" role="status">
          <strong>试题已更新，请复查</strong>
          <div class="updated-questions">
            <n-button v-for="item in updatedQuestions" :key="item.id" size="small" @click="jumpTo(item.id)">第 {{ item.no }} 题</n-button>
          </div>
          <n-button size="small" @click="updatedQuestions = []">知道了</n-button>
        </div>
      </header>

      <main class="main">
        <div v-if="loading" class="center-box">
          <p>加载中…</p>
        </div>

        <div v-else-if="exam.status === 'no_exam'" class="center-box card msg-card">
          <h2>当前没有安排考试</h2>
          <p class="muted">请等待监考老师通知，页面会自动刷新。</p>
        </div>

        <div v-else-if="exam.status === 'ready'" class="center-box card msg-card">
          <h2>考试尚未开始</h2>
          <p class="muted" v-if="exam.session_name">本场：{{ exam.session_name }}</p>
          <div v-if="exam.start_at" class="start-countdown">
            <div class="sc-label">距离考试开始还有</div>
            <div class="sc-value">{{ fmtTime(startRemaining) }}</div>
          </div>
          <p class="muted" v-if="exam.start_at">考试开始时间：{{ fmtDateTime(exam.start_at) }}</p>
          <p class="muted">请稍候，开始时间到达后页面会自动进入答题。</p>
        </div>

        <div v-else-if="exam.status === 'closing' || (exam.status === 'running' && !submitted && remaining <= 0)" class="center-box card msg-card">
          <h2>收卷中</h2>
          <p class="muted">{{ submitted ? '试卷已提交。' : '答题时间已到，答案已锁定。请保持页面打开，等待交卷结果。' }}</p>
        </div>

        <div v-else-if="exam.status === 'ended'" class="center-box card msg-card">
          <h2>考试已结束</h2>
          <p class="muted" v-if="submitted">试卷已提交，系统将自动判分。</p>
          <p class="muted" v-else>你没有提交答卷。</p>
          <n-button type="primary" style="margin-top: 14px" @click="logout">退出登录</n-button>
        </div>

        <template v-else-if="exam.status === 'running'">
          <div v-if="submitted" class="center-box card msg-card">
            <h2>试卷已提交</h2>
            <p class="muted">提交时间：{{ fmtDateTime(exam.submitted_at) }}</p>
            <p class="muted">答案已锁定，不能修改，也不能再次提交。系统将自动判分。</p>
          </div>

          <template v-else>
          <div v-if="remaining <= 300 && remaining > 0" class="finish-soon" :class="{ urgent: remaining <= 60 }">
            <div class="fs-text">
              <strong>最后 5 分钟</strong>
              <span>距离考试结束还有 {{ fmtTime(remaining) }}，请尽快检查并提交试卷，到时将提交教师机已保存的答案。</span>
            </div>
            <n-button type="warning" size="small" :disabled="submitting" :loading="submitting" @click="submitNow(false)">立即提交</n-button>
          </div>
          <div class="exam-layout">
            <div class="exam-content">
              <section
                v-for="(q, idx) in exam.questions"
                :key="q.id"
                :id="`q-${q.id}`"
                :data-qid="q.id"
                class="q-card card"
                :class="{ current: activeQid === q.id }"
              >
            <div class="q-head">
              <span class="q-no">{{ idx + 1 }}</span>
              <span class="q-type">{{ typeLabel(q.type) }}</span>
              <span v-if="q.scoring === 'void'" class="q-score">已作废</span>
              <span v-else class="q-score">{{ q.score }} 分</span>
            </div>
            <div class="q-stem" v-html="highlightStemHtml(q.stem)"></div>

            <div v-if="q.scoring" class="scoring-note">
              {{ q.scoring === 'void' ? '本题作废，不计入总分。' : `交卷后本题统一得 ${q.score} 分。` }}
              无需作答，已填内容保留。
            </div>
            <!-- 单选 -->
            <div v-else-if="q.type === 'single'" class="opts">
              <div v-for="o in q.options" :key="o.key" class="opt" :class="{ active: answers[q.id]?.choice === o.key }" @click="answers[q.id].choice = o.key">
                <n-radio :checked="answers[q.id]?.choice === o.key" @update:checked="(v: boolean) => v && (answers[q.id].choice = o.key)" @click.stop />
                <span class="opt-key">{{ o.key }}</span>
                <span class="opt-text">{{ o.text }}</span>
              </div>
            </div>

            <!-- 多选 -->
            <div v-else-if="q.type === 'multiple'" class="opts">
              <div v-for="o in q.options" :key="o.key" class="opt" :class="{ active: answers[q.id]?.choices?.includes(o.key) }" @click="toggleChoice(q.id, o.key, !answers[q.id]?.choices?.includes(o.key))">
                <n-checkbox :checked="answers[q.id]?.choices?.includes(o.key)" @update:checked="(v: boolean) => toggleChoice(q.id, o.key, v)" @click.stop />
                <span class="opt-key">{{ o.key }}</span>
                <span class="opt-text">{{ o.text }}</span>
              </div>
            </div>

            <!-- 判断 -->
            <div v-else-if="q.type === 'judge'" class="opts row">
              <div class="opt" :class="{ active: answers[q.id]?.bool === true }" @click="answers[q.id].bool = true">
                <n-radio :checked="answers[q.id]?.bool === true" @update:checked="(v: boolean) => v && (answers[q.id].bool = true)" @click.stop />
                <span class="opt-text">正确</span>
              </div>
              <div class="opt" :class="{ active: answers[q.id]?.bool === false }" @click="answers[q.id].bool = false">
                <n-radio :checked="answers[q.id]?.bool === false" @update:checked="(v: boolean) => v && (answers[q.id].bool = false)" @click.stop />
                <span class="opt-text">错误</span>
              </div>
            </div>

            <!-- 代码填空 -->
            <div v-else-if="q.type === 'blank'" class="code-blanks">
              <div v-if="q.code_template" class="code-template"><template v-for="(seg, si) in codeSegments(q)" :key="si"><span v-if="'text' in seg" v-html="highlightPython(seg.text)"></span><input v-else class="blank-input" :class="{ filled: !!(answers[q.id].blanks[seg.blank] || '').trim() }" :style="{ width: Math.max(4, (answers[q.id].blanks[seg.blank] || '').length + 1) + 'ch' }" v-model="answers[q.id].blanks[seg.blank]" :placeholder="`第${seg.blank + 1}空`" spellcheck="false" autocomplete="off" autocapitalize="off" /></template></div>
              <div v-else class="blanks">
                <div v-for="(_, bi) in q.blank_count" :key="bi" class="blank-row">
                  <span class="blank-label">第 {{ bi + 1 }} 空</span>
                  <n-input v-model:value="answers[q.id].blanks[bi]" :placeholder="`请输入第 ${bi + 1} 空的答案`" style="font-family: Consolas, 'Courier New', monospace; font-size: 18px" />
                </div>
              </div>
              <CodeRunPanel
                v-if="q.code_template"
                v-model="runInputs[q.id]"
                :result="runResults[q.id]"
                input-hint="测试输入（可选）：代码里用到 input() 时，每行填写一个输入数据；留空时不提供输入"
                placeholder="例如：4"
                @run="runCode(q)"
              />
            </div>

            <!-- 程序题 -->
            <div v-else-if="q.type === 'program'" class="program">
              <div class="prog-bar">
                <span>Python 代码</span>
                <span class="hint">运行时限 {{ (q.time_limit_ms || 2000) / 1000 }} 秒</span>
              </div>
              <CodeEditor
                v-model="answers[q.id].code"
                :placeholder="q.starter_code || '请在此编写 Python 代码'"
                height="320px"
              />
              <CodeRunPanel
                v-model="runInputs[q.id]"
                :result="runResults[q.id]"
                input-hint="测试输入（可选）：代码里用到 input() 时，每行填写一个输入数据；留空时不提供输入"
                placeholder="例如：3"
                @run="runCode(q)"
              />
            </div>
              </section>
            </div>

            <aside class="answer-sheet card" :class="{ open: sheetOpen }">
              <div class="sheet-head">
                <strong>答题卡</strong>
                <button type="button" class="sheet-close" aria-label="关闭答题卡" @click="sheetOpen = false">×</button>
              </div>
              <div class="sheet-progress">
                <template v-if="totalQuestions">已答 <b>{{ answeredCount }}</b> / {{ totalQuestions }} 题</template>
                <template v-else>无需作答，请提交试卷</template>
              </div>
              <div v-for="grp in sheetGroups" :key="grp.type" class="sheet-group">
                <div class="sheet-group-title">{{ grp.label }} <span>共 {{ grp.items.length }} 题</span></div>
                <div class="sheet-grid">
                  <button
                    v-for="it in grp.items"
                    :key="it.q.id"
                    type="button"
                    class="sheet-item"
                    :class="{ exempt: it.q.scoring, done: !it.q.scoring && isAnswered(it.q), current: activeQid === it.q.id }"
                    :title="`第 ${it.no} 题（${grp.label}）${it.q.scoring ? '无需作答' : isAnswered(it.q) ? '已答' : '未答'}`"
                    @click="jumpTo(it.q.id)"
                  >
                    {{ it.no }}
                  </button>
                </div>
              </div>
              <div class="sheet-legend">
                <span><i class="lg done"></i>已答</span>
                <span><i class="lg"></i>未答</span>
                <span v-if="totalQuestions < exam.questions.length"><i class="lg exempt"></i>无需作答</span>
              </div>
            </aside>
          </div>
          <div v-if="sheetOpen" class="sheet-mask" @click="sheetOpen = false"></div>
          </template>
        </template>
      </main>
    </template>
  </div>
</template>

<script setup lang="ts">
import { h, reactive, ref, computed, onMounted, onBeforeUnmount, watch, nextTick, defineAsyncComponent } from 'vue'
import { api, ApiError, fmtDateTime } from '../shared/api'
import { highlightPython, highlightStemHtml } from '../shared/highlight'
import { useFeedback } from '../shared/feedback'
const CodeEditor = defineAsyncComponent(() => import('../shared/CodeEditor.vue'))
import CodeRunPanel from './RunPanel.vue'

const fb = useFeedback()

const booted = ref(false)
const loading = ref(false)
const exam = ref<any>(null)
const answers = reactive<Record<string, any>>({})
const loggingIn = ref(false)
const login = reactive({ selectedClass: '', name: '', exam_no: '' })
const loginError = ref('')
const students = ref<{ class_name: string; name: string }[]>([])
const loadingStudents = ref(false)
const loginClasses = computed(() =>
  Array.from(new Set(students.value.map(s => s.class_name))).sort((a, b) => a.localeCompare(b, 'zh', { numeric: true })),
)
const loginNames = computed(() => students.value.filter(s => s.class_name === login.selectedClass).map(s => s.name))

function selectLoginName(name: string) {
  if (login.name === name) return
  login.name = name
  login.exam_no = ''
  loginError.value = ''
}

function selectLoginClass(cls: string) {
  if (login.selectedClass === cls) return
  login.selectedClass = cls
  selectLoginName('')
}

async function loadStudents() {
  loadingStudents.value = true
  students.value = []
  login.selectedClass = ''
  login.name = ''
  login.exam_no = ''
  loginError.value = ''
  try {
    const options = await api<typeof students.value>('GET', '/api/student/students')
    students.value = options.map(s => ({ ...s, class_name: s.class_name || '未分班' }))
    if (loginClasses.value.length === 1) selectLoginClass(loginClasses.value[0])
  } catch (e: any) {
    loginError.value = e.message || '获取名单失败，请刷新名单重试'
  } finally {
    loadingStudents.value = false
  }
}
const kicked = ref(false)
const kickedMsg = ref('')
const remaining = ref(0)
const startRemaining = ref(0)
let deadlineMono = 0
let startDeadlineMono = 0
let lastReadyReloadAt = 0
// 倒计时使用单调时钟（performance.now）锚定服务端下发的剩余时间或服务端时间与开始时间之差，
// 学生修改本机系统时间不会影响倒计时；最终时限仍以服务端为准。
const monoNow = () => (typeof performance !== 'undefined' && typeof performance.now === 'function' ? performance.now() : Date.now())
const submitting = ref(false)
const saveStatus = ref('') // saving | saved | error | ''
const submitted = computed(() => !!exam.value?.submitted)
const sheetOpen = ref(false)
const activeQid = ref('')
const updatedQuestions = ref<{ id: string; no: number }[]>([])
// 顶部栏在窄屏会换行变高，测量实际高度供吸顶栏与题卡滚动定位使用
const topbarRef = ref<HTMLElement | null>(null)
let topbarObserver: ResizeObserver | null = null
function syncTopbarHeight() {
  const h = topbarRef.value?.offsetHeight || 58
  document.documentElement.style.setProperty('--topbar-h', `${h}px`)
}
watch(topbarRef, (el) => {
  topbarObserver?.disconnect()
  topbarObserver = null
  if (el) {
    if (typeof ResizeObserver !== 'undefined') {
      topbarObserver = new ResizeObserver(syncTopbarHeight)
      topbarObserver.observe(el)
    }
    syncTopbarHeight()
  } else {
    document.documentElement.style.removeProperty('--topbar-h')
  }
})
const requiredQuestions = computed(() => (exam.value?.questions || []).filter((q: any) => !q.scoring))
const totalQuestions = computed(() => requiredQuestions.value.length)
const answeredCount = computed(() => requiredQuestions.value.filter(isAnswered).length)
const saveText = computed(() => {
  if (saveStatus.value === 'saving') return '正在保存…'
  if (saveStatus.value === 'saved') return '答案已自动保存'
  if (saveStatus.value === 'error') return '保存失败，请检查网络（答案已暂存在本页）'
  return ''
})

let saveTimer: any = null
let tickTimer: any = null
let pollTimer: any = null
const canEdit = computed(() => exam.value?.status === 'running' && !submitted.value && remaining.value > 0 && !kicked.value)
let loginEpoch = 0
let loadId = 0
let saveId = 0
let draftSeq = 0
function cancelSave() {
  clearTimeout(saveTimer)
  saveId++
  savingEnabled = false
  saveStatus.value = ''
}
function leaveAccount() {
  loginEpoch++
  loadId++
  cancelSave()
  submitting.value = false
  loading.value = false
}
let savingEnabled = false
let pollBusy = false
const remindedFiveMin = ref(false)

// 刷新后恢复滚动位置：以场次/考试+准考证号为键保存在 sessionStorage
const SCROLL_PREFIX = 'tz_student_scroll:'
let restoredScrollKey = ''
let restoreGen = 0
let restoringScroll = false
let scrollSaveRaf = 0
let prevScrollRestoration: ScrollRestoration | null = null

function scrollStorageKey() {
  const e = exam.value
  if (!e || e.status !== 'running' || e.submitted) return ''
  return `${SCROLL_PREFIX}${e.exam_id || ''}:${e.exam_no || ''}`
}
function clearAllScrollStates() {
  try {
    for (let i = sessionStorage.length - 1; i >= 0; i--) {
      const k = sessionStorage.key(i)
      if (k && k.startsWith(SCROLL_PREFIX)) sessionStorage.removeItem(k)
    }
  } catch (e) {
    /* ignore */
  }
}
function clearScrollState() {
  const key = scrollStorageKey()
  if (!key) return
  try {
    sessionStorage.removeItem(key)
  } catch (e) {
    /* ignore */
  }
}
function readScrollState(key: string): { y: number; qid?: string } | null {
  try {
    const raw = sessionStorage.getItem(key)
    if (!raw) return null
    const o = JSON.parse(raw)
    if (!o || typeof o.y !== 'number' || !isFinite(o.y) || o.y <= 0) return null
    return { y: o.y, qid: typeof o.qid === 'string' ? o.qid : '' }
  } catch (e) {
    return null
  }
}
function writeScrollState() {
  if (restoringScroll) return
  const key = scrollStorageKey()
  if (!key) return
  try {
    sessionStorage.setItem(key, JSON.stringify({ y: Math.round(window.scrollY), qid: activeQid.value }))
  } catch (e) {
    /* ignore */
  }
}
function onWindowScroll() {
  if (restoringScroll || scrollSaveRaf) return
  scrollSaveRaf = requestAnimationFrame(() => {
    scrollSaveRaf = 0
    writeScrollState()
  })
}
function onPageHide() {
  if (savingEnabled && canEdit.value && ['saving', 'error'].includes(saveStatus.value)) {
    const body = JSON.stringify({ session_id: exam.value.session_id, answers: collectAnswers(), draft_seq: ++draftSeq })
    void fetch('/api/student/answers', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body, keepalive: true }).catch(() => {})
  }
  if (scrollSaveRaf) {
    cancelAnimationFrame(scrollSaveRaf)
    scrollSaveRaf = 0
  }
  writeScrollState()
}
function restoreScroll(key: string) {
  const st = readScrollState(key)
  const gen = ++restoreGen
  if (!st) {
    restoringScroll = false
    return
  }
  if (st.qid && (exam.value?.questions || []).some((q: any) => q.id === st.qid)) activeQid.value = st.qid
  restoringScroll = true
  let userInteracted = false
  const target = st.y
  const started = Date.now()
  const onIntent = () => {
    userInteracted = true
  }
  const cleanup = () => {
    window.removeEventListener('wheel', onIntent)
    window.removeEventListener('touchstart', onIntent)
    window.removeEventListener('keydown', onIntent)
  }
  window.addEventListener('wheel', onIntent, { passive: true })
  window.addEventListener('touchstart', onIntent, { passive: true })
  window.addEventListener('keydown', onIntent)
  const step = () => {
    if (gen !== restoreGen) {
      cleanup()
      return
    }
    if (userInteracted) {
      cleanup()
      restoringScroll = false
      writeScrollState()
      return
    }
    const maxY = Math.max(0, document.documentElement.scrollHeight - window.innerHeight)
    const y = Math.min(target, maxY)
    if (Math.abs(window.scrollY - y) > 1) window.scrollTo(0, y)
    const reached = maxY >= target - 1 && Math.abs(window.scrollY - target) <= 2
    // 异步组件（代码编辑器）、图片等仍在撑开页面时持续重试，最多 3 秒
    if (reached || Date.now() - started > 3000) {
      cleanup()
      if (gen === restoreGen) {
        restoringScroll = false
        writeScrollState()
      }
      return
    }
    setTimeout(step, 60)
  }
  setTimeout(step, 0)
}

const sheetGroups = computed(() => {
  const groups: { type: string; label: string; items: { q: any; no: number }[] }[] = []
  const byType = new Map<string, { type: string; label: string; items: { q: any; no: number }[] }>()
  ;(exam.value?.questions || []).forEach((q: any, i: number) => {
    let g = byType.get(q.type)
    if (!g) {
      g = { type: q.type, label: typeLabel(q.type), items: [] }
      byType.set(q.type, g)
      groups.push(g)
    }
    g.items.push({ q, no: i + 1 })
  })
  return groups
})
function typeLabel(t: string) {
  const m: Record<string, string> = { single: '单选题', multiple: '多选题', judge: '判断题', blank: '代码填空题', program: '程序题' }
  return m[t] || t
}

type CodeSeg = { text: string } | { blank: number }
function codeSegments(q: any): CodeSeg[] {
  const tpl: string = q.code_template || ''
  const out: CodeSeg[] = []
  const re = /\{\{\s*(\d+)\s*\}\}/g
  const count = q.blank_count || 0
  let last = 0
  let m: RegExpExecArray | null
  while ((m = re.exec(tpl)) !== null) {
    if (m.index > last) out.push({ text: tpl.slice(last, m.index) })
    const n = Number(m[1])
    out.push({ blank: Math.min(Math.max(n - 1, 0), Math.max(count - 1, 0)) })
    last = re.lastIndex
  }
  if (last < tpl.length) out.push({ text: tpl.slice(last) })
  return out
}

function anchorStartCountdown(startAt?: string, serverTime?: string) {
  if (!startAt || !serverTime) {
    startRemaining.value = 0
    startDeadlineMono = 0
    return
  }
  const diff = Date.parse(startAt) - Date.parse(serverTime)
  if (!isFinite(diff)) {
    startRemaining.value = 0
    startDeadlineMono = 0
    return
  }
  const ms = Math.max(0, diff)
  startDeadlineMono = monoNow() + ms
  startRemaining.value = Math.ceil(ms / 1000)
}

function fmtTime(sec: number) {
  sec = Math.max(0, Math.floor(sec))
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = sec % 60
  const p = (n: number) => String(n).padStart(2, '0')
  return h > 0 ? `${h}:${p(m)}:${p(s)}` : `${p(m)}:${p(s)}`
}

function buildAnswers(data: any) {
  savingEnabled = false
  remindedFiveMin.value = false
  for (const k of Object.keys(answers)) delete answers[k]
  for (const q of data.questions || []) {
    const a = (data.answers && data.answers[q.id]) || {}
    if (q.type === 'single') {
      answers[q.id] = { choice: a.choice || '' }
    } else if (q.type === 'multiple') {
      answers[q.id] = { choices: Array.isArray(a.choices) ? [...a.choices] : [] }
    } else if (q.type === 'judge') {
      answers[q.id] = { bool: typeof a.bool === 'boolean' ? a.bool : null }
    } else if (q.type === 'blank') {
      const arr: string[] = Array.isArray(a.blanks) ? [...a.blanks] : []
      while (arr.length < (q.blank_count || 0)) arr.push('')
      answers[q.id] = { blanks: arr }
    } else if (q.type === 'program') {
      answers[q.id] = { code: a.code || '' }
    }
  }
  nextTick(() => {
    savingEnabled = true
  })
}

function toggleChoice(qid: string, key: string, checked: boolean) {
  const a = answers[qid]
  if (!a) return
  const arr: string[] = Array.isArray(a.choices) ? a.choices.slice() : []
  const i = arr.indexOf(key)
  if (checked && i < 0) arr.push(key)
  if (!checked && i >= 0) arr.splice(i, 1)
  a.choices = arr
}

function collectAnswers() {
  const out: Record<string, any> = {}
  if (!exam.value) return out
  for (const q of exam.value.questions || []) {
    const a = answers[q.id] || {}
    if (q.type === 'single') {
      if (a.choice) out[q.id] = { choice: a.choice }
    } else if (q.type === 'multiple') {
      if (Array.isArray(a.choices) && a.choices.length) out[q.id] = { choices: [...a.choices] }
    } else if (q.type === 'judge') {
      if (typeof a.bool === 'boolean') out[q.id] = { bool: a.bool }
    } else if (q.type === 'blank') {
      const arr: string[] = a.blanks || []
      if (arr.some((x) => (x || '').trim() !== '')) out[q.id] = { blanks: [...arr] }
    } else if (q.type === 'program') {
      if ((a.code || '').trim() !== '') out[q.id] = { code: a.code }
    }
  }
  return out
}

function syncDeadline(data: any, sentAt: number) {
  const now = monoNow()
  const ms = data.remaining_ms ?? (data.remaining_seconds || 0) * 1000
  deadlineMono = now + Math.max(0, ms - (now - sentAt) / 2)
  remaining.value = Math.max(0, Math.ceil((deadlineMono - now) / 1000))
}

async function loadExam(silent = false) {
  const id = ++loadId
  if (!silent) loading.value = true
  try {
    const sentAt = monoNow()
    const data = await api<any>('GET', '/api/student/exam')
    if (id !== loadId) return
    const prevStatus = exam.value?.status
    const wasSameExam = exam.value && exam.value.exam_id === data.exam_id && exam.value.session_id === data.session_id
    if (!wasSameExam || data.status !== 'running' || data.submitted) cancelSave()
    if (!wasSameExam) {
      submitting.value = false
      for (const k of Object.keys(runResults)) delete runResults[k]
      for (const k of Object.keys(runInputs)) delete runInputs[k]
    }
    if (data.status === 'running' && (prevStatus !== 'running' || !wasSameExam)) {
      updatedQuestions.value = []
      draftSeq = data.draft_seq || 0
      buildAnswers(data)
    } else if (data.status === 'running' && !data.submitted && data.paper_version !== exam.value.paper_version) {
      // 同步时题号和顺序固定。只比较学生可见字段，保留尚未自动保存的输入。
      const pending = new Set(updatedQuestions.value.map(item => item.id))
      updatedQuestions.value = []
      for (const [i, q] of data.questions.entries()) {
        const changed = JSON.stringify(q) !== JSON.stringify(exam.value.questions[i])
        if (changed || pending.has(q.id)) updatedQuestions.value.push({ id: q.id, no: i + 1 })
        if (changed) delete runResults[q.id]
      }
    }
    exam.value = data
    if (data.status === 'running') {
      syncDeadline(data, sentAt)
    } else if (data.status === 'ready') {
      anchorStartCountdown(data.start_at, data.server_time)
    }
  } finally {
    if (id === loadId) loading.value = false
  }
}

function scheduleSave(immediate = false) {
  if (!canEdit.value || !savingEnabled) return
  const session_id = exam.value.session_id
  const id = ++saveId
  saveStatus.value = 'saving'
  clearTimeout(saveTimer)
  const send = async () => {
    if (id !== saveId || !canEdit.value || exam.value.session_id !== session_id) return
    try {
      await api('PUT', '/api/student/answers', { session_id, answers: collectAnswers(), draft_seq: ++draftSeq })
      if (id !== saveId) return
      saveStatus.value = 'saved'
      setTimeout(() => {
        if (id === saveId) saveStatus.value = ''
      }, 2000)
    } catch (e: any) {
      if (id !== saveId) return
      if (e instanceof ApiError && (e.code === 40100 || e.code === 40101)) return onKicked(e.message)
      saveStatus.value = 'error'
      if (!(e instanceof ApiError && e.status >= 400 && e.status < 500)) {
        saveTimer = setTimeout(send, remaining.value <= 30 ? 300 : 1500)
      }
    }
  }
  // 收卷前直接发送，较早发出的请求即使晚到也不能覆盖后续答案。
  if (immediate || deadlineMono - monoNow() <= 30000) void send()
  else saveTimer = setTimeout(send, 1000)
}

watch(
  answers,
  () => {
    if (!savingEnabled) return
    scheduleSave()
  },
  { deep: true },
)

function onKicked(msg: string) {
  leaveAccount()
  kickedMsg.value = msg || '你的账号已在其他设备登录，请重新登录'
  kicked.value = true
}

function backToLogin() {
  kicked.value = false
  clearAllScrollStates()
  restoredScrollKey = ''
  exam.value = null
  void loadStudents()
  for (const k of Object.keys(answers)) delete answers[k]
  for (const k of Object.keys(runResults)) delete runResults[k]
  for (const k of Object.keys(runInputs)) delete runInputs[k]
}

async function doLogin() {
  if (loggingIn.value) return
  loginError.value = ''
  const examNo = (login.exam_no || '').trim()
  if (!login.selectedClass) {
    loginError.value = '请先选择班级'
    return
  }
  if (!login.name || !examNo) {
    loginError.value = '请选择姓名并输入准考证号'
    return
  }
  loggingIn.value = true
  try {
    await api('POST', '/api/student/login', { name: login.name, exam_no: examNo })
    kicked.value = false
    login.exam_no = ''
    clearAllScrollStates()
    restoredScrollKey = ''
    await loadExam()
  } catch (e: any) {
    loginError.value = e.message || '登录失败'
  } finally {
    loggingIn.value = false
  }
}

async function logout() {
  leaveAccount()
  try {
    await api('POST', '/api/student/logout')
  } catch (e) {
    /* ignore */
  }
  backToLogin()
}

function isAnswered(q: any) {
  const a = answers[q.id] || {}
  if (q.type === 'single') return !!a.choice
  if (q.type === 'multiple') return Array.isArray(a.choices) && a.choices.length > 0
  if (q.type === 'judge') return typeof a.bool === 'boolean'
  if (q.type === 'blank') return Array.isArray(a.blanks) && a.blanks.some((x: any) => String(x || '').trim() !== '')
  if (q.type === 'program') return String(a.code || '').trim() !== ''
  return false
}

function jumpTo(qid: string) {
  activeQid.value = qid
  sheetOpen.value = false
  const el = document.getElementById(`q-${qid}`)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

let qObserver: IntersectionObserver | null = null
let observerGen = 0
const visibleQids = new Set<string>()

function setupQuestionObserver() {
  qObserver?.disconnect()
  qObserver = null
  visibleQids.clear()
  const gen = ++observerGen
  const qs = exam.value?.questions || []
  if (!exam.value || exam.value.status !== 'running' || exam.value.submitted || !qs.length) return
  if (!qs.some((q: any) => q.id === activeQid.value)) activeQid.value = qs[0].id
  if (typeof IntersectionObserver === 'undefined') return
  nextTick(() => {
    if (gen !== observerGen || !exam.value || exam.value.status !== 'running' || exam.value.submitted) return
    qObserver = new IntersectionObserver(
      (entries) => {
        for (const e of entries) {
          const id = (e.target as HTMLElement).dataset.qid
          if (!id) continue
          if (e.isIntersecting) visibleQids.add(id)
          else visibleQids.delete(id)
        }
        const first = (exam.value?.questions || []).find((q: any) => visibleQids.has(q.id))
        if (first) activeQid.value = first.id
      },
      { rootMargin: `-${(topbarRef.value?.offsetHeight || 58) + 12}px 0px -55% 0px`, threshold: 0 },
    )
    document.querySelectorAll<HTMLElement>('.q-card[data-qid]').forEach((el) => qObserver!.observe(el))
  })
}

watch(
  [() => exam.value?.status, () => exam.value?.submitted, () => exam.value?.session_id, () => (exam.value?.questions || []).length],
  () => {
    sheetOpen.value = false
    const key = scrollStorageKey()
    if (key && key !== restoredScrollKey) {
      restoredScrollKey = key
      restoreScroll(key)
    } else if (!key) {
      restoredScrollKey = ''
      restoreGen++
      restoringScroll = false
    }
    setupQuestionObserver()
  },
)

function unansweredList() {
  const out: { no: number; label: string }[] = []
  for (const [i, q] of (exam.value?.questions || []).entries()) {
    if (!q.scoring && !isAnswered(q)) out.push({ no: i + 1, label: typeLabel(q.type) })
  }
  return out
}

function confirmSubmit(): Promise<boolean> {
  const missing = unansweredList()
  const content = () =>
    h('div', { style: 'line-height: 1.8' }, [
      updatedQuestions.value.length
        ? h('div', { style: 'color: #b45309' }, `第 ${updatedQuestions.value.map(item => item.no).join('、')} 题已更新，请确认已复查。`)
        : null,
      missing.length
        ? h('div', { style: 'color: #b45309; font-weight: 700; margin-bottom: 4px' }, `还有 ${missing.length} 题未作答：`)
        : h('div', { style: 'color: #15803d; margin-bottom: 4px' }, totalQuestions.value ? '需作答的题目均已完成。' : '本卷无需作答，仍需交卷。'),
      missing.length
        ? h('div', { style: 'margin-bottom: 8px; word-break: break-word' }, missing.map((m) => `第 ${m.no} 题（${m.label}）`).join('、'))
        : null,
      h('div', null, '确定要提交试卷吗？提交后不能修改答案，也不能再次提交。'),
    ])
  return new Promise((resolve) => {
    let settled = false
    const done = (v: boolean) => {
      if (!settled) {
        settled = true
        resolve(v)
      }
    }
    fb.dialog.warning({
      title: '确认提交',
      content,
      positiveText: '确定提交',
      negativeText: '再检查一下',
      onPositiveClick: () => done(true),
      onNegativeClick: () => done(false),
      onClose: () => done(false),
      onMaskClick: () => done(false),
    })
  })
}

async function submitNow(auto: boolean) {
  if (kicked.value || submitting.value || submitted.value || exam.value?.status !== 'running') return
  const session_id = exam.value.session_id
  const epoch = loginEpoch
  const current = () => epoch === loginEpoch && exam.value?.session_id === session_id
  if (!auto && (!(await confirmSubmit()) || !current() || !canEdit.value || submitting.value)) return

  // 到时只确认原场次已保存的草稿，重试不会读到下一场的答案。
  const payload = auto ? { session_id, closing_only: true } : { session_id, answers: collectAnswers() }
  const retryUntil = Math.min(monoNow(), deadlineMono) + 30000
  submitting.value = true
  cancelSave()
  try {
    // 等待截止前已发出的保存请求，最终有效性仍由教师机的截止时间判断。
    if (auto) await new Promise(resolve => setTimeout(resolve, 1000))
    while (epoch === loginEpoch) {
      try {
        const res = await api<any>('POST', '/api/student/submit', payload)
        if (!current()) return
        clearScrollState()
        exam.value.submitted = true
        exam.value.revision = res.revision
        exam.value.submitted_at = res.submitted_at
        return
      } catch (e: any) {
        if (epoch !== loginEpoch) return
        if (e instanceof ApiError && (e.code === 40100 || e.code === 40101)) {
          onKicked(e.message)
          return
        }
        if (!auto && current() && canEdit.value) {
          savingEnabled = true
          scheduleSave()
          fb.error(e.message || '提交失败，请重试')
          return
        }
        if (e instanceof ApiError && e.status >= 400 && e.status < 500) {
          // 教师可能刚刚延时。重新取得场次状态，恢复答题或显示已交卷结果。
          if (current()) await loadExam(true).catch(() => {})
          return
        }
        await new Promise(resolve => setTimeout(resolve, 1500))
        if (monoNow() >= retryUntil || (current() && submitted.value)) return
      }
    }
  } finally {
    if (current()) submitting.value = false
  }
}

function closeForSubmission() {
  if (exam.value?.status !== 'running') return
  remaining.value = 0
  sheetOpen.value = false
  cancelSave()
  void submitNow(true)
  exam.value.status = 'closing'
}

const runResults = reactive<Record<string, any>>({})
const runInputs = reactive<Record<string, string>>({})
async function runCode(q: any) {
  if (!canEdit.value || runResults[q.id]?.running) return
  runResults[q.id] = { running: true }
  const pending = runResults[q.id]
  try {
    const payload: any = { session_id: exam.value.session_id, question_id: q.id, input: runInputs[q.id] || '' }
    if (q.type === 'program') payload.code = answers[q.id]?.code || ''
    else payload.blanks = (answers[q.id]?.blanks || []).map((x: any) => String(x ?? ''))
    const res = await api<any>('POST', '/api/student/run-code', payload)
    if (runResults[q.id] === pending) runResults[q.id] = { running: false, ...res }
  } catch (e: any) {
    if (runResults[q.id] !== pending) return
    if (e instanceof ApiError && (e.code === 40100 || e.code === 40101)) {
      runResults[q.id] = { running: false }
      onKicked(e.message)
      return
    }
    runResults[q.id] = {
      running: false, status: 'error', exit_code: -1, duration_ms: 0,
      stdout: '', stderr: e.message || '试运行失败',
    }
  }
}

function showFiveMinReminder() {
  fb.dialog.warning({
    title: '最后 5 分钟提醒',
    content: () =>
      h('div', { style: 'line-height: 1.8' }, [
        h('div', { style: 'font-weight: 700; color: #b45309; margin-bottom: 4px' }, '距离考试结束还有 5 分钟'),
        h('div', null, '请尽快检查答题情况，确认无误后点击「提交试卷」。到时将自动提交教师机已保存的答案。'),
      ]),
    positiveText: '知道了',
    closable: true,
    maskClosable: true,
  })
}

function tick() {
  if (!exam.value || kicked.value) return
  if (exam.value.status === 'ready') {
    const sec = Math.max(0, Math.ceil((startDeadlineMono - monoNow()) / 1000))
    startRemaining.value = sec
    if (sec <= 0) {
      const now = Date.now()
      if (now - lastReadyReloadAt >= 1000) {
        lastReadyReloadAt = now
        loadExam(true).catch(() => {})
      }
    }
    return
  }
  if (exam.value.status !== 'running') return
  const sec = Math.max(0, Math.ceil((deadlineMono - monoNow()) / 1000))
  if (remaining.value > 30 && sec <= 30 && saveStatus.value === 'saving') scheduleSave(true)
  remaining.value = sec
  if (sec <= 0) {
    closeForSubmission()
    return
  }
  if (sec <= 300 && sec > 0 && !remindedFiveMin.value && !exam.value.submitted) {
    remindedFiveMin.value = true
    showFiveMinReminder()
  }
}

async function poll() {
  if (pollBusy || kicked.value || !exam.value) return
  const epoch = loginEpoch
  const previous = exam.value
  pollBusy = true
  try {
    const sentAt = monoNow()
    const st = await api<any>('GET', '/api/student/status')
    if (epoch !== loginEpoch || exam.value !== previous) return
    const changed = st.session_id !== previous.session_id
    if (previous.status === 'running' && (changed || st.exam_status === 'closing')) {
      closeForSubmission()
    }
    if (changed || previous.status !== st.exam_status ||
        (st.submitted && !previous.submitted) ||
        (st.exam_status === 'running' && st.paper_version && st.paper_version !== previous.paper_version)) {
      await loadExam(true)
    } else if (st.exam_status === 'running' && typeof st.remaining_seconds === 'number') {
      syncDeadline(st, sentAt)
    } else if (st.exam_status === 'ready') {
      anchorStartCountdown(previous.start_at, st.server_time)
    }
  } catch (e: any) {
    if (epoch === loginEpoch && e instanceof ApiError && (e.code === 40100 || e.code === 40101)) {
      onKicked(e.message)
    }
  } finally {
    pollBusy = false
  }
}


onMounted(async () => {
  if (typeof history !== 'undefined' && 'scrollRestoration' in history) {
    prevScrollRestoration = history.scrollRestoration
    history.scrollRestoration = 'manual'
  }
  window.addEventListener('scroll', onWindowScroll, { passive: true })
  window.addEventListener('pagehide', onPageHide)
  window.addEventListener('beforeunload', onPageHide)
  tickTimer = setInterval(tick, 100)
  pollTimer = setInterval(poll, 5000)
  try {
    await loadExam()
  } catch {
    exam.value = null
  }
  if (!exam.value) void loadStudents()
  booted.value = true
})

onBeforeUnmount(() => {
  leaveAccount()
  onPageHide()
  if (scrollSaveRaf) cancelAnimationFrame(scrollSaveRaf)
  restoreGen++
  window.removeEventListener('scroll', onWindowScroll)
  window.removeEventListener('pagehide', onPageHide)
  window.removeEventListener('beforeunload', onPageHide)
  if (typeof history !== 'undefined' && 'scrollRestoration' in history && prevScrollRestoration) {
    history.scrollRestoration = prevScrollRestoration
  }
  clearInterval(tickTimer)
  clearInterval(pollTimer)
  clearTimeout(saveTimer)
  topbarObserver?.disconnect()
  topbarObserver = null
  document.documentElement.style.removeProperty('--topbar-h')
  qObserver?.disconnect()
})
</script>

<style>
.s-page { min-height: 100vh; }
.center-box { text-align: center; padding: 60px 16px; color: var(--muted); }
.center-box.full { min-height: 100vh; display: flex; align-items: center; justify-content: center; }
.msg-card { max-width: 520px; margin: 60px auto; padding: 36px 24px; }
.msg-card h2 { margin: 0 0 8px; color: var(--text); }
.start-countdown { margin: 22px auto 18px; padding: 16px 20px 18px; max-width: 340px; border-radius: 14px; background: linear-gradient(135deg, #eff6ff 0%, #e0edff 100%); border: 1px solid #bfdbfe; box-shadow: 0 6px 20px rgba(37, 99, 235, .12); }
.start-countdown .sc-label { font-size: 15px; font-weight: 600; color: #1e40af; letter-spacing: 1px; margin-bottom: 4px; }
.start-countdown .sc-value { font-family: Consolas, "Courier New", monospace; font-size: 54px; line-height: 1.15; font-weight: 800; color: var(--primary); letter-spacing: 2px; font-variant-numeric: tabular-nums; }

.login-wrap { min-height: 100vh; display: flex; flex-direction: column; align-items: center; justify-content: center; padding: 16px; }
.login-card { width: 100%; max-width: 920px; padding: 24px 30px 22px; box-shadow: 0 8px 30px rgba(15, 23, 42, .06); }
.brand { text-align: center; margin-bottom: 14px; }
.brand .logo { width: 46px; height: 46px; margin: 0 auto 8px; border-radius: 12px; background: var(--primary); color: #fff; font-weight: 800; font-size: 20px; display: flex; align-items: center; justify-content: center; }
.brand h1 { font-size: 19px; margin: 0 0 4px; line-height: 1.4; }
.brand .sub { margin: 0; color: var(--muted); font-size: 13px; }
.form-label { display: block; margin: 10px 0 5px; font-size: 14px; color: #475569; }
.name-hint { padding: 8px 0; color: var(--muted); font-size: 13px; }
.name-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(82px, 1fr)); gap: 6px; padding: 1px; }
.class-grid { grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); }
.class-label { display: flex; align-items: center; justify-content: space-between; }
.name-chip { overflow-wrap: anywhere; appearance: none; border: 1px solid var(--line); background: #fff; border-radius: 8px; padding: 7px 4px; cursor: pointer; text-align: center; color: var(--text); font-size: 14px; line-height: 1.25; font-family: inherit; transition: all .15s; }
.name-chip:hover:not(:disabled):not(.active) { border-color: var(--primary); background: #eff6ff; color: var(--primary-d); }
.name-chip.active { border-color: var(--primary); background: var(--primary); color: #fff; box-shadow: 0 0 0 2px rgba(37, 99, 235, .15); }
.name-chip:disabled { opacity: .6; cursor: not-allowed; }
.foot { margin-top: 18px; color: var(--muted); font-size: 13px; text-align: center; }

.overlay { position: fixed; inset: 0; background: rgba(15, 23, 42, .55); z-index: 100; display: flex; align-items: center; justify-content: center; padding: 20px; }
.modal-card { background: #fff; border-radius: var(--radius); padding: 28px 26px; max-width: 380px; width: 100%; text-align: center; }
.modal-card h2 { margin: 0 0 10px; }
.modal-card p { color: var(--muted); margin: 0 0 20px; }

.exam-header { position: sticky; top: 0; z-index: 20; background: #fff; border-bottom: 1px solid var(--line); }
.topbar { height: 58px; display: flex; align-items: center; justify-content: space-between; padding: 0 20px; gap: 12px; }
.paper-update { display: flex; align-items: center; gap: 10px; padding: 8px 12px; font-size: 14px; color: #92400e; background: #fffbeb; border-top: 1px solid #fde68a; }
.paper-update strong { flex: none; }
.updated-questions { display: flex; gap: 6px; overflow-x: auto; margin-right: auto; }
.updated-questions .n-button { flex: none; }
.tb-left { display: flex; align-items: center; gap: 12px; min-width: 0; }
.tb-session { font-size: 12px; padding: 2px 8px; border-radius: 999px; background: #eff6ff; color: #1d4ed8; font-weight: 600; white-space: nowrap; }
.tb-title { font-size: 16px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.tb-student { color: var(--muted); font-size: 13px; white-space: nowrap; }
.tb-right { display: flex; align-items: center; gap: 12px; white-space: nowrap; min-width: 0; }
.timer { font-family: Consolas, "Courier New", monospace; font-size: 20px; font-weight: 700; color: var(--primary); background: #eff6ff; border-radius: 8px; padding: 3px 12px; min-width: 86px; text-align: center; }
.timer.warn { color: var(--err); background: #fef2f2; }
.status-badge { font-size: 15px; font-weight: 600; padding: 4px 14px; line-height: 1.4; }

.main { max-width: 1180px; margin: 0 auto; padding: 18px 16px 24px; }
.notice { margin-bottom: 14px; }
.finish-soon { position: sticky; top: calc(var(--topbar-h, 58px) + 8px); z-index: 15; display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; margin-bottom: 14px; padding: 10px 14px; border: 1px solid #fcd34d; border-radius: 10px; background: #fffbeb; color: #92400e; box-shadow: 0 4px 12px rgba(180, 83, 9, .08); font-size: 15px; line-height: 1.6; }
.finish-soon.urgent { border-color: #fca5a5; background: #fef2f2; color: #b91c1c; }
.finish-soon strong { margin-right: 8px; }

.exam-layout { display: grid; grid-template-columns: minmax(0, 1fr) 216px; gap: 16px; align-items: start; }
.exam-content { min-width: 0; }

.answer-sheet { position: sticky; top: calc(var(--topbar-h, 58px) + 16px); padding: 14px; max-height: calc(100vh - var(--topbar-h, 58px) - 102px); overflow-y: auto; }
.sheet-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 6px; }
.sheet-head strong { font-size: 16px; }
.sheet-close { display: none; appearance: none; border: none; background: transparent; font-size: 26px; line-height: 1; color: var(--muted); cursor: pointer; padding: 0 2px; }
.sheet-progress { font-size: 14px; color: var(--muted); margin-bottom: 10px; }
.sheet-progress b { color: var(--primary); font-size: 16px; }
.sheet-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 6px; }
.sheet-group + .sheet-group { margin-top: 10px; }
.sheet-group-title { font-size: 14px; font-weight: 600; color: #475569; margin-bottom: 6px; }
.sheet-group-title span { font-weight: 400; color: var(--muted); }
.sheet-item { appearance: none; height: 40px; padding: 0; border: 1px solid var(--line); border-radius: 8px; background: #fff; color: #475569; font-size: 15px; font-weight: 600; cursor: pointer; font-family: inherit; transition: border-color .15s, background .15s, color .15s; }
.sheet-item:hover { border-color: var(--primary); color: var(--primary); }
.sheet-item.done { background: #dcfce7; border-color: #86efac; color: #166534; }
.sheet-item.current { border-color: var(--primary); box-shadow: 0 0 0 2px rgba(37, 99, 235, .22); color: var(--primary); }
.sheet-item.done.current { color: #166534; }
.scoring-note { padding: 10px 12px; background: #fffbeb; color: #92400e; border-radius: 8px; }
.sheet-item.exempt, .lg.exempt { background: #fef3c7; color: #92400e; border-color: #fcd34d; }
.sheet-legend { display: flex; flex-wrap: wrap; gap: 10px; margin-top: 12px; font-size: 13px; color: var(--muted); }
.sheet-legend span { display: inline-flex; align-items: center; gap: 4px; }
.lg { display: inline-block; width: 14px; height: 14px; border-radius: 3px; border: 1px solid var(--line); background: #fff; }
.lg.done { background: #dcfce7; border-color: #86efac; }

.sheet-mask { display: none; }
.sheet-toggle { display: none; align-items: center; border: 1px solid var(--line); background: #fff; color: var(--text); border-radius: 8px; padding: 6px 10px; cursor: pointer; font-size: 14px; white-space: nowrap; }
.sheet-toggle:hover { border-color: var(--primary); color: var(--primary); }

.q-card { padding: 18px 20px; margin-bottom: 14px; scroll-margin-top: calc(var(--topbar-h, 58px) + 18px); transition: box-shadow .15s; }
.q-card.current { box-shadow: 0 0 0 2px rgba(37, 99, 235, .16); }
.q-head { display: flex; align-items: center; gap: 8px; margin-bottom: 10px; }
.q-no { width: 26px; height: 26px; border-radius: 50%; background: var(--primary); color: #fff; font-size: 13px; font-weight: 700; display: inline-flex; align-items: center; justify-content: center; }
.q-type { font-size: 12px; padding: 2px 8px; border-radius: 999px; background: #eef2ff; color: #4338ca; }
.q-score { margin-left: auto; color: var(--muted); font-size: 13px; }
.q-stem { word-break: break-word; margin-bottom: 12px; font-size: 17px; line-height: 1.75; }
.q-stem p { margin: .4em 0; }
.q-stem img { max-width: 100%; height: auto; border-radius: 6px; border: 1px solid var(--line); }
.q-stem pre { background: #f8fafc; padding: 10px 12px; border-radius: 8px; overflow-x: auto; font-family: Consolas, "Courier New", monospace; font-size: 18px; line-height: 1.7; }
.q-stem pre code { font-family: inherit; font-size: inherit; background: none; padding: 0; color: inherit; white-space: inherit; }
.q-stem .tok-kw, .code-template .tok-kw { color: #7c3aed; }
.q-stem .tok-str, .code-template .tok-str { color: #15803d; }
.q-stem .tok-com, .code-template .tok-com { color: #64748b; font-style: italic; }
.q-stem .tok-num, .code-template .tok-num { color: #b91c1c; }
.q-stem .tok-def, .code-template .tok-def { color: #b45309; font-weight: 600; }
.q-stem .tok-fn, .code-template .tok-fn { color: #1d4ed8; }
.q-stem .tok-bi, .code-template .tok-bi { color: #0f766e; }
.q-stem .tok-op, .code-template .tok-op { color: #475569; }
.q-stem table { width: auto; }

.opts { display: flex; flex-direction: column; gap: 8px; }
.opts.row { flex-direction: row; flex-wrap: wrap; }
.opt { display: flex; align-items: flex-start; gap: 10px; padding: 11px 12px; border: 1px solid var(--line); border-radius: 10px; cursor: pointer; background: #fff; font-size: 16px; line-height: 1.6; transition: border-color .15s, background .15s; }
.opts.row .opt { flex: 1; min-width: 140px; }
.opt:hover { border-color: #bfdbfe; background: #f8fbff; }
.opt.active { border-color: var(--primary); background: #eff6ff; }
.opt .n-radio, .opt .n-checkbox { margin-top: 4px; flex: none; align-self: flex-start; }
.opt-key { font-weight: 700; color: var(--primary); flex: none; }
.opt-text { word-break: break-word; }

.blanks { display: flex; flex-direction: column; gap: 10px; }
.blank-row { display: flex; align-items: center; gap: 10px; }
.blank-label { flex: none; font-size: 13px; color: var(--muted); width: 52px; }

.code-template { padding: 12px 14px; background: #f8fafc; border: 1px solid var(--line); border-radius: 8px; font-family: Consolas, "Courier New", monospace; font-size: 19px; line-height: 1.85; white-space: pre-wrap; word-break: break-word; overflow-x: auto; }
.blank-input { font-family: inherit; font-size: 19px; padding: 1px 6px; border: 1px solid #93c5fd; border-radius: 4px; background: #fff; color: #1d4ed8; outline: none; min-width: 4ch; vertical-align: baseline; box-sizing: content-box; }
.blank-input:focus { border-color: var(--primary); box-shadow: 0 0 0 2px rgba(37, 99, 235, .15); }
.blank-input.filled { background: #eff6ff; }
.blank-input::placeholder { color: #94a3b8; font-size: 14px; }
.blank-tip { margin: 8px 0 0; font-size: 12px; color: var(--muted); }

.program .prog-bar { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 6px; font-size: 13px; color: #475569; flex-wrap: wrap; }
.program .hint { color: var(--muted); font-size: 12px; }
.run-input { margin-top: 10px; }
.run-input .muted { font-size: 12px; margin-bottom: 4px; }
.run-bar { display: flex; align-items: center; gap: 10px; margin-top: 10px; flex-wrap: wrap; }
.run-bar .hint { color: var(--muted); font-size: 12px; }
.run-result { margin-top: 10px; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; background: #fbfdff; font-size: 14px; }
.run-head { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; margin-bottom: 4px; }
.run-status { font-weight: 700; font-size: 14px; }
.run-status.ok { color: var(--ok); }
.run-status.warn { color: #b45309; }
.run-status.err { color: var(--err); }
.run-block { margin-top: 6px; }
.run-block .muted { font-size: 12px; margin-bottom: 2px; }
.run-block pre { margin: 0; padding: 8px 10px; background: #f1f5f9; border-radius: 6px; font-family: Consolas, "Courier New", monospace; font-size: 15px; line-height: 1.55; white-space: pre-wrap; word-break: break-word; max-height: 240px; overflow: auto; }
.run-block pre.err { background: #fef2f2; color: #b91c1c; }

.save-status { font-size: 13px; color: var(--muted); white-space: nowrap; }
.save-status.error { color: var(--err); }
.save-status.saved { color: var(--ok); }

/* 窄屏适配 */
@media (max-width: 768px) {
  .topbar { height: auto; min-height: 52px; flex-wrap: wrap; padding: 8px 12px; gap: 6px 10px; }
  .tb-left { flex: 1 1 100%; flex-wrap: wrap; gap: 2px 10px; }
  .tb-title { white-space: normal; font-size: 15px; line-height: 1.35; }
  .tb-student { font-size: 12px; }
  .tb-right { flex: 1 1 100%; justify-content: flex-end; flex-wrap: wrap; gap: 8px; }
  .timer { font-size: 18px; min-width: 72px; padding: 2px 8px; }
  .status-badge { font-size: 14px; padding: 3px 12px; }
  .main { padding: 12px 10px 20px; }
  .q-card { padding: 14px 12px; border-radius: 10px; }
  .q-head { flex-wrap: wrap; }
  .q-stem { font-size: 16px; }
  .q-stem table { display: block; overflow-x: auto; max-width: 100%; }
  .q-stem pre { max-width: 100%; }
  .opts.row .opt { min-width: 0; flex: 1 1 100%; }
  .opt { padding: 9px 10px; }
  .code-template { padding: 10px; font-size: 17px; line-height: 1.75; }
  .q-stem pre { font-size: 17px; }
  .blank-row { flex-direction: column; align-items: stretch; gap: 4px; }
  .blank-label { width: auto; }
  .login-wrap { padding: 14px; }
  .login-card { padding: 24px 18px 20px; }
  .brand h1 { font-size: 18px; }
  .msg-card { margin: 28px auto; padding: 24px 16px; }
  .center-box { padding: 40px 16px; }
  .save-status { font-size: 12px; min-width: 0; }
  .finish-soon { font-size: 14px; padding: 8px 10px; gap: 8px; }
  .sheet-toggle { padding: 5px 8px; font-size: 13px; }
}

@media (max-width: 1024px) {
  .exam-layout { grid-template-columns: 1fr; }
  .answer-sheet {
    display: none;
    position: fixed;
    top: 0;
    right: 0;
    bottom: 0;
    width: min(250px, 86vw);
    max-height: none;
    border-radius: 0;
    border-top: none;
    border-bottom: none;
    border-right: none;
    z-index: 60;
    box-shadow: -4px 0 24px rgba(15, 23, 42, .14);
    padding: 16px;
  }
  .answer-sheet.open { display: block; }
  .sheet-close { display: inline-flex; }
  .sheet-mask { display: block; position: fixed; inset: 0; background: rgba(15, 23, 42, .45); z-index: 55; }
  .sheet-toggle { display: inline-flex; }
}

@media (max-width: 380px) {
  .tb-right { gap: 6px; }
  .timer { font-size: 16px; min-width: 64px; }
  .q-card { padding: 12px 10px; }
}
</style>

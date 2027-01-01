<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <div class="toolbar">
        <n-select :value="examId" :options="examOptions" style="width: 300px" @update:value="onExamChange" />
        <n-select :value="sessionId" :options="sessionOptions" style="width: 180px" @update:value="onSessionChange" />
        <n-select :value="statusFilter" :options="statusOptions" style="width: 170px" @update:value="onStatusFilterChange" />
        <n-input v-model:value="q" placeholder="搜索准考证号 / 姓名" clearable style="width: 200px" @keyup.enter="onSearchEnter" />
        <span class="grow"></span>
        <n-button size="small" @click="exportFile('csv')">导出成绩 CSV</n-button>
        <n-button size="small" @click="exportFile('json')">导出 JSON</n-button>
      </div>

      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th style="width: 56px">序号</th><th>准考证号</th><th>姓名</th><th>班级</th><th>场次</th><th>状态</th><th>阅卷状态</th><th>总分</th><th>客观题</th><th>程序题</th><th>提交时间</th><th>上报</th><th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(s, idx) in list" :key="(s.id || 0) + '_' + s.exam_no">
              <td class="muted">{{ idx + 1 }}</td>
              <td class="mono">{{ s.exam_no }}</td>
              <td>{{ s.name || '-' }}</td>
              <td>{{ s.class_name || '-' }}</td>
              <td>{{ s.session_name || '-' }}</td>
              <td>
                <span class="badge" :class="studentStatusClass(s.status)">{{ studentStatusText(s.status) }}</span>
              </td>
              <td><span class="badge" :class="gradeClass(s.grading_status)">{{ gradeLabel(s.grading_status) }}</span></td>
              <td><strong>{{ scoreText(s.total_score) }}</strong></td>
              <td>{{ scoreText(s.objective_score) }}</td>
              <td>{{ scoreText(s.program_score) }}</td>
              <td class="muted" style="font-size: 12px">{{ fmtDateTime(s.submitted_at) }}</td>
              <td>
                <template v-if="s.status === 'submitted'">
                  <span v-if="s.synced" class="badge ok">已上报</span>
                  <span v-else class="badge" :title="s.sync_error || ''">未上报</span>
                </template>
                <span v-else class="muted">-</span>
              </td>
              <td>
                <n-button v-if="s.id && s.status !== 'unsubmitted' && s.status !== undefined" size="small" type="primary" @click="openDetail(s)">
                  {{ s.status === 'submitted' ? '查看 / 阅卷' : '查看' }}
                </n-button>
                <span v-else class="muted">-</span>
              </td>
            </tr>
            <tr v-if="list.length === 0"><td colspan="13" class="empty">{{ emptyText }}</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- 详情抽屉 -->
    <div v-if="selected" class="drawer-mask" @click.self="closeDetail">
      <div class="drawer">
        <div class="drawer-head">
          <div>
            <h3 style="margin: 0 0 4px">{{ selected.name || selected.exam_no }} <span class="muted mono" style="font-size: 14px">{{ selected.exam_no }}</span></h3>
            <div class="muted" style="font-size: 13px">
              {{ selected.exam_title }}<template v-if="selected.session_name">（{{ selected.session_name }}）</template>｜{{ selected.class_name || '无班级' }}｜提交时间 {{ fmtDateTime(selected.submitted_at) }}
            </div>
            <div class="row" style="margin-top: 8px">
              <span class="badge info">总分 {{ scoreText(selected.total_score) }}</span>
              <span class="badge">客观题 {{ scoreText(selected.objective_score) }}</span>
              <span class="badge">程序题 {{ scoreText(selected.program_score) }}</span>
              <span class="badge" :class="gradeClass(selected.grading_status)">{{ gradeLabel(selected.grading_status) }}</span>
              <span v-if="selected.synced" class="badge ok">已上报</span>
              <span v-else class="badge" :title="selected.sync_error || ''">未上报</span>
            </div>
          </div>
          <n-button @click="closeDetail">关闭</n-button>
        </div>

        <div class="muted" style="font-size: 12px; margin-bottom: 12px">
          IP：{{ selected.ip || '-' }}｜幂等键：<span class="mono">{{ selected.client_uuid }}</span>
        </div>
        <n-alert v-if="selected.answers_hidden" type="info" :bordered="false" style="margin-bottom: 12px">
          该试卷来自数据中心，正确答案不在本机显示；客观题由考后从数据中心获取的答案自动判分。
        </n-alert>

        <div class="q-toolbar">
          <span class="muted" style="font-size: 13px">共 {{ (selected.paper?.questions || []).length }} 题，点击题目可展开查看详情与阅卷</span>
          <span style="flex: 1"></span>
          <n-button size="tiny" @click="expandAllQuestions">展开全部</n-button>
          <n-button size="tiny" @click="collapseAllQuestions">收起全部</n-button>
        </div>
        <div v-for="(q, qi) in selected.paper?.questions || []" :key="q.id" class="q-review card" :class="{ open: expandedQ.has(q.id) }">
          <button type="button" class="q-review-head" :aria-expanded="expandedQ.has(q.id)" @click="toggleQuestion(q.id)">
            <span class="q-chevron">{{ expandedQ.has(q.id) ? '▾' : '▸' }}</span>
            <span class="q-no-sm">{{ qi + 1 }}</span>
            <span class="tag">{{ typeLabel(q.type) }}</span>
            <span v-if="stemBrief(q.stem)" class="q-stem-brief" :title="stemBrief(q.stem)">{{ stemBrief(q.stem) }}</span>
            <span class="muted" style="white-space: nowrap">{{ q.score }} 分</span>
            <span style="flex: 1"></span>
            <template v-if="q.type !== 'program'">
              <span v-if="scoreOf(q.id) && objVerdictText(q)" class="verdict" :class="objVerdictClass(q)">{{ objVerdictText(q) }}</span>
              <span v-if="scoreOf(q.id) && objState(q) === 'partial'" class="muted" style="font-size: 13px">得分 {{ scoreOf(q.id).score }} 分</span>
              <span v-if="scoreOf(q.id) && !objVerdictText(q)" class="badge" :class="scoreBadge(scoreOf(q.id))">{{ scoreStatusLabel(scoreOf(q.id)) }}</span>
            </template>
            <template v-else-if="scoreOf(q.id)">
              <span class="badge" :class="scoreBadge(scoreOf(q.id))">{{ scoreStatusLabel(scoreOf(q.id)) }}</span>
              <strong style="font-size: 16px">{{ scoreOf(q.id).score === null || scoreOf(q.id).score === undefined ? '—' : scoreOf(q.id).score }} / {{ scoreOf(q.id).max_score }}</strong>
            </template>
          </button>
          <div v-if="expandedQ.has(q.id)" class="q-review-body">
          <div class="qstem-view" v-html="highlightStemHtml(q.stem)"></div>

          <!-- 客观题作答 -->
          <template v-if="q.type !== 'program'">
            <div class="answer-box" :class="selected.answers_hidden ? '' : objClass(q)">
              <div class="answer-line">
                <span class="muted">学生作答：</span>
                <template v-if="q.type === 'blank'">
                  <span v-for="(b, bi) in q.blanks || []" :key="bi" class="blank-verdict" :class="selected.answers_hidden ? '' : (blankOk(b, rawBlank(q.id, bi)) ? 'ok' : 'err')">
                    第{{ bi + 1 }}空：{{ rawBlank(q.id, bi) || '（空）' }} <template v-if="!selected.answers_hidden">{{ blankOk(b, rawBlank(q.id, bi)) ? '✓' : '✗' }}</template>
                  </span>
                </template>
                <strong v-else :class="selected.answers_hidden ? '' : objVerdictClass(q)">{{ answerDisplay(q, selected.answers?.[q.id]) }}</strong>
                <span v-if="!selected.answers_hidden && objVerdictText(q)" class="verdict" :class="objVerdictClass(q)">{{ objVerdictText(q) }}</span>
              </div>
              <div v-if="!selected.answers_hidden && (q.type === 'single' || q.type === 'multiple')" class="muted" style="font-size: 13px; margin-top: 4px">
                正确答案：<strong style="color: #15803d">{{ Array.isArray(q.answer) ? q.answer.join('、') : '' }}</strong>
                <span v-if="q.type === 'multiple' && selected.paper.multiple_partial">（少选得一半分）</span>
              </div>
              <div v-else-if="!selected.answers_hidden && q.type === 'judge'" class="muted" style="font-size: 13px; margin-top: 4px">正确答案：<strong style="color: #15803d">{{ q.answer ? '正确' : '错误' }}</strong></div>
              <div v-else-if="!selected.answers_hidden && q.type === 'blank'" class="muted" style="font-size: 13px; margin-top: 4px; word-break: break-word">
                <div v-if="q.code_template" class="mono code-template-review">
                  <span class="muted">题目代码与作答：</span><template v-for="(seg, si) in codeSegments(q)" :key="si"><span v-if="'text' in seg" v-html="highlightPython(seg.text)"></span><span v-else class="blank-fill" :class="blankOk(q.blanks[seg.blank], rawBlank(q.id, seg.blank)) ? 'ok' : 'err'">{{ rawBlank(q.id, seg.blank) || '（空）' }}</span></template>
                </div>
                可接受答案：<span v-for="(b, bi) in q.blanks || []" :key="bi" style="margin-right: 10px; color: #15803d">第{{ bi + 1 }}空 {{ (b.accept || []).join(' / ') }}</span>
                <div v-if="scoreOf(q.id) && scoreOf(q.id).source === 'run_ok'" style="color: #15803d; margin-top: 4px">{{ scoreOf(q.id).comment || '运行输出与参考答案一致' }}，按运行结果判对</div>
              </div>
            </div>
          </template>

          <!-- 程序题 -->
          <template v-else>
            <div class="muted" style="margin: 10px 0 4px">学生代码：</div>
            <pre class="code-block" v-if="programCode(q.id)"><code v-html="highlightPython(programCode(q.id))"></code></pre>
            <div v-else class="alert warn">未作答（代码为空）</div>

            <details v-if="q.test_cases && q.test_cases.length" class="muted" style="font-size: 12px; margin-top: 6px">
              <summary style="cursor: pointer">测试用例（{{ q.test_cases.length }} 个）</summary>
              <div v-for="(tc, ti) in q.test_cases" :key="ti" style="margin-top: 6px">
                <div>用例 {{ ti + 1 }} 输入：</div>
                <pre class="out-block">{{ tc.input || '（空）' }}</pre>
                <div style="margin-top: 4px">期望输出：</div>
                <pre class="out-block">{{ tc.output || '（空）' }}</pre>
              </div>
            </details>
            <div v-if="!selected.answers_hidden && q.reference" class="muted" style="font-size: 13px; margin-top: 6px; white-space: pre-wrap">参考答案 / 评分要点：{{ q.reference }}</div>

            <!-- 运行结果 -->
            <template v-if="runOf(q.id)">
              <div class="row" style="margin-top: 10px">
                <span class="muted">运行结果：</span>
                <span class="badge" :class="runOf(q.id).run_status === 'success' ? 'ok' : 'err'">{{ runStatusLabel(runOf(q.id).run_status) }}</span>
                <span class="muted" style="font-size: 12px">退出码 {{ runOf(q.id).exit_code }}｜耗时 {{ runOf(q.id).duration_ms }} ms</span>
              </div>
              <template v-if="runOf(q.id).stdout">
                <div class="muted" style="font-size: 12px; margin-top: 6px">stdout：</div>
                <pre class="out-block">{{ runOf(q.id).stdout }}</pre>
              </template>
              <template v-if="runOf(q.id).stderr">
                <div class="muted" style="font-size: 12px; margin-top: 6px">stderr：</div>
                <pre class="out-block" style="color: #b91c1c">{{ runOf(q.id).stderr }}</pre>
              </template>
            </template>
            <div v-else-if="scoreOf(q.id) && scoreOf(q.id).status === 'pending_run'" class="alert info" style="margin-top: 10px">排队运行中，稍后自动刷新…</div>

            <div v-if="scoreOf(q.id) && scoreOf(q.id).comment && scoreOf(q.id).source !== 'ai'" class="alert info" style="margin-top: 10px">{{ scoreOf(q.id).comment }}</div>

            <!-- AI 信息 -->
            <div v-if="scoreOf(q.id) && scoreOf(q.id).ai_error" class="alert error" style="margin-top: 10px">AI 阅卷失败：{{ scoreOf(q.id).ai_error }}（已转人工阅卷）</div>
            <div v-if="scoreOf(q.id) && scoreOf(q.id).status === 'ai_pending'" class="alert info" style="margin-top: 10px">AI 正在阅卷，稍后自动刷新…</div>
            <div v-if="scoreOf(q.id) && scoreOf(q.id).source === 'ai' && scoreOf(q.id).comment" class="alert ok" style="margin-top: 10px">
              AI 评语：{{ scoreOf(q.id).comment }} <span class="muted" style="font-size: 12px">（模型 {{ scoreOf(q.id).model }}）</span>
            </div>
            <div v-if="scoreOf(q.id) && scoreOf(q.id).status === 'ai_suggested'" class="row" style="margin-top: 10px">
              <n-button size="small" type="primary" :disabled="grading === q.id" @click="adoptAI(q.id)">采纳 AI 评分（{{ scoreOf(q.id).score }} 分）</n-button>
            </div>

            <!-- 人工评分 -->
            <div v-if="scoreOf(q.id) && ['pending_grade', 'ai_suggested', 'graded', 'ai_pending'].includes(scoreOf(q.id).status)" class="grade-form">
              <div class="row">
                <span class="muted" style="font-size: 13px">人工评分：</span>
                <n-input-number :value="gradeInputs[q.id].score" :min="0" :max="q.score" :step="0.5" style="width: 110px" placeholder="分数" @update:value="(v: number | null) => setGradeScore(q.id, v)" />
                <span class="muted">/ {{ q.score }} 分</span>
                <n-input :value="gradeInputs[q.id].comment" placeholder="评语（可选）" style="flex: 1; min-width: 180px" @update:value="(v: string) => setGradeComment(q.id, v)" />
                <n-button size="small" type="primary" :loading="grading === q.id" :disabled="grading === q.id || scoreOf(q.id).status === 'ai_pending'" @click="submitGrade(q, q.id)">
                  {{ grading === q.id ? '保存中…' : '保存评分' }}
                </n-button>
              </div>
              <div v-if="scoreOf(q.id).status === 'graded' && scoreOf(q.id).source === 'human' && scoreOf(q.id).comment" class="muted" style="font-size: 12px; margin-top: 4px">人工评语：{{ scoreOf(q.id).comment }}</div>
            </div>
          </template>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { adminApi, fmtDateTime } from '../shared/api'
import { scoreText } from '../shared/csv'
import { highlightPython, highlightStemHtml } from '../shared/highlight'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()
const route = useRoute()
const router = useRouter()

const props = defineProps<{ initialExamId?: string }>()

const exams = ref<any[]>([])
const examOptions = computed(() => [
  { label: '全部考试', value: '' },
  ...exams.value.map((e) => ({ label: `${e.title}（${statusLabel(e.status)}）`, value: e.id })),
])
const sessions = ref<any[]>([])
const sessionId = ref('')
const sessionOptions = computed(() => {
  const opts = [{ label: '全部场次', value: '' }]
  const list = examId.value ? sessions.value.filter((s) => s.exam_id === examId.value) : sessions.value
  for (const s of list) {
    const name = s.name || s.id
    opts.push({
      label: examId.value ? name : `${s.exam_title || ''} · ${name}`,
      value: s.id,
    })
  }
  return opts
})
const statusOptions = [
  { label: '全部考生', value: 'all' },
  { label: '全部已提交', value: '' },
  { label: '待运行 / 待阅卷', value: 'pending' },
  { label: '已完成阅卷', value: 'graded' },
  { label: '未提交学生', value: 'unsubmitted' },
]
const examId = ref(props.initialExamId || '')
const statusFilter = ref('all')
const q = ref('')
const list = ref<any[]>([])
const emptyText = computed(() => {
  if (!examId.value && (statusFilter.value === 'all' || statusFilter.value === 'unsubmitted')) return '请选择考试'
  if (statusFilter.value === 'all') return '所选考试暂无考生名单'
  if (!statusFilter.value) return '暂无已提交记录，可在状态下拉选择“全部考生”或“未提交学生”'
  if (statusFilter.value === 'unsubmitted') return '所选考试暂无未提交学生'
  return '暂无符合条件的记录'
})
const error = ref('')
const selected = ref<any>(null)
const grading = ref('')
const gradeInputs = reactive<Record<string, { score: any; comment: string }>>({})
const dirty = reactive(new Set<string>())
const expandedQ = reactive(new Set<string>())

function toggleQuestion(qid: string) {
  if (expandedQ.has(qid)) expandedQ.delete(qid)
  else expandedQ.add(qid)
}
function expandAllQuestions() {
  for (const q of selected.value?.paper?.questions || []) expandedQ.add(q.id)
}
function collapseAllQuestions() {
  expandedQ.clear()
}
let listTimer: any = null
let detailTimer: any = null

function stemBrief(html: string): string {
  const text = String(html || '')
    .replace(/<[^>]*>/g, ' ')
    .replace(/&nbsp;/g, ' ')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&amp;/g, '&')
    .replace(/\s+/g, ' ')
    .trim()
  return text.length > 60 ? text.slice(0, 60) + '…' : text
}
function typeLabel(t: string) {
  const m: Record<string, string> = { single: '单选题', multiple: '多选题', judge: '判断题', blank: '代码填空题', program: '程序题' }
  return m[t] || t
}
function statusLabel(s: string) {
  const m: Record<string, string> = { draft: '草稿', ready: '待开考', running: '进行中', ended: '已结束' }
  return m[s] || s
}
function studentStatusText(s: string) {
  const m: Record<string, string> = { submitted: '已提交', draft: '作答中', draft_offline: '已退出（有草稿）', absent: '缺考', disabled: '已禁用', deleted: '已删除', online: '已登录未作答', unsubmitted: '未登录未作答' }
  return m[s] || '未提交'
}
function studentStatusClass(s: string) {
  if (s === 'submitted') return 'ok'
  if (s === 'draft') return 'warn'
  if (s === 'online' || s === 'draft_offline') return 'info'
  return ''
}
function gradeLabel(s: string) {
  const m: Record<string, string> = { none: '未提交', grading: '判分中', pending_grade: '待阅卷', graded: '已完成' }
  return m[s] || s || '-'
}
function gradeClass(s: string) {
  return s === 'graded' ? 'ok' : s === 'pending_grade' ? 'warn' : s === 'grading' ? 'info' : ''
}
function scoreStatusLabel(sc: any) {
  if (!sc) return ''
  if (sc.status === 'auto') return '自动判分'
  if (sc.status === 'pending_run') return '排队运行中'
  if (sc.status === 'run_fail') return '运行未通过'
  if (sc.status === 'pending_grade') return '待阅卷'
  if (sc.status === 'ai_pending') return 'AI 阅卷中'
  if (sc.status === 'ai_suggested') return 'AI 已评分（待确认）'
  if (sc.status === 'graded') {
    if (sc.source === 'run_ok') return '运行通过（满分）'
    if (sc.source === 'run_partial') return '部分通过'
    if (sc.source === 'run_fail') return '运行未通过'
    if (sc.source === 'ai') return '已评分（AI）'
    if (sc.source === 'human') return '已评分（人工）'
    return '已评分'
  }
  return sc.status
}
function scoreBadge(sc: any) {
  if (!sc) return ''
  if (sc.status === 'auto' || sc.status === 'graded') {
    if (sc.source === 'run_fail') return 'err'
    if (sc.source === 'run_partial') return 'warn'
    return 'ok'
  }
  if (sc.status === 'run_fail') return 'err'
  if (sc.status === 'ai_suggested') return 'info'
  return 'warn'
}
function runStatusLabel(s: string) {
  const m: Record<string, string> = { success: '运行成功', failed: '运行失败', timeout: '运行超时', error: '运行错误', wrong_answer: '输出不一致' }
  return m[s] || s
}
function scoreOf(qid: string) {
  return (selected.value?.scores || []).find((s: any) => s.question_id === qid)
}
function runOf(qid: string) {
  return (selected.value?.runs || []).find((r: any) => r.question_id === qid)
}
function answerDisplay(q: any, raw: any) {
  if (!raw) return '（未作答）'
  if (q.type === 'single') return raw.choice || '（未作答）'
  if (q.type === 'multiple') return Array.isArray(raw.choices) && raw.choices.length ? raw.choices.join('、') : '（未作答）'
  if (q.type === 'judge') return typeof raw.bool === 'boolean' ? (raw.bool ? '正确' : '错误') : '（未作答）'
  if (q.type === 'blank') {
    if (!Array.isArray(raw.blanks)) return '（未作答）'
    return raw.blanks.map((b: string, i: number) => `第${i + 1}空：${b || '（空）'}`).join('；')
  }
  return ''
}
function programCode(qid: string) {
  const a = selected.value?.answers?.[qid]
  return a && a.code ? a.code : ''
}
function rawBlank(qid: string, bi: number): string {
  const a = selected.value?.answers?.[qid]
  const arr = a && Array.isArray(a.blanks) ? a.blanks : []
  return typeof arr[bi] === 'string' ? arr[bi] : ''
}
function blankOk(b: any, v: string): boolean {
  if (!b) return false
  const trim = b.trim !== false
  const val = trim ? (v || '').trim() : (v || '')
  if (!val) return false
  for (const acc of b.accept || []) {
    const a = trim ? String(acc).trim() : String(acc)
    if (b.ignore_case ? val.toLowerCase() === a.toLowerCase() : val === a) return true
  }
  return false
}
type CodeSeg = { text: string } | { blank: number }
function codeSegments(q: any): CodeSeg[] {
  const tpl: string = q.code_template || ''
  const out: CodeSeg[] = []
  const re = /\{\{\s*(\d+)\s*\}\}/g
  const count = (q.blanks || []).length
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
function objEmpty(q: any): boolean {
  const raw = selected.value?.answers?.[q.id]
  if (!raw) return true
  if (q.type === 'single') return !raw.choice
  if (q.type === 'multiple') return !Array.isArray(raw.choices) || raw.choices.length === 0
  if (q.type === 'judge') return typeof raw.bool !== 'boolean'
  if (q.type === 'blank') return !Array.isArray(raw.blanks) || raw.blanks.every((x: string) => !(x || '').trim())
  return false
}
function objState(q: any): 'correct' | 'partial' | 'wrong' | 'empty' | '' {
  const sc = scoreOf(q.id)
  if (!sc) return ''
  if (objEmpty(q)) return 'empty'
  if (sc.score === null || sc.score === undefined) return ''
  if (sc.score >= q.score - 1e-6) return 'correct'
  if (sc.score > 0) return 'partial'
  return 'wrong'
}
function objVerdictText(q: any): string {
  const st = objState(q)
  if (st === 'correct') return '✓ 答对'
  if (st === 'partial') return '◐ 部分正确'
  if (st === 'wrong') return '✗ 答错'
  if (st === 'empty') return '未作答'
  return ''
}
function objVerdictClass(q: any): string {
  const st = objState(q)
  return st === 'correct' ? 'ok' : st === 'partial' ? 'warn' : st === 'wrong' ? 'err' : 'muted'
}
function objClass(q: any): string {
  const st = objState(q)
  return st === 'correct' ? 'ans-ok' : st === 'partial' ? 'ans-warn' : st === 'wrong' ? 'ans-err' : ''
}

async function loadExams() {
  try {
    const [es, info, ss] = await Promise.all([
      adminApi<any[]>('GET', '/api/admin/exams'),
      adminApi<any>('GET', '/api/admin/info'),
      adminApi<any[]>('GET', '/api/admin/sessions').catch(() => []),
    ])
    exams.value = es
    sessions.value = Array.isArray(ss) ? ss : []
    if (!examId.value) {
      examId.value = info.current_exam?.id || es[0]?.id || ''
    }
  } catch (e) {
    /* ignore */
  }
}

let listSeq = 0
let qTimer: any = null
async function loadList() {
  const seq = ++listSeq
  try {
    const params = new URLSearchParams()
    if (examId.value) params.set('exam_id', examId.value)
    if (sessionId.value) params.set('session_id', sessionId.value)
    if (statusFilter.value) params.set('status', statusFilter.value)
    const kw = (q.value || '').trim()
    if (kw) params.set('q', kw)
    const data = await adminApi<any[]>('GET', '/api/admin/submissions?' + params.toString())
    if (seq !== listSeq) return
    list.value = data
    error.value = ''
  } catch (e: any) {
    if (seq !== listSeq) return
    error.value = e.message || '加载失败'
  }
}

watch(q, () => {
  clearTimeout(qTimer)
  qTimer = setTimeout(loadList, 300)
})

function onSearchEnter() {
  clearTimeout(qTimer)
  loadList()
}

function initGradeInputs(d: any) {
  for (const qq of d.paper?.questions || []) {
    if (qq.type !== 'program') continue
    if (dirty.has(qq.id)) continue
    const sc = (d.scores || []).find((s: any) => s.question_id === qq.id)
    gradeInputs[qq.id] = {
      score: sc && sc.status !== 'pending_run' && sc.score !== null && sc.score !== undefined ? sc.score : null,
      comment: sc && sc.comment ? sc.comment : '',
    }
  }
}

function applyDetail(d: any) {
  selected.value = d
  initGradeInputs(d)
  scheduleDetailRefresh()
}

function scheduleDetailRefresh() {
  clearTimeout(detailTimer)
  const scores = selected.value?.scores || []
  const pending = scores.some((s: any) => s.status === 'pending_run' || s.status === 'ai_pending')
  if (pending && selected.value) {
    detailTimer = setTimeout(async () => {
      if (!selected.value) return
      try {
        const d = await adminApi<any>('GET', `/api/admin/submissions/${selected.value.id}`)
        if (selected.value && selected.value.id === d.id) {
          applyDetail(d)
        }
      } catch (e) {
        /* ignore */
      }
    }, 2000)
  }
}

async function openDetail(row: any) {
  if (!row.id) return
  try {
    for (const k of Object.keys(gradeInputs)) delete gradeInputs[k]
    dirty.clear()
    expandedQ.clear()
    const d = await adminApi<any>('GET', `/api/admin/submissions/${row.id}`)
    applyDetail(d)
  } catch (e: any) {
    fb.error(e.message || '加载详情失败')
  }
}

function closeDetail() {
  clearTimeout(detailTimer)
  selected.value = null
  expandedQ.clear()
  loadList()
}

function setGradeScore(qid: string, v: number | null) {
  gradeInputs[qid].score = v
  dirty.add(qid)
}

function setGradeComment(qid: string, v: string) {
  gradeInputs[qid].comment = v
  dirty.add(qid)
}

async function submitGrade(qq: any, qid: string) {
  const input = gradeInputs[qid]
  if (!input || input.score === '' || input.score === null) {
    fb.warn('请输入分数')
    return
  }
  const score = Number(input.score)
  if (isNaN(score) || score < 0 || score > qq.score) {
    fb.warn(`分数必须在 0 到 ${qq.score} 之间`)
    return
  }
  grading.value = qid
  try {
    const d = await adminApi<any>('POST', `/api/admin/submissions/${selected.value.id}/grade`, { question_id: qid, score, comment: input.comment || '' })
    dirty.delete(qid)
    applyDetail(d)
  } catch (e: any) {
    fb.error(e.message || '保存评分失败')
  } finally {
    grading.value = ''
  }
}

async function adoptAI(qid: string) {
  grading.value = qid
  try {
    const d = await adminApi<any>('POST', `/api/admin/submissions/${selected.value.id}/adopt-ai`, { question_id: qid })
    dirty.delete(qid)
    applyDetail(d)
  } catch (e: any) {
    fb.error(e.message || '采纳失败')
  } finally {
    grading.value = ''
  }
}

function onStatusFilterChange(val: string) {
  statusFilter.value = val || ''
  loadList()
}

function onSessionChange(val: string) {
  sessionId.value = val || ''
  loadList()
}

function onExamChange(val: string) {
  examId.value = val
  sessionId.value = ''
  const q = { ...route.query }
  if (val) q.exam_id = val
  else delete q.exam_id
  router.replace({ query: q })
  loadList()
}

watch(
  () => props.initialExamId,
  (v) => {
    const next = v || ''
    if (next !== examId.value) {
      examId.value = next
      sessionId.value = ''
      loadList()
    }
  },
)

function exportFile(kind: string) {
  const params = new URLSearchParams()
  if (examId.value) params.set('exam_id', examId.value)
  const url = `/api/admin/export/submissions.${kind}?` + params.toString()
  window.location.href = url
}

onMounted(async () => {
  await loadExams()
  await loadList()
  listTimer = setInterval(() => {
    if (!selected.value) loadList()
  }, 5000)
})

onBeforeUnmount(() => {
  clearInterval(listTimer)
  clearTimeout(detailTimer)
  clearTimeout(qTimer)
})
</script>

<style scoped>
.q-toolbar { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-bottom: 10px; }
.q-review { padding: 0; margin-bottom: 10px; overflow: hidden; }
.q-review-head { appearance: none; width: 100%; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; padding: 12px 14px; border: none; background: transparent; font-family: inherit; font-size: 14px; color: var(--text); text-align: left; cursor: pointer; }
.q-review-head:hover { background: #f8fafc; }
.q-review.open .q-review-head { background: #f8fafc; }
.q-chevron { width: 14px; color: var(--muted); font-size: 14px; flex: none; }
.q-stem-brief { min-width: 0; max-width: 50%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: #475569; font-size: 13px; }
.q-review-body { padding: 12px 16px 14px; border-top: 1px solid var(--line); }
.q-no-sm { width: 22px; height: 22px; border-radius: 50%; background: var(--primary); color: #fff; font-size: 12px; font-weight: 700; display: inline-flex; align-items: center; justify-content: center; flex: none; }
.answer-box { background: #f8fafc; border: 1px solid var(--line); border-radius: 8px; padding: 10px 12px; margin-top: 10px; }
.answer-box.ans-ok { background: #f0fdf4; border-color: #86efac; }
.answer-box.ans-warn { background: #fffbeb; border-color: #fcd34d; }
.answer-box.ans-err { background: #fef2f2; border-color: #fca5a5; }
.answer-line { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.verdict { font-size: 12px; font-weight: 700; padding: 1px 8px; border-radius: 999px; white-space: nowrap; }
.verdict.ok { color: #15803d; background: #dcfce7; }
.verdict.warn { color: #b45309; background: #fef3c7; }
.verdict.err { color: #b91c1c; background: #fee2e2; }
.verdict.muted { color: #6b7280; background: #e5e7eb; }
.answer-line strong.ok { color: #15803d; }
.answer-line strong.warn { color: #b45309; }
.answer-line strong.err { color: #b91c1c; }
.blank-verdict { display: inline-block; margin-right: 10px; padding: 1px 6px; border-radius: 6px; font-weight: 600; }
.blank-verdict.ok { color: #15803d; background: #dcfce7; }
.blank-verdict.err { color: #b91c1c; background: #fee2e2; }
.code-template-review { white-space: pre-wrap; margin-bottom: 6px; line-height: 1.9; font-size: 16px; }
.blank-fill { display: inline-block; padding: 0 3px; margin: 0; border-radius: 4px; font-weight: 700; font-size: 16px; line-height: 1.5; vertical-align: baseline; }
.blank-fill.ok { color: #15803d; background: #dcfce7; border: 1px solid #86efac; }
.blank-fill.err { color: #b91c1c; background: #fee2e2; border: 1px solid #fca5a5; }
.grade-form { background: #fffbeb; border: 1px solid #fde68a; border-radius: 8px; padding: 10px 12px; margin-top: 10px; }
</style>

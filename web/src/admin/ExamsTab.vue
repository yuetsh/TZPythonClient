<template>
  <div>
    <!-- 试卷列表 -->
    <template v-if="!editing">
      <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>
      <div class="panel">
        <div class="panel-title-row">
          <h3>试卷与考试</h3>
          <div class="actions">
            <n-button @click="load">刷新</n-button>
            <n-button :disabled="importing" @click="triggerImport">{{ importing ? '导入中…' : '导入试卷' }}</n-button>
            <input ref="fileInput" type="file" accept=".json,application/json" style="display: none" @change="onImportFile" />
            <n-button type="primary" @click="newExam">新建试卷</n-button>
          </div>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>标题</th><th>状态</th><th>时长</th><th>考试时间</th><th>题数</th><th>总分</th><th>机房</th><th>提交</th><th>更新时间</th><th style="width: 300px">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="e in exams" :key="e.id">
                <td><strong>{{ e.title }}</strong><div class="muted mono" style="font-size: 12px">{{ e.id }}</div></td>
                <td><n-tag size="small" :type="statusType(e.status)" :bordered="false" round>{{ statusLabel(e.status) }}</n-tag></td>
                <td>{{ e.duration_min }} 分钟</td>
                <td style="font-size: 12px">
                  <template v-if="e.start_at || e.end_at">
                    <div>{{ fmtShort(e.start_at) }}</div>
                    <div class="muted">至 {{ fmtShort(e.end_at) }}</div>
                  </template>
                  <span v-else class="muted">—</span>
                </td>
                <td>{{ e.question_count }}</td>
                <td>{{ e.total_score }}</td>
                <td>{{ e.room_name || '不限' }}</td>
                <td>{{ e.submitted_count }} / {{ e.submission_count }}</td>
                <td class="muted" style="font-size: 12px">{{ fmtDateTime(e.updated_at) }}</td>
                <td>
                  <div class="actions">
                    <n-button v-if="e.status !== 'running' && e.status !== 'ended'" size="small" @click="openEdit(e.id)">编辑</n-button>
                    <n-button v-if="e.status !== 'running' && e.status !== 'ended'" size="small" type="primary" @click="startExam(e)">开考</n-button>
                    <n-button v-if="e.status === 'running'" size="small" @click="extendExam(e)">延时</n-button>
                    <n-button v-if="e.status === 'running'" size="small" type="error" secondary @click="endExam(e)">结束</n-button>
                    <n-button v-if="e.status === 'ended' || e.submitted_count > 0" size="small" @click="emit('goto-grading', e.id)">阅卷 / 成绩</n-button>
                    <n-button v-if="e.status !== 'running' && e.submission_count === 0" size="small" type="error" secondary @click="deleteExam(e)">删除</n-button>
                  </div>
                </td>
              </tr>
              <tr v-if="exams.length === 0"><td colspan="10" class="empty">还没有试卷，点击右上角“新建试卷”开始出题</td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <!-- 试卷编辑 -->
    <template v-else>
      <div class="panel">
        <div class="panel-title-row">
          <h3>{{ form.id ? '编辑试卷' : '新建试卷' }}</h3>
          <div class="actions">
            <n-button @click="editing = false">返回列表</n-button>
            <n-button type="primary" :disabled="saving" :loading="saving" @click="saveExam">{{ saving ? '保存中…' : '保存试卷' }}</n-button>
          </div>
        </div>
        <n-alert v-if="editError" type="error" :bordered="false" style="margin-bottom: 12px">{{ editError }}</n-alert>
        <div class="form-row">
          <label>考试标题</label>
          <div class="ctl"><n-input v-model:value="form.title" placeholder="如：2026 学年第一学期 Python 技能测试" :maxlength="120" /></div>
        </div>
        <div class="form-row">
          <label>考试时长（分钟）</label>
          <div class="ctl" style="display: flex; gap: 16px; align-items: center; flex-wrap: wrap">
            <n-input-number v-model:value="form.duration_min" :min="1" :max="600" style="width: 130px" />
            <n-checkbox v-model:checked="form.multiple_partial">多选题少选得一半分（错选 0 分）</n-checkbox>
          </div>
        </div>
        <div class="form-row">
          <label>限定机房</label>
          <div class="ctl" style="max-width: 320px">
            <n-select v-model:value="form.room_id" :options="roomOptions" />
          </div>
        </div>
      </div>

      <div v-for="(q, qi) in form.questions" :key="q._key" class="panel q-edit">
        <div class="panel-title-row">
          <div class="row">
            <strong>第 {{ qi + 1 }} 题</strong>
            <span class="tag">{{ typeLabel(q.type) }}</span>
          </div>
          <div class="actions">
            <n-button size="small" :disabled="qi === 0" @click="moveQ(qi, -1)">上移</n-button>
            <n-button size="small" :disabled="qi === form.questions.length - 1" @click="moveQ(qi, 1)">下移</n-button>
            <n-button size="small" type="error" secondary @click="removeQ(qi)">删除</n-button>
          </div>
        </div>
        <div class="form-row">
          <label>题号 / 类型 / 分值</label>
          <div class="ctl row">
            <n-input v-model:value="q.id" placeholder="题号" style="width: 110px" />
            <n-select :value="q.type" :options="typeOptions" style="width: 140px" @update:value="(v: string) => changeQType(q, v)" />
            <n-input-number v-model:value="q.score" :min="0.5" :step="0.5" style="width: 120px" />
            <span class="muted">分</span>
          </div>
        </div>
        <div class="form-row" style="align-items: flex-start">
          <label style="padding-top: 6px">题干（富文本）</label>
          <div class="ctl"><RichEditor v-model="q.stem" /></div>
        </div>

        <!-- 单选 / 多选 -->
        <template v-if="q.type === 'single' || q.type === 'multiple'">
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">选项（勾选正确答案）</label>
            <div class="ctl stack">
              <div v-for="(o, oi) in q.options" :key="oi" class="opt-row">
                <n-radio
                  v-if="q.type === 'single'"
                  :checked="Array.isArray(q.answer) && q.answer[0] === o.key"
                  @update:checked="(v: boolean) => v && (q.answer = [o.key])"
                />
                <n-checkbox
                  v-else
                  :checked="Array.isArray(q.answer) && q.answer.includes(o.key)"
                  @update:checked="(v: boolean) => toggleMultiple(q, o.key, v)"
                />
                <n-input class="opt-key" :value="o.key" size="small" style="width: 70px" placeholder="A" @update:value="(v: string) => changeOptionKey(q, oi, v)" />
                <n-input class="opt-text" v-model:value="o.text" placeholder="选项内容" />
                <n-button size="small" type="error" secondary @click="removeOption(q, oi)">删</n-button>
              </div>
              <div>
                <n-button size="small" @click="addOption(q)">+ 添加选项</n-button>
                <span class="form-hint" style="margin-left: 8px">已选答案：{{ Array.isArray(q.answer) && q.answer.length ? q.answer.join('、') : '未选' }}</span>
              </div>
            </div>
          </div>
        </template>

        <!-- 判断 -->
        <template v-else-if="q.type === 'judge'">
          <div class="form-row">
            <label>正确答案</label>
            <div class="ctl" style="max-width: 200px">
              <n-radio-group v-model:value="q.answer">
                <n-radio :value="true">正确</n-radio>
                <n-radio :value="false">错误</n-radio>
              </n-radio-group>
            </div>
          </div>
        </template>

        <!-- 代码填空 -->
        <template v-else-if="q.type === 'blank'">
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">代码模板</label>
            <div class="ctl">
              <CodeEditor v-model="q.code_template" placeholder="填写 Python 代码，用 {{1}}、{{2}} 表示第 1、2 空，例如：print({{1}})" height="180px" />
            </div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">填空答案</label>
            <div class="ctl stack">
              <div v-for="(b, bi) in q.blanks" :key="bi" class="opt-row">
                <span class="muted" style="width: 56px; flex: none">第 {{ bi + 1 }} 空</span>
                <n-input class="opt-text" :value="acceptText(b)" placeholder="可接受答案，多个用 | 分隔，如：2 | 二" @update:value="(v: string) => onAcceptInput(b, v)" />
                <n-checkbox v-model:checked="b.ignore_case" style="flex: none">忽略大小写</n-checkbox>
                <n-button size="small" type="error" secondary @click="q.blanks.splice(bi, 1)">删</n-button>
              </div>
              <div><n-button size="small" @click="addBlank(q)">+ 添加空</n-button></div>
            </div>
          </div>
        </template>

        <!-- 程序题 -->
        <template v-else-if="q.type === 'program'">
          <div class="form-row">
            <label>运行时限（毫秒）</label>
            <div class="ctl" style="max-width: 200px">
              <n-input-number v-model:value="q.time_limit_ms" :min="100" :max="10000" :step="100" />
            </div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">程序输入 stdin</label>
            <div class="ctl"><n-input v-model:value="q.run_input" type="textarea" :autosize="{ minRows: 2, maxRows: 6 }" placeholder="运行时提供给 input() 的输入，可留空" style="font-family: Consolas, monospace" /></div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">初始代码模板</label>
            <div class="ctl"><CodeEditor v-model="q.starter_code" placeholder="可选，学生答题框中的占位提示代码" height="200px" /></div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">参考答案 / 评分要点</label>
            <div class="ctl"><n-input v-model:value="q.reference" type="textarea" :autosize="{ minRows: 4, maxRows: 10 }" placeholder="供 AI 阅卷或人工阅卷参考，不计入学生得分" /></div>
          </div>
        </template>
      </div>

      <div class="panel">
        <div class="row">
          <span>添加题目：</span>
          <n-button size="small" @click="addQ('single')">+ 单选题</n-button>
          <n-button size="small" @click="addQ('multiple')">+ 多选题</n-button>
          <n-button size="small" @click="addQ('judge')">+ 判断题</n-button>
          <n-button size="small" @click="addQ('blank')">+ 代码填空题</n-button>
          <n-button size="small" @click="addQ('program')">+ 程序题(Python)</n-button>
        </div>
        <div class="row" style="margin-top: 14px">
          <span class="muted">共 {{ form.questions.length }} 题，总分 {{ totalScore }} 分</span>
          <span style="flex: 1"></span>
          <n-button @click="editing = false">返回列表</n-button>
          <n-button type="primary" :disabled="saving" :loading="saving" @click="saveExam">{{ saving ? '保存中…' : '保存试卷' }}</n-button>
        </div>
      </div>
    </template>

    <!-- 开考时间设置 -->
    <n-modal v-model:show="startModal.show" preset="card" title="开考设置" :mask-closable="false" style="max-width: 440px; width: calc(100% - 32px)">
      <div class="muted" style="margin-bottom: 12px">{{ startModal.title }}（试卷时长 {{ startModal.duration }} 分钟）</div>
      <div class="start-row">
        <label>开始时间</label>
        <n-date-picker
          v-model:value="startModal.start"
          type="datetime"
          format="yyyy-MM-dd HH:mm"
          :clearable="false"
          style="width: 100%"
          @update:value="onStartTimeChange"
        />
      </div>
      <div class="start-row">
        <label>结束时间</label>
        <n-date-picker v-model:value="startModal.end" type="datetime" format="yyyy-MM-dd HH:mm" :clearable="false" style="width: 100%" />
      </div>
      <div class="muted" style="margin-top: 8px">开始时间晚于当前时间时，学生端将在开始时间到达后自动进入答题。</div>
      <div class="row" style="justify-content: flex-end; margin-top: 18px">
        <n-button @click="startModal.show = false">取消</n-button>
        <n-button type="primary" :loading="startModal.saving" @click="confirmStart">开始考试</n-button>
      </div>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { defineAsyncComponent, h, reactive, ref, computed, onMounted } from 'vue'
import { NInputNumber } from 'naive-ui'
import { adminApi, fmtDateTime } from '../shared/api'
import { useFeedback } from '../shared/feedback'
const RichEditor = defineAsyncComponent(() => import('./RichEditor.vue'))
const CodeEditor = defineAsyncComponent(() => import('../shared/CodeEditor.vue'))

const fb = useFeedback()

const emit = defineEmits<{ (e: 'goto-grading', examID: string): void }>()

const exams = ref<any[]>([])
const rooms = ref<any[]>([])
const error = ref('')
const editing = ref(false)
const saving = ref(false)
const editError = ref('')
const importing = ref(false)
const fileInput = ref<HTMLInputElement | null>(null)
let keySeq = 0

const form = reactive<any>({ id: '', title: '', duration_min: 60, room_id: '', multiple_partial: false, questions: [] as any[] })

const startModal = reactive<any>({ show: false, saving: false, exam: null as any, title: '', duration: 60, start: 0, end: 0 })

const roomOptions = computed(() => [
  { label: '不限机房（所有学生可参加）', value: '' },
  ...rooms.value.map((r) => ({ label: r.name, value: r.id })),
])
const typeOptions = [
  { label: '单选题', value: 'single' },
  { label: '多选题', value: 'multiple' },
  { label: '判断题', value: 'judge' },
  { label: '代码填空题', value: 'blank' },
  { label: '程序题(Python)', value: 'program' },
]

const totalScore = computed(() => {
  let s = 0
  for (const q of form.questions) s += Number(q.score) || 0
  return Math.round(s * 100) / 100
})

function typeLabel(t: string) {
  const m: Record<string, string> = { single: '单选题', multiple: '多选题', judge: '判断题', blank: '代码填空题', program: '程序题' }
  return m[t] || t
}
function fmtShort(s?: string | null) {
  const full = fmtDateTime(s)
  return full ? full.slice(0, 16) : ''
}
function statusLabel(s: string) {
  const m: Record<string, string> = { draft: '草稿', ready: '待开考', running: '进行中', ended: '已结束' }
  return m[s] || s
}
function statusType(s: string): 'success' | 'default' | 'warning' | 'error' {
  return s === 'running' ? 'success' : s === 'ended' ? 'default' : 'warning'
}

async function load() {
  try {
    const [es, rs] = await Promise.all([adminApi<any[]>('GET', '/api/admin/exams'), adminApi<any[]>('GET', '/api/admin/rooms')])
    exams.value = es
    rooms.value = rs
    error.value = ''
  } catch (e: any) {
    error.value = e.message || '加载失败'
  }
}

function makeQuestion(type: string, id: string): any {
  const base: any = { _key: ++keySeq, id, type, stem: '', score: type === 'program' ? 20 : 2 }
  if (type === 'single' || type === 'multiple') {
    base.options = [
      { key: 'A', text: '' },
      { key: 'B', text: '' },
      { key: 'C', text: '' },
      { key: 'D', text: '' },
    ]
    base.answer = []
  } else if (type === 'judge') {
    base.answer = true
  } else if (type === 'blank') {
    base.code_template = ''
    base.blanks = [{ accept: [], ignore_case: false }]
  } else if (type === 'program') {
    base.language = 'python'
    base.starter_code = ''
    base.run_input = ''
    base.time_limit_ms = 2000
    base.reference = ''
  }
  return base
}

function nextQid(): string {
  const used = new Set(form.questions.map((q: any) => (q.id || '').trim()))
  let n = form.questions.length + 1
  while (used.has('q' + n)) n++
  return 'q' + n
}

function addQ(type: string) {
  form.questions.push(makeQuestion(type, nextQid()))
}

async function removeQ(idx: number) {
  if (!(await fb.confirm('确定删除这道题吗？'))) return
  form.questions.splice(idx, 1)
}

function moveQ(idx: number, dir: number) {
  const j = idx + dir
  if (j < 0 || j >= form.questions.length) return
  const arr = form.questions
  const t = arr[idx]
  arr[idx] = arr[j]
  arr[j] = t
}

function changeQType(q: any, type: string) {
  q.type = type
  onTypeChange(q)
}

function onTypeChange(q: any) {
  const type = q.type
  if (type === 'single' || type === 'multiple') {
    if (!q.options || !q.options.length) q.options = [{ key: 'A', text: '' }, { key: 'B', text: '' }, { key: 'C', text: '' }, { key: 'D', text: '' }]
    if (!Array.isArray(q.answer)) q.answer = []
  } else if (type === 'judge') {
    if (typeof q.answer !== 'boolean') q.answer = true
  } else if (type === 'blank') {
    if (typeof q.code_template !== 'string') q.code_template = ''
    if (!q.blanks || !q.blanks.length) q.blanks = [{ accept: [], ignore_case: false }]
  } else if (type === 'program') {
    q.language = 'python'
    if (!q.time_limit_ms) q.time_limit_ms = 2000
  }
}

function addOption(q: any) {
  const keys = q.options.map((o: any) => o.key)
  let code = 65
  while (keys.includes(String.fromCharCode(code)) && code < 90) code++
  q.options.push({ key: String.fromCharCode(code), text: '' })
}

function removeOption(q: any, idx: number) {
  const removed = q.options[idx]
  q.options.splice(idx, 1)
  if (Array.isArray(q.answer)) q.answer = q.answer.filter((k: string) => k !== removed.key)
}

function changeOptionKey(q: any, idx: number, raw: string) {
  const old = q.options[idx].key
  const val = (raw || '').trim().toUpperCase()
  q.options[idx].key = val
  if (Array.isArray(q.answer)) q.answer = q.answer.map((k: string) => (k === old ? val : k))
}

function toggleMultiple(q: any, key: string, checked: boolean) {
  const arr: string[] = Array.isArray(q.answer) ? q.answer.slice() : []
  if (checked) {
    if (!arr.includes(key)) arr.push(key)
  } else {
    const i = arr.indexOf(key)
    if (i >= 0) arr.splice(i, 1)
  }
  arr.sort()
  q.answer = arr
}

function addBlank(q: any) {
  if (!Array.isArray(q.blanks)) q.blanks = []
  if (typeof q.code_template !== 'string') q.code_template = ''
  q.blanks.push({ accept: [], ignore_case: false })
  const n = q.blanks.length
  if (!new RegExp(`\\{\\{\\s*${n}\\s*\\}\\}`).test(q.code_template)) {
    const tpl: string = q.code_template
    q.code_template = (tpl ? (tpl.endsWith('\n') ? tpl : tpl + '\n') : '') + `{{${n}}}`
  }
}

function acceptText(b: any) {
  return (b.accept || []).join(' | ')
}
function onAcceptInput(b: any, v: string) {
  b.accept = (v || '').split(/[|｜]/).map((s) => s.trim()).filter((s) => s !== '')
}

function newExam() {
  Object.assign(form, { id: '', title: '', duration_min: 60, room_id: '', multiple_partial: false, questions: [] })
  editError.value = ''
  editing.value = true
  window.scrollTo(0, 0)
}

async function openEdit(id: string) {
  editError.value = ''
  try {
    const e = await adminApi<any>('GET', `/api/admin/exams/${id}`)
    form.id = e.id
    form.title = e.title
    form.duration_min = e.duration_min
    form.room_id = e.room_id || ''
    form.multiple_partial = !!e.paper?.multiple_partial
    form.questions = (e.paper?.questions || []).map((q: any) => {
      const nq = makeQuestion(q.type, q.id)
      nq.stem = q.stem || ''
      nq.score = q.score
      if (q.type === 'single' || q.type === 'multiple') {
        nq.options = (q.options || []).map((o: any) => ({ key: o.key, text: o.text }))
        nq.answer = Array.isArray(q.answer) ? q.answer.slice() : []
      } else if (q.type === 'judge') {
        nq.answer = typeof q.answer === 'boolean' ? q.answer : true
      } else if (q.type === 'blank') {
        nq.code_template = q.code_template || ''
        nq.blanks = (q.blanks || []).map((b: any) => ({ accept: (b.accept || []).slice(), ignore_case: !!b.ignore_case }))
      } else if (q.type === 'program') {
        nq.language = 'python'
        nq.starter_code = q.starter_code || ''
        nq.run_input = q.run_input || ''
        nq.time_limit_ms = q.time_limit_ms || 2000
        nq.reference = q.reference || ''
      }
      return nq
    })
    editing.value = true
    window.scrollTo(0, 0)
  } catch (err: any) {
    fb.error(err.message || '加载试卷失败')
  }
}

async function saveExam() {
  if (saving.value) return
  editError.value = ''
  if (!form.title) {
    editError.value = '请填写考试标题'
    return
  }
  if (!form.questions.length) {
    editError.value = '试卷至少需要 1 道题'
    return
  }
  const questions = form.questions.map((q: any) => {
    const base: any = { id: (q.id || '').trim(), type: q.type, stem: q.stem || '', score: Number(q.score) || 0 }
    if (q.type === 'single' || q.type === 'multiple') {
      base.options = (q.options || []).map((o: any) => ({ key: (o.key || '').trim(), text: (o.text || '').trim() }))
      base.answer = Array.isArray(q.answer) ? q.answer.slice() : []
    } else if (q.type === 'judge') {
      base.answer = q.answer === false ? false : true
    } else if (q.type === 'blank') {
      base.code_template = q.code_template || ''
      base.blanks = (q.blanks || []).map((b: any) => ({ accept: b.accept || [], ignore_case: !!b.ignore_case }))
    } else if (q.type === 'program') {
      base.language = 'python'
      base.starter_code = q.starter_code || ''
      base.run_input = q.run_input || ''
      base.time_limit_ms = Number(q.time_limit_ms) || 2000
      base.reference = q.reference || ''
    }
    return base
  })
  const payload = {
    id: form.id,
    title: form.title,
    duration_min: Number(form.duration_min) || 60,
    room_id: form.room_id,
    paper: { multiple_partial: !!form.multiple_partial, questions },
  }
  saving.value = true
  try {
    await adminApi('POST', '/api/admin/exams', payload)
    editing.value = false
    await load()
  } catch (e: any) {
    editError.value = e.message || '保存失败'
    window.scrollTo(0, 0)
  } finally {
    saving.value = false
  }
}

function triggerImport() {
  if (importing.value) return
  if (fileInput.value) {
    fileInput.value.value = ''
    fileInput.value.click()
  }
}

async function onImportFile(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files && input.files[0]
  if (!f) return
  importing.value = true
  error.value = ''
  try {
    const text = await f.text()
    let data: any
    try {
      data = JSON.parse(text)
    } catch {
      throw new Error('文件不是有效的 JSON')
    }
    if (!data || typeof data !== 'object' || Array.isArray(data)) throw new Error('JSON 内容格式不正确')
    let payload: any
    if (data.paper && typeof data.paper === 'object') {
      payload = {
        title: String(data.title || f.name.replace(/\.json$/i, '')).trim(),
        duration_min: Number(data.duration_min) || 60,
        room_id: typeof data.room_id === 'string' ? data.room_id : '',
        paper: data.paper,
      }
    } else if (Array.isArray(data.questions)) {
      payload = {
        title: String(data.title || f.name.replace(/\.json$/i, '')).trim(),
        duration_min: Number(data.duration_min) || 60,
        room_id: typeof data.room_id === 'string' ? data.room_id : '',
        paper: { multiple_partial: !!data.multiple_partial, questions: data.questions },
      }
    } else {
      throw new Error('未找到题目数据（需要 paper.questions 或 questions 数组）')
    }
    const created = await adminApi<any>('POST', '/api/admin/exams', payload)
    await load()
    fb.ok(`已导入试卷「${created.title}」：共 ${created.question_count} 题，总分 ${created.total_score} 分。当前为草稿状态，可在列表中点击“编辑”查看或直接“开考”。`)
  } catch (e: any) {
    error.value = '导入试卷失败：' + (e.message || '未知错误')
  } finally {
    importing.value = false
    input.value = ''
  }
}

async function startExam(e: any) {
  const now = Date.now()
  startModal.exam = e
  startModal.title = e.title
  startModal.duration = e.duration_min
  startModal.start = now
  startModal.end = now + Number(e.duration_min || 60) * 60000
  startModal.show = true
}

function onStartTimeChange(v: number | null) {
  if (!v) return
  startModal.start = v
  if (!startModal.end || startModal.end <= v) {
    startModal.end = v + Number(startModal.duration || 60) * 60000
  }
}

async function confirmStart() {
  if (startModal.saving) return
  const e = startModal.exam
  if (!e) return
  if (!startModal.start || !startModal.end) {
    fb.error('请选择开始和结束时间')
    return
  }
  if (startModal.end <= startModal.start) {
    fb.error('结束时间必须晚于开始时间')
    return
  }
  startModal.saving = true
  try {
    await adminApi('POST', `/api/admin/exams/${e.id}/start`, {
      start_at: new Date(startModal.start).toISOString(),
      end_at: new Date(startModal.end).toISOString(),
    })
    startModal.show = false
    await load()
  } catch (err: any) {
    fb.error(err.message || '开考失败')
  } finally {
    startModal.saving = false
  }
}

async function endExam(e: any) {
  if (!(await fb.confirm(`确定结束考试“${e.title}”吗？未提交的草稿将自动转为已提交，之后学生不能再修改。`))) return
  try {
    await adminApi('POST', `/api/admin/exams/${e.id}/end`)
    await load()
  } catch (err: any) {
    fb.error(err.message || '操作失败')
  }
}

async function extendExam(e: any) {
  const n = ref(10)
  fb.dialog.create({
    title: `延时“${e.title}”`,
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
        await adminApi('POST', `/api/admin/exams/${e.id}/extend`, { minutes: minutesNum })
        await load()
      } catch (err: any) {
        fb.error(err.message || '延时失败')
      }
    },
  })
}

async function deleteExam(e: any) {
  if (!(await fb.confirm(`确定删除试卷“${e.title}”吗？此操作不可恢复。`))) return
  try {
    await adminApi('DELETE', `/api/admin/exams/${e.id}`)
    await load()
  } catch (err: any) {
    fb.error(err.message || '删除失败')
  }
}

onMounted(load)
</script>

<style scoped>
.q-edit { border-left: 4px solid var(--primary); }
.start-row { display: flex; align-items: center; gap: 12px; margin-bottom: 12px; }
.start-row > label { flex: 0 0 72px; color: var(--muted); }
.opt-row { display: flex; align-items: center; gap: 8px; flex-wrap: nowrap; }
.opt-row > .opt-key { flex: 0 0 70px; width: 70px; }
.opt-row > .opt-text { flex: 1 1 160px; min-width: 0; width: auto; }
@media (max-width: 900px) {
  .opt-row { flex-wrap: wrap; }
  .opt-row > .opt-text { flex: 1 1 140px; }
}
</style>

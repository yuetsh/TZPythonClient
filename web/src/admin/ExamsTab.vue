<template>
  <div>
    <!-- 试卷列表 -->
      <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>
      <div class="panel">
        <div class="panel-title-row">
          <h3>试卷与考试</h3>
          <div class="actions">
            <n-button @click="load">刷新</n-button>
            <n-button @click="openCenterModal">从数据中心拉取</n-button>
          </div>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th style="width: 56px">序号</th><th>标题</th><th>状态</th><th>场次</th><th>时长</th><th>题数</th><th>总分</th><th>提交</th><th>更新时间</th><th style="width: 300px">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(e, idx) in exams" :key="e.id">
                <td class="muted">{{ idx + 1 }}</td>
                <td class="wrap-cell"><strong>{{ e.title }}</strong>
                  <span v-if="e.source === 'center'" class="tag" style="margin-left: 6px">数据中心</span>
                  <div v-if="e.source === 'center' && !e.center_paper_version" class="muted">旧版试卷，请重新拉取后再获取答案</div>
                  <div class="muted mono" style="font-size: 12px">{{ e.id }}</div>
                </td>
                <td><n-tag size="small" :type="statusType(e.status)" :bordered="false" round>{{ statusLabel(e.status) }}</n-tag></td>
                <td>{{ e.session_count || 0 }}</td>
                <td>{{ e.duration_min }} 分钟</td>
                <td>{{ e.question_count }}</td>
                <td>{{ e.total_score }}</td>
                <td>{{ e.submitted_count }} / {{ e.submission_count }}</td>
                <td class="muted" style="font-size: 12px">{{ fmtDateTime(e.updated_at) }}</td>
                <td>
                  <div class="actions">
                    <n-button v-if="e.source === 'center'" size="small" @click="openPreview(e.id)">预览</n-button>
                    <n-button v-if="e.source === 'center' && e.status === 'ended'" size="small" :loading="fetchingAnswersId === e.id" :disabled="!!fetchingAnswersId" @click="fetchAnswers(e)">{{ e.answers_ready ? '重新获取答案并判分' : '获取答案并判分' }}</n-button>
                    <n-button size="small" type="primary" @click="openSessionModal(e)">安排场次</n-button>
                    <n-button v-if="e.status === 'ended' || e.submitted_count > 0" size="small" @click="emit('goto-grading', e.id)">查看成绩</n-button>
                    <n-button v-if="e.status !== 'running' && e.submission_count === 0 && !e.session_count" size="small" type="error" secondary @click="deleteExam(e)">删除</n-button>
                  </div>
                </td>
              </tr>
              <tr v-if="exams.length === 0"><td colspan="10" class="empty">还没有试卷，请点击右上角“从数据中心拉取”获取试卷</td></tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- 考试场次 -->
      <div class="panel" style="margin-top: 16px">
        <div class="panel-title-row">
          <h3>考试场次</h3>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th style="width: 56px">序号</th><th>场次</th><th>试卷</th><th>考生</th><th>考试时间</th><th>状态</th><th>提交</th><th style="width: 380px">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(ss, idx) in sessions" :key="ss.id">
                <td class="muted">{{ idx + 1 }}</td>
                <td><strong>{{ ss.name }}</strong><div class="muted mono" style="font-size: 12px">{{ ss.id }}</div></td>
                <td class="wrap-cell">{{ ss.exam_title }}</td>
                <td>{{ ss.student_count }} 人</td>
                <td style="font-size: 12px">
                  <div>{{ fmtShort(ss.start_at) }}</div>
                  <div class="muted">至 {{ fmtShort(ss.end_at) }}</div>
                </td>
                <td>
                  <n-tag size="small" :type="sessionStatusType(ss.status)" :bordered="false" round>{{ sessionStatusLabel(ss.status) }}</n-tag>
                  <span v-if="ss.status === 'running'" class="muted" style="font-size: 12px; margin-left: 6px">剩 {{ fmtRemain(ss.remaining_seconds) }}</span>
                </td>
                <td>{{ ss.submitted_count }} / {{ ss.submission_count }}</td>
                <td>
                  <div class="actions" style="flex-wrap: nowrap">
                    <n-button v-if="ss.status === 'scheduled'" size="small" @click="openSessionSettings(ss)">编辑场次</n-button>
                    <n-button v-if="ss.status === 'scheduled' || ss.status === 'running'" size="small" @click="openSessionStudents(ss)">考生名单</n-button>
                    <n-button v-if="ss.status === 'scheduled' || ss.status === 'running'" size="small" :disabled="!!printing" @click="printSlips(ss)">打印凭条</n-button>
                    <n-button v-if="ss.status === 'running'" size="small" @click="extendSession(ss)">延时</n-button>
                    <n-button v-if="ss.status === 'scheduled' || ss.status === 'running'" size="small" type="error" secondary @click="endSession(ss)">结束</n-button>
                    <n-button v-if="ss.status !== 'running' && ss.status !== 'closing' && ss.submission_count === 0" size="small" type="error" secondary @click="deleteSession(ss)">删除</n-button>
                  </div>
                </td>
              </tr>
              <tr v-if="sessions.length === 0"><td colspan="8" class="empty">还没有考试场次，请在试卷列表中点击“安排场次”</td></tr>
            </tbody>
          </table>
        </div>
      </div>

    <!-- 试卷预览（数据中心拉取的试卷不能修改，且不显示正确答案） -->
    <n-modal v-model:show="previewModal.show" preset="card" :title="'试卷预览' + (previewModal.exam ? ' · ' + previewModal.exam.title : '')" style="max-width: 940px; width: calc(100% - 32px)">
      <div v-if="previewModal.loading" class="empty">加载中…</div>
      <div v-else-if="previewModal.error" class="empty">{{ previewModal.error }}</div>
      <div v-else-if="previewPaper" class="preview-scroll">
        <n-alert type="info" :bordered="false" style="margin-bottom: 12px">该试卷来自数据中心，只能预览，不能修改；正确答案保存在数据中心，不会下发到本机。</n-alert>
        <PaperPreview :paper="previewPaper" />
      </div>
      <template #footer>
        <div style="display: flex; justify-content: flex-end">
          <n-button @click="previewModal.show = false">关闭</n-button>
        </div>
      </template>
    </n-modal>

    <!-- 从数据中心拉取试卷 -->
    <n-modal v-model:show="centerModal.show" preset="card" title="从数据中心拉取试卷" :mask-closable="!centerModal.pullingId" style="max-width: 780px; width: calc(100% - 32px)">
      <div class="row" style="margin-bottom: 10px; align-items: center; flex-wrap: wrap">
        <span class="badge" :class="centerNetBadgeClass">{{ centerNetBadgeText }}</span>
        <span style="flex: 1"></span>
        <n-button size="small" :loading="centerModal.loading" :disabled="!!centerModal.pullingId" @click="loadCenterPapers">刷新</n-button>
      </div>
      <n-alert v-if="centerModal.error" type="error" :bordered="false" style="margin-bottom: 12px">{{ centerModal.error }}</n-alert>

      <div class="table-wrap">
        <table>
          <thead><tr><th style="width: 56px">序号</th><th>标题</th><th>文件名</th><th>大小</th><th>更新时间</th><th style="width: 100px">操作</th></tr></thead>
          <tbody>
            <tr v-for="(p, idx) in centerModal.papers" :key="p.id">
              <td class="muted">{{ idx + 1 }}</td>
              <td><strong>{{ p.title }}</strong>
                <div class="muted">{{ p.answers_released ? '答案已发布' : '答案未发布' }}</div>
                <div v-if="p.full_credit_count || p.void_count" class="muted">全员给分 {{ p.full_credit_count || 0 }} 题 · 作废 {{ p.void_count || 0 }} 题</div>
              </td>
              <td class="muted break">{{ p.filename }}</td>
              <td class="muted" style="white-space: nowrap">{{ fmtSize(p.size) }}</td>
              <td class="muted" style="font-size: 12px; white-space: nowrap">{{ fmtDateTime(p.updated_at) }}</td>
              <td style="white-space: nowrap">
                <template v-if="localExamFor(p)">
                  <n-button
                    size="small"
                    :type="hasCenterUpdate(p) ? 'warning' : 'default'"
                    :loading="centerModal.pullingId === p.id"
                    :disabled="!!centerModal.pullingId"
                    @click="pullCenterPaper(p)"
                  >{{ hasCenterUpdate(p) ? '更新' : '重新拉取' }}</n-button>
                  <span v-if="hasCenterUpdate(p)" class="tag" style="margin-left: 4px">有更新</span>
                </template>
                <n-button v-else size="small" type="primary" :loading="centerModal.pullingId === p.id" :disabled="!!centerModal.pullingId" @click="pullCenterPaper(p)">拉取</n-button>
              </td>
            </tr>
            <tr v-if="centerModal.loading"><td colspan="6" class="empty">正在拉取数据中心试卷列表…</td></tr>
            <tr v-else-if="centerModal.netState === 'failed'"><td colspan="6" class="empty">连接数据中心失败，可点击“刷新”重试</td></tr>
            <tr v-else-if="centerModal.papers.length === 0"><td colspan="6" class="empty">数据中心试卷库暂无试卷</td></tr>
          </tbody>
        </table>
      </div>

      <div class="row" style="justify-content: flex-end; margin-top: 16px; align-items: center">
        <span style="flex: 1"></span>
        <n-button :disabled="!!centerModal.pullingId" @click="centerModal.show = false">关闭</n-button>
      </div>
    </n-modal>

    <!-- 新建场次 / 编辑场次信息 / 编辑考生名单 -->
    <n-modal v-model:show="sessionModal.show" preset="card" :title="sessionModalTitle" :mask-closable="false" style="max-width: 720px; width: calc(100% - 32px)">
      <div v-if="sessionMode === 'full'" class="wizard-steps">
        <span :class="{ active: createStep === 1 }">1 确定场次</span>
        <em>›</em>
        <span :class="{ active: createStep === 2 }">2 确认场次</span>
      </div>
      <div v-if="sessionMode === 'students'" class="preview-info" style="margin-bottom: 12px">
        <div><span class="muted">试卷：</span><strong>{{ sessionModal.examTitle }}</strong></div>
        <div><span class="muted">场次：</span>{{ sessionModal.name || '—' }}</div>
        <div><span class="muted">时间：</span>{{ sessionTimeRangeText }}</div>
      </div>
      <n-alert v-if="sessionMode === 'students' && sessionModal.status === 'running'" type="info" :bordered="false" style="margin-bottom: 10px">
        考试进行中：可以新增考生（迟到/补考），不能移除已登录或已提交/有草稿记录的考生。
      </n-alert>
      <template v-if="sessionMode !== 'students' && (sessionMode !== 'full' || createStep === 1)">
      <div class="start-row">
        <label>场次名称</label>
        <n-input v-model:value="sessionModal.name" placeholder="如：上午第一场（留空自动命名）" :maxlength="60" />
      </div>
      <div class="start-row">
        <label>开始方式</label>
        <n-radio-group v-model:value="sessionModal.startMode">
          <n-radio value="absolute">指定开始时间</n-radio>
          <n-radio value="delay">距现在 X 分钟后开始</n-radio>
        </n-radio-group>
      </div>
      <div class="start-row" v-if="sessionModal.startMode === 'delay'">
        <label>开始时间</label>
        <div class="row" style="align-items: center; gap: 8px; flex-wrap: wrap">
          <span>现在起</span>
          <n-input-number v-model:value="sessionModal.delayMinutes" :min="1" :max="1440" :step="1" style="width: 110px" />
          <span>分钟后开始</span>
          <span class="muted">（预计 {{ delayStartText }} 开始）</span>
        </div>
      </div>
      <div class="start-row" v-else>
        <label>开始时间</label>
        <div class="row" style="align-items: center; gap: 8px; flex: 1">
          <n-date-picker
            v-model:value="sessionModal.startDate"
            type="date"
            format="yyyy-MM-dd"
            :clearable="false"
            style="width: 180px"
          />
          <n-time-picker
            v-model:formatted-value="sessionModal.startTime"
            format="HH:mm"
            value-format="HH:mm"
            :clearable="false"
            style="width: 120px"
          />
        </div>
      </div>
      <div class="start-row">
        <label>考试时长</label>
        <div class="row" style="align-items: center; gap: 8px">
          <n-input-number v-model:value="sessionModal.duration" :min="1" :max="600" style="width: 130px" />
          <span class="muted">分钟</span>
        </div>
      </div>
      <div class="start-row">
        <label>结束时间</label>
        <span>{{ sessionEndText }}</span>
      </div>
      </template>
      <template v-if="sessionMode === 'full' && createStep === 2">
        <div class="preview-info">
          <div><span class="muted">试卷：</span><strong>{{ sessionModal.examTitle }}</strong></div>
          <div><span class="muted">场次：</span>{{ sessionModal.name || '（留空自动命名）' }}</div>
          <div><span class="muted">时间：</span>{{ sessionPreview.startText }} 至 {{ sessionPreview.endText }}</div>
        </div>
      </template>
      <template v-if="sessionMode === 'students'">
      <div class="muted" style="margin: 4px 0 10px">
        考生名单（已选 <strong>{{ sessionModal.student_exam_nos.length }}</strong> 人）
      </div>
      <div class="row" style="margin-bottom: 8px; flex-wrap: wrap">
        <n-input v-model:value="sessionFilter.q" placeholder="搜索姓名 / 准考证号" clearable style="width: 190px" />
        <n-select v-model:value="sessionFilter.class_ids" multiple collapse-tags clearable :options="sessionClassFilterOptions" placeholder="全部班级" style="width: 220px" />
        <span style="flex: 1"></span>
        <n-button size="small" @click="selectAllFilteredStudents">全选当前筛选未提交</n-button>
        <n-button size="small" @click="sessionModal.student_exam_nos = []">清空已选</n-button>
      </div>
      <n-alert v-if="extraSessionStudents.length" type="warning" :bordered="false" style="margin-bottom: 8px">
        本场名单中有 {{ extraSessionStudents.length }} 名已删除学生，无法保存；请取消勾选后保存，或先在学生名单中恢复。
      </n-alert>
      <div v-if="hiddenSelectedCount > 0" class="row" style="margin-bottom: 8px; align-items: center; flex-wrap: wrap">
        <span class="muted" style="font-size: 12px">另有 {{ hiddenSelectedCount }} 名已选考生不在当前筛选范围内</span>
        <n-button size="tiny" @click="removeHiddenSelected">移除筛选外已选</n-button>
      </div>
      <div class="student-pick">
        <n-checkbox-group v-model:value="sessionModal.student_exam_nos">
          <div v-for="st in extraSessionStudents" :key="'extra-' + st.exam_no" class="pick-row">
            <n-checkbox :value="st.exam_no" :label="`${st.name || '未知'}（${st.exam_no}）${st.class_name || '无班级'}`" />
            <span class="muted" style="font-size: 12px; color: #c2410c">已删除</span>
          </div>
          <div v-for="st in filteredSessionStudents" :key="st.exam_no" class="pick-row">
            <n-checkbox :value="st.exam_no" :label="`${st.name}（${st.exam_no}）${st.class_name || '无班级'}`" />
            <span v-if="st.status !== 'active'" class="muted" style="font-size: 12px; color: #c2410c">已禁用，不可加入</span>
            <span v-else-if="submittedExamNoSet.has(st.exam_no)" class="muted" style="font-size: 12px; color: #c2410c">已提交</span>
          </div>
          <div v-if="extraSessionStudents.length === 0 && filteredSessionStudents.length === 0" class="muted" style="padding: 12px">没有符合条件的学生</div>
        </n-checkbox-group>
      </div>
      </template>
      <div class="row" style="justify-content: flex-end; margin-top: 16px">
        <n-button @click="sessionModal.show = false">取消</n-button>
        <template v-if="sessionMode === 'settings'">
          <n-button type="primary" @click="requestSaveSettings">下一步：预览场次</n-button>
        </template>
        <template v-else-if="sessionMode === 'full'">
          <n-button v-if="createStep > 1" @click="createStep--">上一步</n-button>
          <n-button v-if="createStep === 1" type="primary" @click="goCreateStep2">下一步：预览场次</n-button>
          <n-button v-else type="primary" :loading="sessionModal.saving" :disabled="sessionModal.saving" @click="saveSession">{{ sessionModal.saving ? '处理中…' : '确认创建场次' }}</n-button>
        </template>
        <n-button v-else type="primary" @click="requestSaveSession">下一步：预览考生</n-button>
      </div>
    </n-modal>

    <!-- 创建/保存前预览本场考生 -->
    <n-modal v-model:show="sessionPreview.show" preset="card" :title="sessionPreviewTitle" :mask-closable="!sessionModal.saving" style="max-width: 780px; width: calc(100% - 32px)">
      <div class="preview-info">
        <div><span class="muted">试卷：</span><strong>{{ sessionModal.examTitle }}</strong></div>
        <div><span class="muted">场次：</span>{{ sessionModal.name || '（留空自动命名）' }}</div>
        <div><span class="muted">时间：</span>{{ sessionPreview.startText }} 至 {{ sessionPreview.endText }}</div>
        <div><span class="muted">本场考生：</span><strong>{{ sessionPreview.students.length }}</strong> 人</div>
      </div>
      <div class="table-wrap" style="max-height: 360px; overflow-y: auto; border: 1px solid var(--line); border-radius: 8px">
        <table>
          <thead>
            <tr><th style="width: 56px">序号</th><th>班级</th><th>姓名</th><th>准考证号</th><th>备注</th></tr>
          </thead>
          <tbody>
            <tr v-for="(st, idx) in sessionPreview.students" :key="st.exam_no">
              <td class="muted">{{ idx + 1 }}</td>
              <td>{{ st.class_name || '无班级' }}</td>
              <td>{{ st.name }}</td>
              <td class="mono">{{ st.exam_no }}</td>
              <td>
                <span v-if="submittedExamNoSet.has(st.exam_no)" class="muted" style="color: #c2410c">已提交过本试卷（补考）</span>
                <span v-else class="muted">正常</span>
              </td>
            </tr>
            <tr v-if="sessionPreview.students.length === 0"><td colspan="5" class="empty">暂无考生</td></tr>
          </tbody>
        </table>
      </div>
      <template #footer>
        <div style="display: flex; justify-content: flex-end; gap: 10px">
          <n-button :disabled="sessionModal.saving" @click="sessionPreview.show = false">返回修改</n-button>
          <n-button type="primary" :loading="sessionModal.saving" :disabled="sessionModal.saving" @click="saveSession">{{ sessionModal.saving ? '处理中…' : sessionPreviewButtonText }}</n-button>
        </div>
      </template>
    </n-modal>
    <Teleport to="body">
      <div v-if="printing" class="login-slips">
        <article v-for="st in printing.students" :key="st.exam_no">
          <strong>{{ printing.session.exam_title }} · {{ printing.session.name }}</strong>
          <div>{{ st.school }} {{ printing.session.room_name || st.room_name }} {{ st.class_name }}</div>
          <div>{{ st.name }}　准考证号 <b>{{ st.exam_no }}</b></div>
          <div>登录码 <b class="code">{{ st.login_code }}</b></div>
          <small>请本人保管，切勿转发或分享。</small>
        </article>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { nextTick, defineAsyncComponent, h, reactive, ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { NInputNumber } from 'naive-ui'
import { adminApi, fmtDateTime } from '../shared/api'
import { useFeedback } from '../shared/feedback'
const PaperPreview = defineAsyncComponent(() => import('./PaperPreview.vue'))

const fb = useFeedback()

const emit = defineEmits<{ (e: 'goto-grading', examID: string): void }>()

const exams = ref<any[]>([])
const classes = ref<any[]>([])
const students = ref<any[]>([])
const sessions = ref<any[]>([])
const submittedExamNos = ref<string[]>([])
const submittedExamNoSet = computed(() => new Set(submittedExamNos.value))
const error = ref('')
const previewModal = reactive({
  show: false,
  loading: false,
  error: '',
  exam: null as any,
})
const fetchingAnswersId = ref('')
const centerModal = reactive({
  show: false,
  loading: false,
  error: '',
  netState: 'checking' as 'checking' | 'online' | 'failed',
  papers: [] as any[],
  pullingId: '',
})

const sessionModal = reactive<any>({
  show: false, saving: false, id: '', exam_id: '', examTitle: '', duration: 60,
  name: '', room_id: '', startDate: null as number | null, startTime: '', student_exam_nos: [] as string[],
  extraStudents: [] as any[], startMode: 'absolute' as 'absolute' | 'delay', delayMinutes: 10, status: '',
})
const createStep = ref(1)
const sessionMode = ref<'full' | 'settings' | 'students'>('full')
const sessionModalTitle = computed(() => {
  if (sessionMode.value === 'settings') return '编辑场次'
  if (sessionMode.value === 'students') return '编辑考生名单'
  return `安排场次：${sessionModal.examTitle}`
})
const sessionPreview = reactive({
  show: false,
  students: [] as any[],
  startText: '',
  endText: '',
  payload: null as any,
})
const sessionPreviewTitle = computed(() => {
  if (sessionMode.value === 'settings') return '确认保存场次'
  if (sessionMode.value === 'students') return '确认保存考生名单'
  return '确认创建并开考'
})
const sessionPreviewConfirmText = computed(() => {
  if (sessionMode.value === 'settings') return '保存修改'
  if (sessionMode.value === 'students') return '保存考生名单'
  return '创建场次并开考'
})
const sessionPreviewButtonText = computed(() => {
  if (sessionMode.value === 'settings') return '确认保存'
  if (sessionMode.value === 'students') return '确认保存考生名单'
  return '确认创建并开考'
})
const sessionFilter = reactive({ q: '', school: '', class_ids: [] as string[] })
const machineSchool = ref('')
const sessionNowTick = ref(Date.now())
const sessionStartAt = computed(() => {
  if (sessionModal.startMode === 'delay') {
    const mins = Number(sessionModal.delayMinutes || 0)
    return mins > 0 ? sessionNowTick.value + mins * 60000 : 0
  }
  if (!sessionModal.startDate || !sessionModal.startTime) return 0
  const m = /^(\d{1,2}):(\d{2})/.exec(String(sessionModal.startTime))
  if (!m) return 0
  const d = new Date(Number(sessionModal.startDate))
  d.setHours(Number(m[1]), Number(m[2]), 0, 0)
  return d.getTime()
})
const delayStartText = computed(() =>
  sessionStartAt.value ? fmtShort(new Date(sessionStartAt.value).toISOString()) : '—',
)
const sessionEndAt = computed(() => {
  const start = sessionStartAt.value
  const dur = Number(sessionModal.duration || 0)
  return start > 0 && dur > 0 ? start + dur * 60000 : 0
})
const sessionEndText = computed(() => (sessionEndAt.value ? fmtShort(new Date(sessionEndAt.value).toISOString()) : '请先选择开始时间'))
const sessionTimeRangeText = computed(() => {
  const start = sessionStartAt.value
  const end = sessionEndAt.value
  if (!start || !end) return '—'
  return `${fmtShort(new Date(start).toISOString())} 至 ${fmtShort(new Date(end).toISOString())}`
})

const schoolScopedStudents = computed(() =>
  sessionFilter.school ? students.value.filter((st) => (st.school || '').trim() === sessionFilter.school) : students.value,
)
const sessionClassFilterOptions = computed(() => classes.value.map((c) => ({ label: c.name, value: c.id })))
const sessionSelectedSet = computed(() => new Set<string>(sessionModal.student_exam_nos || []))
const extraSessionStudents = computed(() => {
  const known = new Set(students.value.map((st: any) => st.exam_no))
  return (sessionModal.extraStudents || []).filter((st: any) => !known.has(st.exam_no))
})
const filteredSessionStudents = computed(() => {
  const q = (sessionFilter.q || '').trim().toLowerCase()
  const selected = sessionSelectedSet.value
  return schoolScopedStudents.value.filter((st) => {
    // 只显示启用学生；被禁用的学生若已在名单中则保留显示，便于取消勾选
    if (st.status !== 'active' && !selected.has(st.exam_no)) return false
    if (sessionFilter.class_ids.length && !sessionFilter.class_ids.includes(st.class_id)) return false
    if (q) {
      const hay = `${st.name || ''} ${st.exam_no || ''}`.toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})
const visibleSessionExamNoSet = computed(() => {
  const set = new Set<string>()
  for (const st of extraSessionStudents.value) set.add(st.exam_no)
  for (const st of filteredSessionStudents.value) set.add(st.exam_no)
  return set
})
const hiddenSelectedCount = computed(() => {
  const visible = visibleSessionExamNoSet.value
  return (sessionModal.student_exam_nos || []).filter((no: string) => !visible.has(no)).length
})
function fmtShort(s?: string | null) {
  const full = fmtDateTime(s)
  return full ? full.slice(0, 16) : ''
}
function statusLabel(s: string) {
  const m: Record<string, string> = { draft: '草稿', ready: '待开考', running: '进行中', closing: '收卷中', ended: '已结束' }
  return m[s] || s
}
function statusType(s: string): 'success' | 'default' | 'warning' | 'error' {
  return s === 'running' ? 'success' : s === 'ended' ? 'default' : 'warning'
}
function sessionStatusLabel(s: string) {
  const m: Record<string, string> = { scheduled: '未开始', running: '进行中', closing: '收卷中', ended: '已结束' }
  return m[s] || s
}
function sessionStatusType(s: string): 'success' | 'default' | 'warning' | 'error' {
  return s === 'running' ? 'success' : s === 'ended' ? 'default' : 'warning'
}
const centerNetBadgeClass = computed(() => {
  if (centerModal.netState === 'online') return 'ok'
  if (centerModal.netState === 'failed') return 'err'
  return 'info'
})
const centerNetBadgeText = computed(() => {
  switch (centerModal.netState) {
    case 'checking':
      return '正在从数据中心拉取试卷列表…'
    case 'online':
      return `已从数据中心拉取：共 ${centerModal.papers.length} 份试卷可拉取`
    case 'failed':
      return `拉取数据中心试卷列表失败`
  }
  return ''
})

const previewPaper = computed(() => {
  const e = previewModal.exam
  if (!e) return null
  return {
    title: e.title,
    duration_min: e.duration_min,
    multiple_partial: !!e.paper?.multiple_partial,
    questions: e.paper?.questions || [],
  }
})

function fmtSize(n: number) {
  const v = Number(n) || 0
  if (v < 1024) return `${v} B`
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`
  return `${(v / 1024 / 1024).toFixed(2)} MB`
}
function fmtRemain(sec: number) {
  sec = Math.max(0, Math.floor(sec || 0))
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = sec % 60
  const p = (n: number) => String(n).padStart(2, '0')
  return h > 0 ? `${h}:${p(m)}:${p(s)}` : `${p(m)}:${p(s)}`
}

async function load() {
  try {
    const [es, cs, sts, sss, info] = await Promise.all([
      adminApi<any[]>('GET', '/api/admin/exams'),
      adminApi<any[]>('GET', '/api/admin/classes'),
      adminApi<any[]>('GET', '/api/admin/students'),
      adminApi<any[]>('GET', '/api/admin/sessions'),
      adminApi<any>('GET', '/api/admin/info'),
    ])
    exams.value = es
    classes.value = cs
    students.value = sts
    sessions.value = sss
    machineSchool.value = (info.school || '').trim()
    error.value = ''
  } catch (e: any) {
    error.value = e.message || '加载失败'
  }
}

const printing = ref<{ session: any; students: any[] } | null>(null)
function finishPrinting() {
  document.body.classList.remove('printing-slips')
  printing.value = null
  window.removeEventListener('afterprint', finishPrinting)
}
async function printSlips(session: any) {
  try {
    const [full, roster] = await Promise.all([
      adminApi<any>('GET', `/api/admin/sessions/${session.id}`),
      adminApi<any[]>('GET', '/api/admin/students'),
    ])
    const members = new Set(full.student_exam_nos)
    const active = roster.filter(st => members.has(st.exam_no) && st.status === 'active' && st.login_code)
    if (!active.length) return fb.error('本场没有可打印登录凭条的考生')
    printing.value = { session: full, students: active }
    await nextTick()
    document.body.classList.add('printing-slips')
    window.addEventListener('afterprint', finishPrinting)
    window.print()
  } catch (err: any) {
    finishPrinting()
    fb.error(err.message || '打印失败')
  }
}
onBeforeUnmount(finishPrinting)

async function openPreview(id: string) {
  previewModal.show = true
  previewModal.loading = true
  previewModal.error = ''
  previewModal.exam = null
  try {
    previewModal.exam = await adminApi<any>('GET', `/api/admin/exams/${id}`)
  } catch (e: any) {
    previewModal.error = e.message || '加载试卷失败'
  } finally {
    previewModal.loading = false
  }
}

async function fetchAnswers(e: any) {
  if (fetchingAnswersId.value) return
  if (e.answers_ready && !(await fb.confirm('将根据中心答案和本机已同步的测试用例重新判分，争议题按全卷统一规则处理。完成后请重新上报成绩。', '重新获取答案并判分？'))) return
  fetchingAnswersId.value = e.id
  try {
    const res = await adminApi<any>('POST', `/api/admin/exams/${e.id}/fetch-answers`, {})
    await load()
    fb.ok(`已获取答案并启动自动判分${res && typeof res.regraded === 'number' ? `（重新判分 ${res.regraded} 份提交）` : ''}`)
  } catch (err: any) {
    fb.error('获取答案失败：' + (err.message || '未知错误'))
  } finally {
    fetchingAnswersId.value = ''
  }
}

async function openCenterModal() {
  centerModal.show = true
  centerModal.papers = []
  centerModal.error = ''
  await loadCenterPapers()
}

async function loadCenterPapers() {
  if (centerModal.loading) return
  centerModal.loading = true
  centerModal.error = ''
  centerModal.netState = 'checking'
  try {
    const list = await adminApi<any[]>('GET', '/api/admin/exams/center')
    centerModal.papers = Array.isArray(list) ? list : []
    centerModal.netState = 'online'
  } catch (e: any) {
    centerModal.papers = []
    centerModal.netState = 'failed'
    centerModal.error = e.message || '拉取数据中心试卷列表失败'
  } finally {
    centerModal.loading = false
  }
}

function localExamFor(p: any) {
  return exams.value.find((e) => e.source === 'center' && e.center_paper_id === p.id)
}

function hasCenterUpdate(p: any) {
  const local = localExamFor(p)
  if (!local) return false
  if (p.version) return local.center_paper_version !== p.version
  const centerAt = (p.updated_at || '').trim()
  if (!centerAt) return false
  return (local.center_updated_at || '') !== centerAt
}

async function pullCenterPaper(p: any) {
  if (centerModal.pullingId) return
  const existing = localExamFor(p)
  centerModal.pullingId = p.id
  try {
    const local = existing && await adminApi<any>('GET', `/api/admin/exams/${existing.id}`)
    if (local && (local.status === 'running' || local.submitted_count > 0)) {
      const notes = []
      if (p.full_credit_count || p.void_count) {
        notes.push(`新版全员给分 ${p.full_credit_count || 0} 题，作废 ${p.void_count || 0} 题。`)
      }
      if (local.status === 'running') {
        notes.push('在线学生端约 5 秒后刷新，保留已填答案。请通知学生复查修改的题目，必要时延时。')
      }
      if (local.submitted_count > 0) {
        notes.push(`本机各场次已有 ${local.submitted_count} 份交卷，学生无法再作答。同步后将按新版重新判分，需重新上报。若题意有变，请先确认统一处理办法。`)
      }
      const ok = await fb.confirm(notes.join('\n\n'), `确认同步「${local.title}」？`)
      if (!ok) return
    }
    const saved = await adminApi<any>('POST', '/api/admin/exams/import-center', { id: p.id })
    centerModal.show = false
    await load()
    if (existing) {
      const extra = local?.status === 'ended' ? '请点击“获取答案并判分”，判分完成后重新上报。' : ''
      fb.ok(`已同步数据中心试卷「${saved.title}」的最新内容：共 ${saved.question_count} 题，总分 ${saved.total_score} 分。${extra}`)
    } else {
      fb.ok(`已从数据中心拉取试卷「${saved.title}」：共 ${saved.question_count} 题，总分 ${saved.total_score} 分。可在列表中点击“预览”查看，或点击“安排场次”设置考试。`)
    }
  } catch (e: any) {
    fb.error((existing ? '同步试卷失败：' : '拉取试卷失败：') + (e.message || '未知错误'))
  } finally {
    centerModal.pullingId = ''
  }
}

async function loadSubmittedExamNos(examID: string) {
  try {
    const list = await adminApi<string[]>('GET', `/api/admin/exams/${encodeURIComponent(examID)}/submitted-exam-nos`)
    submittedExamNos.value = Array.isArray(list) ? list : []
  } catch {
    submittedExamNos.value = []
  }
}

function resetSessionState() {
  sessionPreview.show = false
  sessionPreview.payload = null
  sessionPreview.students = []
  sessionFilter.q = ''
  sessionFilter.school = defaultSessionSchool()
  sessionFilter.class_ids = []
  createStep.value = 1
  sessionModal.startMode = 'absolute'
  sessionModal.status = ''
  sessionNowTick.value = Date.now()
}

async function loadSessionIntoModal(sess: any) {
  const full = await adminApi<any>('GET', `/api/admin/sessions/${sess.id}`)
  await loadSubmittedExamNos(full.exam_id)
  sessionModal.id = full.id
  sessionModal.status = full.status || ''
  sessionModal.exam_id = full.exam_id
  sessionModal.examTitle = full.exam_title
  sessionModal.name = full.name || ''
  sessionModal.room_id = full.room_id || ''
  sessionModal.startMode = 'absolute'
  const st = new Date(full.start_at)
  sessionModal.startDate = new Date(st.getFullYear(), st.getMonth(), st.getDate()).getTime()
  sessionModal.startTime = `${String(st.getHours()).padStart(2, '0')}:${String(st.getMinutes()).padStart(2, '0')}`
  const ms = new Date(full.end_at).getTime() - st.getTime()
  sessionModal.duration = Math.max(1, Math.round(ms / 60000) || Number(sessionModal.duration || 60))
  sessionModal.student_exam_nos = (full.student_exam_nos || []).slice()
  // 保留已删除学生的姓名等信息，使其在名单中可见、可取消勾选
  sessionModal.extraStudents = Array.isArray(full.students)
    ? full.students.map((x: any) => ({ exam_no: x.exam_no, name: x.name, class_name: x.class_name }))
    : []
}

async function openSessionModal(exam: any) {
  resetSessionState()
  sessionMode.value = 'full'
  const now = Date.now()
  const duration = Number(exam.duration_min || 60)
  sessionModal.id = ''
  sessionModal.exam_id = exam.id
  sessionModal.examTitle = exam.title
  sessionModal.duration = duration
  sessionModal.name = ''
  sessionModal.room_id = exam.room_id || ''
  sessionModal.extraStudents = []
  const nowDate = new Date(now)
  sessionModal.startDate = new Date(nowDate.getFullYear(), nowDate.getMonth(), nowDate.getDate()).getTime()
  sessionModal.startTime = `${String(nowDate.getHours()).padStart(2, '0')}:${String(nowDate.getMinutes()).padStart(2, '0')}`
  await loadSubmittedExamNos(exam.id)
  // 默认不选中任何考生，由教师手动勾选或点击“全选当前筛选未提交”
  sessionModal.student_exam_nos = []
  sessionModal.show = true
}

async function openSessionSettings(sess: any) {
  resetSessionState()
  sessionMode.value = 'settings'
  try {
    await loadSessionIntoModal(sess)
    sessionModal.show = true
  } catch (err: any) {
    fb.error(err.message || '加载场次失败')
  }
}

async function openSessionStudents(sess: any) {
  resetSessionState()
  sessionMode.value = 'students'
  try {
    await loadSessionIntoModal(sess)
    sessionModal.show = true
  } catch (err: any) {
    fb.error(err.message || '加载场次失败')
  }
}

function defaultSessionSchool() {
  if (!machineSchool.value) return ''
  return students.value.some((st) => (st.school || '').trim() === machineSchool.value) ? machineSchool.value : ''
}

function selectAllFilteredStudents() {
  const submitted = submittedExamNoSet.value
  sessionModal.student_exam_nos = filteredSessionStudents.value
    .filter((st) => st.status === 'active' && !submitted.has(st.exam_no))
    .map((st) => st.exam_no)
}

function removeHiddenSelected() {
  const visible = visibleSessionExamNoSet.value
  sessionModal.student_exam_nos = (sessionModal.student_exam_nos || []).filter((no: string) => visible.has(no))
}

function validateSessionTime(): { startISO: string; endISO: string } | null {
  if (!sessionModal.duration || Number(sessionModal.duration) <= 0) {
    fb.error('请填写考试时长')
    return null
  }
  if (sessionModal.startMode === 'delay') {
    const mins = Number(sessionModal.delayMinutes || 0)
    if (!mins || mins <= 0) {
      fb.error('请填写延迟开始的分钟数')
      return null
    }
    sessionNowTick.value = Date.now()
  }
  if (!sessionStartAt.value) {
    fb.error(sessionModal.startMode === 'delay' ? '请填写延迟开始的分钟数' : '请选择开始日期和时间')
    return null
  }
  const endAt = sessionEndAt.value
  if (!endAt || endAt <= sessionStartAt.value) {
    fb.error('结束时间必须晚于开始时间')
    return null
  }
  return {
    startISO: new Date(sessionStartAt.value).toISOString(),
    endISO: new Date(endAt).toISOString(),
  }
}

function goCreateStep2() {
  const times = validateSessionTime()
  if (!times) return
  sessionPreview.startText = fmtDateTime(times.startISO)
  sessionPreview.endText = fmtDateTime(times.endISO)
  createStep.value = 2
}

function buildSessionPayload(startISO: string, endISO: string) {
  return {
    exam_id: sessionModal.exam_id,
    room_id: sessionModal.room_id,
    name: sessionModal.name || '',
    start_at: startISO,
    end_at: endISO,
    student_exam_nos: (sessionModal.student_exam_nos || []).slice(),
  }
}

function buildPreviewStudents(selectedSet: Set<string>) {
  const list = students.value.filter((st: any) => selectedSet.has(st.exam_no))
  const known = new Set(list.map((st: any) => st.exam_no))
  for (const st of extraSessionStudents.value) {
    if (selectedSet.has(st.exam_no) && !known.has(st.exam_no)) list.push(st)
  }
  return list
}

function requestSaveSettings() {
  if (sessionModal.saving) return
  const times = validateSessionTime()
  if (!times) return
  const selectedSet = new Set<string>(sessionModal.student_exam_nos || [])
  sessionPreview.students = buildPreviewStudents(selectedSet)
  sessionPreview.startText = fmtDateTime(times.startISO)
  sessionPreview.endText = fmtDateTime(times.endISO)
  sessionPreview.payload = buildSessionPayload(times.startISO, times.endISO)
  sessionPreview.show = true
}

function requestSaveSession() {
  if (sessionModal.saving) return
  const times = validateSessionTime()
  if (!times) return
  const { startISO, endISO } = times
  if (!sessionModal.student_exam_nos || sessionModal.student_exam_nos.length === 0) {
    fb.error('请至少选择一名考生')
    return
  }
  const selectedSet = new Set<string>(sessionModal.student_exam_nos)
  const deletedSelected = extraSessionStudents.value.filter((st: any) => selectedSet.has(st.exam_no))
  if (deletedSelected.length) {
    fb.error(`本场名单中有已删除学生（${deletedSelected.map((st: any) => st.name || st.exam_no).join('、')}），请取消勾选后再保存，或先在学生名单中恢复`)
    return
  }
  const disabledSelected = students.value.filter((st: any) => st.status !== 'active' && selectedSet.has(st.exam_no))
  if (disabledSelected.length) {
    fb.error(`本场名单中有已禁用学生（${disabledSelected.map((st: any) => st.name || st.exam_no).join('、')}），请取消勾选后再保存`)
    return
  }
  sessionPreview.students = buildPreviewStudents(selectedSet)
  sessionPreview.startText = fmtDateTime(startISO)
  sessionPreview.endText = fmtDateTime(endISO)
  sessionPreview.payload = buildSessionPayload(startISO, endISO)
  sessionPreview.show = true
}

async function saveSession() {
  if (sessionModal.saving) return
  let payload = sessionPreview.payload
  if (sessionMode.value === 'full') {
    // 新建场次只确定场次信息，考生名单创建后再为该场选择
    const times = validateSessionTime()
    if (!times) return
    payload = {
      exam_id: sessionModal.exam_id,
      room_id: sessionModal.room_id,
      name: sessionModal.name || '',
      start_at: times.startISO,
      end_at: times.endISO,
      student_exam_nos: [],
    }
  }
  if (!payload) return
  const creating = sessionMode.value === 'full'
  sessionModal.saving = true
  try {
    let created: any = null
    if (sessionModal.id) {
      await adminApi('PUT', `/api/admin/sessions/${sessionModal.id}`, payload)
    } else {
      created = await adminApi('POST', '/api/admin/sessions', payload)
    }
    sessionPreview.show = false
    sessionModal.show = false
    await load()
    if (creating && created && (created.status === 'scheduled' || created.status === 'running')) {
      fb.ok('场次已创建，请为这一场选择考生')
      await openSessionStudents(created)
    } else if (creating) {
      fb.ok('场次已创建')
    }
  } catch (err: any) {
    fb.error(err.message || '保存场次失败')
  } finally {
    sessionModal.saving = false
  }
}

async function endSession(ss: any) {
  if (!(await fb.confirm(`确定结束场次“${ss.name}”吗？未提交的草稿将自动转为已提交，之后学生不能再修改。`))) return
  try {
    await adminApi('POST', `/api/admin/sessions/${ss.id}/end`)
    await load()
  } catch (err: any) {
    fb.error(err.message || '操作失败')
  }
}

async function deleteSession(ss: any) {
  if (!(await fb.confirm(`确定删除场次“${ss.name}”吗？此操作不可恢复。`))) return
  try {
    await adminApi('DELETE', `/api/admin/sessions/${ss.id}`)
    await load()
  } catch (err: any) {
    fb.error(err.message || '删除失败')
  }
}

async function extendSession(ss: any) {
  const n = ref(10)
  fb.dialog.create({
    title: `延时“${ss.name}”`,
    content: () =>
      h('div', { style: 'display: flex; align-items: center; gap: 8px; margin-top: 12px; white-space: nowrap' }, [
        h('span', { style: 'flex: none' }, '延长'),
        h(NInputNumber, {
          value: n.value,
          min: 1,
          max: 600,
          style: 'width: 150px',
          'onUpdate:value': (v: number | null) => {
            n.value = v || 0
          },
        }),
        h('span', { style: 'flex: none' }, '分钟'),
      ]),
    positiveText: '确定',
    negativeText: '取消',
    onPositiveClick: async () => {
      const minutesNum = n.value
      if (!minutesNum || minutesNum <= 0) return
      try {
        await adminApi('POST', `/api/admin/sessions/${ss.id}/extend`, { minutes: minutesNum })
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

let refreshTimer: any = null
onMounted(() => {
  load()
  refreshTimer = setInterval(() => {
    if (!sessionModal.show && !centerModal.show) load()
  }, 5000)
})
onBeforeUnmount(() => clearInterval(refreshTimer))
</script>

<style scoped>
.wizard-steps { display: flex; align-items: center; gap: 8px; margin-bottom: 14px; font-size: 13px; color: var(--muted); }
.wizard-steps span { padding: 2px 10px; border-radius: 999px; background: #f1f5f9; }
.wizard-steps span.active { background: var(--primary); color: #fff; }
.wizard-steps em { font-style: normal; color: #cbd5e1; }
.preview-info { display: grid; gap: 4px; font-size: 13px; line-height: 1.7; margin-bottom: 10px; }
.preview-scroll { max-height: 68vh; overflow-y: auto; padding-right: 4px; }
.start-row { display: flex; align-items: center; gap: 12px; margin-bottom: 12px; }
.start-row > label { flex: 0 0 72px; color: var(--muted); }
.student-pick { border: 1px solid var(--line); border-radius: 8px; padding: 8px; max-height: 240px; overflow-y: auto; background: #fff; }
.pick-row { padding: 4px 6px; border-radius: 6px; }
.pick-row:hover { background: #f1f5f9; }
.opt-row { display: flex; align-items: center; gap: 8px; flex-wrap: nowrap; }
.opt-row > .opt-key { flex: 0 0 70px; width: 70px; }
.opt-row > .opt-text { flex: 1 1 160px; min-width: 0; width: auto; }
@media (max-width: 900px) {
  .opt-row { flex-wrap: wrap; }
  .opt-row > .opt-text { flex: 1 1 140px; }
  .start-row { flex-wrap: wrap; }
  .start-row > label { flex: 1 1 100%; }
}
</style>

<style>
.login-slips { display: none; }
@media print {
  body.printing-slips > :not(.login-slips) { display: none !important; }
  body.printing-slips { background: white; margin: 0; }
  .login-slips { display: block; color: #111; font: 11pt/1.6 sans-serif; }
  .login-slips article {
    display: inline-block;
    vertical-align: top;
    width: 49%;
    padding: 5mm;
    border: 1px dashed #555;
    box-sizing: border-box;
    break-inside: avoid;
    overflow-wrap: anywhere;
  }
  .login-slips .code { font: bold 15pt monospace; letter-spacing: 1pt; }
}
</style>

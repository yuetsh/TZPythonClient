<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <div class="panel-title-row">
        <h3>学生名单 <span class="muted" style="font-weight: 400; font-size: 13px">共 {{ students.length }} 人</span></h3>
        <div class="actions">
          <n-button size="small" type="primary" @click="openAdd">新增学生</n-button>
          <n-button size="small" @click="openCenterModal('student')">从数据中心拉取</n-button>
          <n-button size="small" @click="openCenterModal('teacher')">拉取教师名单</n-button>
          <n-button size="small" @click="showImport = !showImport">导入名单（CSV / JSON）</n-button>
          <n-button size="small" type="error" secondary @click="openClearStudents">清空学生数据</n-button>
        </div>
      </div>

      <!-- 导入面板 -->
      <div v-if="showImport" class="import-box">
        <n-upload
          :default-upload="false"
          :show-file-list="false"
          :file-list="uploadFiles"
          :disabled="importing"
          accept=".csv,.json,text/csv,application/json"
          @change="onUploadChange"
        >
          <n-upload-dragger>
            <template v-if="pickedFile">
              <div class="drop-icon file-ok">✓</div>
              <div class="drop-main">
                <div class="drop-title">{{ pickedFile.name }}</div>
                <div class="drop-sub">{{ fmtFileSize(pickedFile.size) }}｜点击可重新选择，或拖入其他文件</div>
              </div>
            </template>
            <template v-else>
              <div class="drop-icon">⇪</div>
              <div class="drop-main">
                <div class="drop-title">点击选择文件，或将文件拖拽到这里</div>
                <div class="drop-sub">支持 CSV / JSON，单个学生名单文件</div>
              </div>
            </template>
          </n-upload-dragger>
        </n-upload>
        <div class="import-actions">
          <n-checkbox v-model:checked="importReplace">清空原有学生后再导入</n-checkbox>
          <div class="row" style="gap: 8px">
            <n-button v-if="pickedFile" size="small" @click="clearFile">移除文件</n-button>
            <n-button type="primary" :loading="importing" :disabled="!pickedFile" @click="startImport">
              {{ importing ? '导入中…' : '开始导入' }}
            </n-button>
          </div>
        </div>
        <div v-if="importResult" style="margin-top: 10px">
          <n-alert type="success" :bordered="false" :show-icon="false">
            成功导入 {{ importResult.imported }} 条
          </n-alert>
          <n-alert v-if="importResult.errors && importResult.errors.length" type="warning" :bordered="false" style="margin-top: 8px">
            <div v-for="(e, i) in importResult.errors" :key="i">{{ e }}</div>
          </n-alert>
        </div>
      </div>

      <!-- 筛选 -->
      <div class="toolbar" style="margin-top: 12px">
        <n-input v-model:value="q" placeholder="搜索学校 / 准考证号 / 姓名" style="width: 240px" @keyup.enter="loadStudents" />
        <n-select v-model:value="filterClass" :options="filterClassOptions" style="width: 170px" @change="loadStudents" />
        <n-select v-model:value="filterRoom" :options="filterRoomOptions" style="width: 170px" @change="loadStudents" />
        <n-button size="small" @click="loadStudents">查询</n-button>
        <span class="grow"></span>
        <n-button size="small" @click="loadAll">刷新</n-button>
      </div>

      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>学校</th><th>班级</th><th>姓名</th><th>准考证号</th><th>机房</th><th>状态</th><th>更新时间</th><th style="width: 210px">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="s in students" :key="s.exam_no">
              <td>{{ s.school || '-' }}</td>
              <td>{{ s.class_name || '-' }}</td>
              <td>{{ s.name }}</td>
              <td class="mono">{{ s.exam_no }}</td>
              <td>{{ s.room_name || '-' }}</td>
              <td><n-tag size="small" :type="s.status === 'active' ? 'success' : 'error'" round :bordered="false">{{ s.status === 'active' ? '正常' : '禁用' }}</n-tag></td>
              <td class="muted" style="font-size: 12px">{{ fmtDateTime(s.updated_at) }}</td>
              <td>
                <div class="actions">
                  <n-button size="small" @click="openEdit(s)">编辑</n-button>
                  <n-button size="small" type="error" secondary @click="remove(s)">删除</n-button>
                </div>
              </td>
            </tr>
            <tr v-if="students.length === 0"><td colspan="8" class="empty">暂无学生，请点击“导入名单”或“新增学生”</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- 从数据中心拉取学生/教师名单（无外网时切换为本地名单上传） -->
    <n-modal v-model:show="centerModal.show" preset="card" :title="centerModal.netState === 'offline' ? `上传本地${centerKindLabel}` : `从数据中心拉取${centerKindLabel}`" :mask-closable="!centerModal.pullingId && !centerModal.uploading" style="max-width: 780px; width: calc(100% - 32px)">
      <div class="row" style="margin-bottom: 10px; align-items: center; flex-wrap: wrap">
        <span class="badge" :class="centerNetBadgeClass">{{ centerNetBadgeText }}</span>
        <span style="flex: 1"></span>
        <n-button size="small" :loading="centerModal.loading" :disabled="!!centerModal.pullingId || centerModal.uploading" @click="loadCenterRosters">刷新</n-button>
      </div>
      <n-alert v-if="centerModal.error" type="error" :bordered="false" style="margin-bottom: 12px">{{ centerModal.error }}</n-alert>

      <template v-if="centerModal.netState === 'offline'">
        <div class="muted" style="font-size: 13px; line-height: 1.8; padding: 4px 0 10px">
          当前未连接外网，已切换为本地名单上传模式。请选择本机 {{ centerKindLabel }}文件（<b>.csv</b> 或 <b>.json</b>，≤ 10 MB）导入。
        </div>
        <n-upload
          :default-upload="false"
          :show-file-list="false"
          :file-list="centerUploadFiles"
          :disabled="centerModal.uploading"
          accept=".csv,.json,text/csv,application/json"
          @change="onCenterPickFile"
        >
          <n-upload-dragger>
            <template v-if="centerPickedFile">
              <div class="drop-icon file-ok">✓</div>
              <div class="drop-main">
                <div class="drop-title">{{ centerPickedFile.name }}</div>
                <div class="drop-sub">{{ fmtFileSize(centerPickedFile.size) }}｜点击可重新选择，或拖入其他文件</div>
              </div>
            </template>
            <template v-else>
              <div class="drop-icon">⇪</div>
              <div class="drop-main">
                <div class="drop-title">点击选择本地{{ centerKindLabel }}文件，或将文件拖拽到这里</div>
                <div class="drop-sub">支持 CSV / JSON，单个文件 ≤ 10 MB</div>
              </div>
            </template>
          </n-upload-dragger>
        </n-upload>
        <div v-if="centerImportResult" style="margin-top: 10px">
          <n-alert type="success" :bordered="false" :show-icon="false">
            成功导入 {{ centerImportResult.imported }} 条
          </n-alert>
          <n-alert v-if="centerImportResult.errors && centerImportResult.errors.length" type="warning" :bordered="false" style="margin-top: 8px">
            <div v-for="(e, i) in centerImportResult.errors" :key="i">{{ e }}</div>
          </n-alert>
        </div>
      </template>
      <template v-else>
        <div class="muted" style="font-size: 13px; margin-bottom: 10px">
          <template v-if="centerModal.kind === 'teacher'">
            教师名单由数据中心「教师名单库」统一维护，各学校任课老师也参加考试，导入后班级为「教师」且不预先指定机房；没有外网时也可上传本地名单文件。
          </template>
          <template v-else>
            名单由数据中心「学生名单库」统一维护，导入后学生不预先指定机房；没有外网时也可上传本地名单文件。
          </template>
        </div>
        <div class="table-wrap">
          <table>
            <thead><tr><th>名称</th><th>文件名</th><th>大小</th><th>更新时间</th><th style="width: 100px">操作</th></tr></thead>
            <tbody>
              <tr v-for="r in centerModal.rosters" :key="r.id">
                <td><strong>{{ r.title }}</strong></td>
                <td class="muted break">{{ r.filename }}</td>
                <td class="muted" style="white-space: nowrap">{{ fmtFileSize(r.size) }}</td>
                <td class="muted" style="font-size: 12px; white-space: nowrap">{{ fmtDateTime(r.updated_at) }}</td>
                <td>
                  <n-button size="small" type="primary" :loading="centerModal.pullingId === r.id" :disabled="!!centerModal.pullingId || centerModal.uploading" @click="pullCenterRoster(r)">拉取</n-button>
                </td>
              </tr>
              <tr v-if="centerModal.loading"><td colspan="5" class="empty">正在检测外网并拉取名单列表…</td></tr>
              <tr v-else-if="centerModal.netState === 'failed'"><td colspan="5" class="empty">连接数据中心失败，可点击“刷新”重试，或直接上传本地名单文件</td></tr>
              <tr v-else-if="centerModal.rosters.length === 0"><td colspan="5" class="empty">数据中心{{ centerModal.kind === 'teacher' ? '教师名单库' : '学生名单库' }}暂无名单，可上传本地名单文件导入</td></tr>
            </tbody>
          </table>
        </div>
      </template>

      <div class="row" style="margin-top: 12px; align-items: center">
        <n-checkbox v-model:checked="centerModal.replace" :disabled="!!centerModal.pullingId || centerModal.uploading">清空原有学生后再导入</n-checkbox>
        <span class="muted" style="font-size: 12px">{{ centerModal.kind === 'teacher' ? '教师名单未填班级时统一归入「教师」班级，不预先指定机房' : '名单通常不含机房信息，导入后学生不预先指定机房' }}</span>
      </div>
      <div class="row" style="justify-content: flex-end; margin-top: 14px; align-items: center">
        <template v-if="centerModal.netState === 'offline'">
          <n-button v-if="centerPickedFile" :disabled="centerModal.uploading" @click="clearCenterPickedFile">移除文件</n-button>
          <n-button type="primary" :loading="centerModal.uploading" :disabled="!centerPickedFile || centerModal.uploading" @click="uploadCenterLocal">
            {{ centerModal.uploading ? '导入中…' : '开始导入' }}
          </n-button>
        </template>
        <template v-else>
          <input ref="centerUploadInput" type="file" accept=".csv,.json,text/csv,application/json" style="display: none" @change="onCenterUploadFile" />
          <n-button :loading="centerModal.uploading" :disabled="centerModal.loading || !!centerModal.pullingId || centerModal.uploading" @click="triggerCenterUpload">{{ centerModal.uploading ? '上传中…' : '上传本地名单' }}</n-button>
        </template>
        <span style="flex: 1"></span>
        <n-button :disabled="!!centerModal.pullingId || centerModal.uploading" @click="centerModal.show = false">关闭</n-button>
      </div>
    </n-modal>

    <n-modal v-model:show="showClearStudents" preset="card" title="清空学生数据" style="max-width: 520px; width: calc(100% - 32px)">
      <n-alert type="error" :bordered="false" style="margin-bottom: 12px">
        此操作不可恢复！将清空全部学生名单、班级、机房及学生会话；试卷、提交成绩、上传图片、上报日志与配置会保留。
      </n-alert>
      <div class="form-hint" style="margin-bottom: 8px">请输入「清空学生数据」以确认：</div>
      <n-input v-model:value="clearStudentsConfirm" placeholder="清空学生数据" autocomplete="off" />
      <template #footer>
        <div class="modal-foot">
          <n-button :disabled="clearStudentsBusy" @click="showClearStudents = false">取消</n-button>
          <n-button type="error" :loading="clearStudentsBusy" :disabled="clearStudentsBusy || clearStudentsConfirm.trim() !== '清空学生数据'" @click="doClearStudents">
            {{ clearStudentsBusy ? '清空中…' : '确认清空学生数据' }}
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- 新增/编辑弹窗 -->
    <n-modal
      v-model:show="showEdit"
      preset="card"
      :title="editForm.isNew ? '新增学生' : '编辑学生'"
      style="max-width: 600px; width: calc(100% - 32px)"
    >
      <div class="form-row">
        <label>准考证号</label>
        <div class="ctl"><n-input v-model:value="editForm.exam_no" :disabled="!editForm.isNew" :maxlength="64" /></div>
      </div>
      <div class="form-row">
        <label>学校</label>
        <div class="ctl"><n-input v-model:value="editForm.school" :maxlength="100" placeholder="如：台州市第一职业技术学校" /></div>
      </div>
      <div class="form-row">
        <label>姓名</label>
        <div class="ctl"><n-input v-model:value="editForm.name" :maxlength="64" /></div>
      </div>
      <div class="form-row">
        <label>班级</label>
        <div class="ctl"><n-select v-model:value="editForm.class_id" :options="editClassOptions" /></div>
      </div>
      <div class="form-row">
        <label>机房</label>
        <div class="ctl"><n-select v-model:value="editForm.room_id" :options="editRoomOptions" /></div>
      </div>
      <div class="form-row" v-if="!editForm.isNew">
        <label>状态</label>
        <div class="ctl"><n-select v-model:value="editForm.status" :options="statusOptions" /></div>
      </div>
      <n-alert v-if="editError" type="error" :bordered="false">{{ editError }}</n-alert>
      <template #footer>
        <div class="modal-foot">
          <n-button @click="showEdit = false">取消</n-button>
          <n-button type="primary" :loading="saving" :disabled="saving" @click="saveStudent">{{ saving ? '保存中…' : '保存' }}</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, onMounted } from 'vue'
import type { UploadFileInfo } from 'naive-ui'
import { adminApi, fmtDateTime } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()

const error = ref('')
const students = ref<any[]>([])
const classes = ref<any[]>([])
const rooms = ref<any[]>([])
const q = ref('')
const filterSchool = ref('')
const filterClass = ref('')
const filterRoom = ref('')
const schoolList = ref<string[]>([])
const machineSchool = ref('')
let schoolDefaultDone = false

const showImport = ref(false)
const uploadFiles = ref<UploadFileInfo[]>([])
const pickedFile = ref<File | null>(null)
const importReplace = ref(false)
const importing = ref(false)
const importResult = ref<any>(null)

const showClearStudents = ref(false)
const clearStudentsConfirm = ref('')
const clearStudentsBusy = ref(false)

const centerModal = reactive({
  show: false,
  kind: 'student' as 'student' | 'teacher',
  loading: false,
  error: '',
  netState: 'checking' as 'checking' | 'online' | 'offline' | 'failed',
  rosters: [] as any[],
  pullingId: '',
  uploading: false,
  replace: false,
})
const centerUploadInput = ref<HTMLInputElement | null>(null)
const centerPickedFile = ref<File | null>(null)
const centerUploadFiles = ref<UploadFileInfo[]>([])
const centerImportResult = ref<any>(null)
const centerKindLabel = computed(() => (centerModal.kind === 'teacher' ? '教师名单' : '学生名单'))
const centerNetBadgeClass = computed(() => {
  if (centerModal.netState === 'online') return 'ok'
  if (centerModal.netState === 'offline' || centerModal.netState === 'failed') return 'err'
  return 'info'
})
const centerNetBadgeText = computed(() => {
  switch (centerModal.netState) {
    case 'checking':
      return '正在检测外网连接…'
    case 'online':
      return `已连接外网，数据中心共有 ${centerModal.rosters.length} 份${centerKindLabel.value}可拉取`
    case 'offline':
      return '未连接外网，已切换为本地名单上传模式'
    case 'failed':
      return `外网已连接，但拉取数据中心${centerKindLabel.value}失败`
  }
  return ''
})

const showEdit = ref(false)
const saving = ref(false)
const editError = ref('')
const editForm = reactive({ exam_no: '', school: '', name: '', class_id: '', room_id: '', status: 'active', isNew: true })

const filterClassOptions = computed(() => [
  { label: '全部班级', value: '' },
  ...classes.value.map((c) => ({ label: c.name, value: c.id })),
])
const filterRoomOptions = computed(() => [
  { label: '全部机房', value: '' },
  ...rooms.value.map((r) => ({ label: r.name, value: r.id })),
])
const editClassOptions = computed(() => [
  { label: '不指定', value: '' },
  ...classes.value.map((c) => ({ label: c.name, value: c.id })),
])
const editRoomOptions = computed(() => [
  { label: '不指定', value: '' },
  ...rooms.value.map((r) => ({ label: r.name, value: r.id })),
])
const statusOptions = [
  { label: '正常', value: 'active' },
  { label: '禁用（不能登录）', value: 'disabled' },
]

async function loadStudents() {
  try {
    const params = new URLSearchParams()
    if (q.value) params.set('q', q.value)
    if (filterSchool.value) params.set('school', filterSchool.value)
    if (filterClass.value) params.set('class_id', filterClass.value)
    if (filterRoom.value) params.set('room_id', filterRoom.value)
    students.value = await adminApi<any[]>('GET', '/api/admin/students?' + params.toString())
    error.value = ''
  } catch (e: any) {
    error.value = e.message || '加载失败'
  }
}

async function loadOrg() {
  try {
    const params = new URLSearchParams()
    if (filterSchool.value) params.set('school', filterSchool.value)
    const suffix = params.toString() ? '?' + params.toString() : ''
    const [cs, rs, opts] = await Promise.all([
      adminApi<any[]>('GET', '/api/admin/classes' + suffix),
      adminApi<any[]>('GET', '/api/admin/rooms' + suffix),
      adminApi<any>('GET', '/api/admin/machine/options'),
    ])
    classes.value = cs
    rooms.value = rs
    if (opts) {
      schoolList.value = Array.isArray(opts.schools) ? opts.schools : []
      machineSchool.value = (opts.school || '').trim()
    }
  } catch (e) {
    /* ignore */
  }
}

async function loadAll() {
  await loadOrg()
  if (!schoolDefaultDone) {
    schoolDefaultDone = true
    if (machineSchool.value && filterSchool.value !== machineSchool.value) {
      filterSchool.value = machineSchool.value
      await loadOrg()
      await loadStudents()
      if (!students.value.length) {
        filterSchool.value = ''
        await loadOrg()
        await loadStudents()
      }
      return
    }
  }
  await loadStudents()
  await loadOrg()
}

function onUploadChange(options: { fileList: UploadFileInfo[] }) {
  const last = options.fileList.length ? options.fileList[options.fileList.length - 1] : null
  const raw = last?.file || null
  if (!raw) {
    uploadFiles.value = []
    pickedFile.value = null
    return
  }
  if (!/\.(csv|json)$/i.test(raw.name)) {
    fb.warn('请选择 .csv 或 .json 文件')
    uploadFiles.value = []
    pickedFile.value = null
    return
  }
  uploadFiles.value = last ? [last] : []
  pickedFile.value = raw
  importResult.value = null
}

function clearFile() {
  uploadFiles.value = []
  pickedFile.value = null
  importResult.value = null
}

function fmtFileSize(n: number) {
  if (n < 1024) return n + ' B'
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB'
  return (n / 1024 / 1024).toFixed(1) + ' MB'
}

async function startImport() {
  if (!pickedFile.value) {
    fb.warn('请先选择 CSV 或 JSON 文件')
    return
  }
  importing.value = true
  importResult.value = null
  try {
    const fd = new FormData()
    fd.append('file', pickedFile.value)
    fd.append('replace', importReplace.value ? '1' : '0')
    const res = await adminApi<any>('POST', '/api/admin/students/import', fd)
    importResult.value = res
    await loadAll()
  } catch (e: any) {
    fb.error('导入失败：' + (e.message || '未知错误'))
  } finally {
    importing.value = false
  }
}

function openClearStudents() {
  clearStudentsConfirm.value = ''
  showClearStudents.value = true
}

async function openCenterModal(kind: 'student' | 'teacher' = 'student') {
  centerModal.kind = kind
  centerModal.show = true
  centerModal.rosters = []
  centerModal.error = ''
  centerPickedFile.value = null
  centerUploadFiles.value = []
  centerImportResult.value = null
  await loadCenterRosters()
}

async function loadCenterRosters() {
  if (centerModal.loading) return
  centerModal.loading = true
  centerModal.error = ''
  centerModal.netState = 'checking'
  try {
    let online = false
    try {
      const st = await adminApi<any>('GET', '/api/admin/network/status')
      online = !!st.online
    } catch (e: any) {
      online = false
    }
    if (!online) {
      centerModal.rosters = []
      centerModal.netState = 'offline'
      return
    }
    try {
      const list = await adminApi<any[]>('GET', '/api/admin/students/center?kind=' + encodeURIComponent(centerModal.kind))
      centerModal.rosters = Array.isArray(list) ? list : []
      centerModal.netState = 'online'
    } catch (e: any) {
      centerModal.rosters = []
      centerModal.netState = 'failed'
      centerModal.error = e.message || `拉取数据中心${centerKindLabel.value}失败`
    }
  } finally {
    centerModal.loading = false
  }
}

function rosterResultText(res: any) {
  const n = Number(res && res.imported) || 0
  const errCount = Array.isArray(res && res.errors) ? res.errors.length : 0
  return `${n} 条` + (errCount ? `（${errCount} 条被跳过）` : '')
}

async function pullCenterRoster(r: any) {
  if (centerModal.pullingId || centerModal.uploading) return
  centerModal.pullingId = r.id
  centerModal.error = ''
  try {
    const res = await adminApi<any>('POST', '/api/admin/students/import-center', { id: r.id, kind: centerModal.kind, replace: centerModal.replace })
    centerModal.show = false
    await loadAll()
    fb.ok(`已从数据中心导入「${r.title}」：成功导入 ${rosterResultText(res)}`)
  } catch (e: any) {
    centerModal.error = `拉取${centerKindLabel.value}失败：` + (e.message || '未知错误')
  } finally {
    centerModal.pullingId = ''
  }
}

function triggerCenterUpload() {
  if (centerModal.uploading || centerModal.pullingId) return
  if (centerUploadInput.value) {
    centerUploadInput.value.value = ''
    centerUploadInput.value.click()
  }
}

async function onCenterUploadFile(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files && input.files[0]
  if (!f) return
  try {
    await uploadCenterFile(f)
  } finally {
    input.value = ''
  }
}

function onCenterPickFile(options: { fileList: UploadFileInfo[] }) {
  const last = options.fileList.length ? options.fileList[options.fileList.length - 1] : null
  const raw = last?.file || null
  if (!raw) {
    centerUploadFiles.value = []
    centerPickedFile.value = null
    return
  }
  if (!/\.(csv|json)$/i.test(raw.name)) {
    fb.warn('请选择 .csv 或 .json 文件')
    centerUploadFiles.value = []
    centerPickedFile.value = null
    return
  }
  centerUploadFiles.value = last ? [last] : []
  centerPickedFile.value = raw
  centerImportResult.value = null
}

function clearCenterPickedFile() {
  centerUploadFiles.value = []
  centerPickedFile.value = null
  centerImportResult.value = null
}

async function uploadCenterLocal() {
  if (!centerPickedFile.value || centerModal.uploading) return
  await uploadCenterFile(centerPickedFile.value, true)
}

async function uploadCenterFile(f: File, keepOpen = false) {
  centerModal.uploading = true
  centerModal.error = ''
  try {
    const fd = new FormData()
    fd.append('file', f, f.name)
    fd.append('kind', centerModal.kind)
    fd.append('replace', centerModal.replace ? '1' : '0')
    const res = await adminApi<any>('POST', '/api/admin/students/import', fd)
    await loadAll()
    if (keepOpen) {
      centerImportResult.value = res
      clearCenterPickedFileKeepResult()
    } else {
      centerModal.show = false
      clearCenterPickedFile()
      fb.ok(`已上传本地${centerKindLabel.value}「${f.name}」：成功导入 ${rosterResultText(res)}`)
    }
  } catch (e: any) {
    centerModal.error = `上传本地${centerKindLabel.value}失败：` + (e.message || '未知错误')
  } finally {
    centerModal.uploading = false
  }
}

function clearCenterPickedFileKeepResult() {
  centerUploadFiles.value = []
  centerPickedFile.value = null
}

async function doClearStudents() {
  if (clearStudentsConfirm.value.trim() !== '清空学生数据') return
  clearStudentsBusy.value = true
  try {
    const res = await adminApi<any>('POST', '/api/admin/clear-students', { confirm: 'CLEAR_STUDENTS' })
    showClearStudents.value = false
    clearStudentsConfirm.value = ''
    q.value = ''
    filterClass.value = ''
    filterRoom.value = ''
    await loadAll()
    fb.dialog.success({
      title: '已清空学生数据',
      content: `学生 ${res.students}、班级 ${res.classes}、机房 ${res.rooms}、学生会话 ${res.student_sessions} 已清空。`,
      positiveText: '知道了',
    })
  } catch (e: any) {
    fb.error(e.message || '清空失败')
  } finally {
    clearStudentsBusy.value = false
  }
}

function openAdd() {
  editError.value = ''
  Object.assign(editForm, { exam_no: '', school: '', name: '', class_id: '', room_id: '', status: 'active', isNew: true })
  showEdit.value = true
}

function openEdit(s: any) {
  editError.value = ''
  Object.assign(editForm, { exam_no: s.exam_no, school: s.school || '', name: s.name, class_id: s.class_id || '', room_id: s.room_id || '', status: s.status || 'active', isNew: false })
  showEdit.value = true
}

async function saveStudent() {
  if (saving.value) return
  editError.value = ''
  if (!editForm.exam_no || !editForm.name) {
    editError.value = '准考证号和姓名不能为空'
    return
  }
  saving.value = true
  try {
    await adminApi('POST', '/api/admin/students', {
      exam_no: editForm.exam_no,
      school: editForm.school,
      name: editForm.name,
      class_id: editForm.class_id,
      room_id: editForm.room_id,
      status: editForm.status,
    })
    showEdit.value = false
    await loadAll()
  } catch (e: any) {
    editError.value = e.message || '保存失败'
  } finally {
    saving.value = false
  }
}

async function remove(s: any) {
  if (!(await fb.confirm(`确定删除学生 ${s.exam_no}（${s.name}）吗？`))) return
  try {
    await adminApi('DELETE', `/api/admin/students/${encodeURIComponent(s.exam_no)}`)
    fb.ok('已删除')
    await loadStudents()
  } catch (e: any) {
    fb.error(e.message || '删除失败')
  }
}

onMounted(loadAll)
</script>

<style scoped>
.import-box { background: #f8fafc; border: 1px dashed #cbd5e1; border-radius: 10px; padding: 12px 14px; }
.import-box :deep(.n-upload) { width: 100%; }
.import-box :deep(.n-upload-dragger) { padding: 12px 16px; }
.drop-icon {
  flex: none;
  width: 40px;
  height: 40px;
  border-radius: 10px;
  background: #eff6ff;
  color: var(--primary);
  font-size: 20px;
  font-weight: 700;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  vertical-align: middle;
}
.drop-icon.file-ok { background: #dcfce7; color: #16a34a; margin-right: 12px; }
.drop-main { display: inline-block; vertical-align: middle; text-align: left; max-width: calc(100% - 60px); }
.drop-title { font-size: 14px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.drop-sub { font-size: 12px; color: var(--muted); margin-top: 2px; }
.import-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 10px;
}
</style>

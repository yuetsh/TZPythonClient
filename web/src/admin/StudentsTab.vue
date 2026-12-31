<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <div class="panel-title-row">
        <h3>学生名单 <span class="muted" style="font-weight: 400; font-size: 13px">共 {{ students.length }} 人</span></h3>
        <div class="actions">
          <n-button size="small" type="primary" @click="openAdd">新增学生</n-button>
          <n-button size="small" @click="showImport = !showImport">导入名单（CSV / JSON）</n-button>
          <n-button size="small" @click="downloadSheet">下载密码单 CSV</n-button>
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
            成功导入 {{ importResult.imported }} 条<span v-if="sheet.length">，已生成 {{ sheet.length }} 条账号密码，请点击上方“下载密码单 CSV”保存（明文密码只显示这一次）。</span>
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
                  <n-button size="small" @click="resetPw(s)">重置密码</n-button>
                  <n-button size="small" type="error" secondary @click="remove(s)">删除</n-button>
                </div>
              </td>
            </tr>
            <tr v-if="students.length === 0"><td colspan="8" class="empty">暂无学生，请点击“导入名单”或“新增学生”</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- 最近生成的密码单 -->
    <div v-if="sheet.length" class="panel">
      <div class="panel-title-row">
        <h3>最近生成的初始密码（仅本次保存，请尽快下载）</h3>
        <n-button size="small" type="primary" @click="downloadSheet">下载密码单 CSV</n-button>
      </div>
      <div class="table-wrap" style="max-height: 280px; overflow-y: auto">
        <table>
          <thead><tr><th>学校</th><th>班级</th><th>姓名</th><th>准考证号</th><th>机房</th><th>密码</th></tr></thead>
          <tbody>
            <tr v-for="c in sheet" :key="c.exam_no + c.password">
              <td>{{ c.school || '-' }}</td><td>{{ c.class_name || '-' }}</td><td>{{ c.name }}</td><td class="mono">{{ c.exam_no }}</td><td>{{ c.room_name || '-' }}</td><td class="mono"><strong>{{ c.password }}</strong></td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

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
      <div class="form-row" v-if="editForm.isNew">
        <label>初始密码</label>
        <div class="ctl"><n-input v-model:value="editForm.password" placeholder="留空则默认使用准考证号" /></div>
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
import { downloadCSV } from '../shared/csv'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()

const error = ref('')
const students = ref<any[]>([])
const classes = ref<any[]>([])
const rooms = ref<any[]>([])
const q = ref('')
const filterClass = ref('')
const filterRoom = ref('')
const sheet = ref<any[]>([])

const showImport = ref(false)
const uploadFiles = ref<UploadFileInfo[]>([])
const pickedFile = ref<File | null>(null)
const importReplace = ref(false)
const importing = ref(false)
const importResult = ref<any>(null)

const showClearStudents = ref(false)
const clearStudentsConfirm = ref('')
const clearStudentsBusy = ref(false)

const showEdit = ref(false)
const saving = ref(false)
const editError = ref('')
const editForm = reactive({ exam_no: '', school: '', name: '', class_id: '', room_id: '', password: '', status: 'active', isNew: true })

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
    const [cs, rs] = await Promise.all([adminApi<any[]>('GET', '/api/admin/classes'), adminApi<any[]>('GET', '/api/admin/rooms')])
    classes.value = cs
    rooms.value = rs
  } catch (e) {
    /* ignore */
  }
}

async function loadAll() {
  await Promise.all([loadStudents(), loadOrg()])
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
    if (res.sheet && res.sheet.length) {
      // 保留已有密码单，追加本次生成的（同一准考证号保留最新的）
      const map = new Map<string, any>()
      for (const c of sheet.value) map.set(c.exam_no, c)
      for (const c of res.sheet) map.set(c.exam_no, c)
      sheet.value = Array.from(map.values())
    }
    await loadAll()
  } catch (e: any) {
    fb.error('导入失败：' + (e.message || '未知错误'))
  } finally {
    importing.value = false
  }
}

function downloadSheet() {
  if (sheet.value.length) {
    downloadCSV(
      '学生密码单.csv',
      [['学校', '班级', '姓名', '准考证号', '机房', '密码'], ...sheet.value.map((c) => [c.school || '', c.class_name || '', c.name, c.exam_no, c.room_name || '', c.password])],
    )
  } else {
    window.location.href = '/api/admin/students/password-sheet'
  }
}

function openClearStudents() {
  clearStudentsConfirm.value = ''
  showClearStudents.value = true
}

async function doClearStudents() {
  if (clearStudentsConfirm.value.trim() !== '清空学生数据') return
  clearStudentsBusy.value = true
  try {
    const res = await adminApi<any>('POST', '/api/admin/clear-students', { confirm: 'CLEAR_STUDENTS' })
    showClearStudents.value = false
    clearStudentsConfirm.value = ''
    sheet.value = []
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
  Object.assign(editForm, { exam_no: '', school: '', name: '', class_id: '', room_id: '', password: '', status: 'active', isNew: true })
  showEdit.value = true
}

function openEdit(s: any) {
  editError.value = ''
  Object.assign(editForm, { exam_no: s.exam_no, school: s.school || '', name: s.name, class_id: s.class_id || '', room_id: s.room_id || '', password: '', status: s.status || 'active', isNew: false })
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
    const res = await adminApi<any>('POST', '/api/admin/students', {
      exam_no: editForm.exam_no,
      school: editForm.school,
      name: editForm.name,
      class_id: editForm.class_id,
      room_id: editForm.room_id,
      password: editForm.isNew ? editForm.password : '',
      status: editForm.status,
    })
    showEdit.value = false
    if (res && res.password) {
      const cls = classes.value.find((c) => c.id === editForm.class_id)?.name || ''
      const room = rooms.value.find((r) => r.id === editForm.room_id)?.name || ''
      sheet.value = [{ exam_no: editForm.exam_no, school: editForm.school, name: editForm.name, class_name: cls, room_name: room, password: res.password }, ...sheet.value.filter((c) => c.exam_no !== editForm.exam_no)]
      fb.ok(`已新增学生 ${editForm.exam_no}（${editForm.name}），初始密码：${res.password}，请及时下载密码单保存。`)
    }
    await loadAll()
  } catch (e: any) {
    editError.value = e.message || '保存失败'
  } finally {
    saving.value = false
  }
}

async function resetPw(s: any) {
  if (!(await fb.confirm(`确定重置 ${s.exam_no}（${s.name}）的密码吗？将重置为默认密码（准考证号）。`))) return
  try {
    const res = await adminApi<any>('POST', '/api/admin/students/reset-password', { exam_no: s.exam_no })
    sheet.value = [{ exam_no: s.exam_no, school: s.school, name: s.name, class_name: s.class_name, room_name: s.room_name, password: res.password }, ...sheet.value.filter((c) => c.exam_no !== s.exam_no)]
    fb.ok(`${s.exam_no}（${s.name}）的密码已重置为：${res.password}，已加入密码单列表，请及时下载保存。`)
  } catch (e: any) {
    fb.error(e.message || '重置失败')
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

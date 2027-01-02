<template>
  <div>
    <div class="panel">
      <div class="panel-title-row">
        <h3>本机房与运行设置</h3>
        <div class="actions" style="display: flex; align-items: center; gap: 10px">
          <n-button size="small" @click="showIdentity = true">从数据中心拉取 / 选择学校机房</n-button>
        </div>
      </div>
      <div class="form-row">
        <label>本机学校</label>
        <div class="ctl" style="max-width: 380px">
          <n-select v-model:value="form.school" :options="schoolOptions" filterable tag placeholder="选择或输入学校名称" />
        </div>
      </div>
      <div class="form-row">
        <label>本机房</label>
        <div class="ctl" style="max-width: 380px">
          <n-select
            v-model:value="form.room_name"
            :options="roomOptions"
            :disabled="!form.school"
            filterable
            tag
            placeholder="选择或输入机房名称"
          />
        </div>
      </div>
      <div class="form-row">
        <label>Python 沙箱</label>
        <div class="ctl">
          <div class="form-hint">
            <span v-if="!info" class="muted">正在查询…</span>
            <span v-else-if="info.python_initializing" class="badge warn">初始化中</span>
            <span v-else-if="info.python_ok" class="badge ok">{{ info.python_path || 'Python' }}</span>
            <span v-else class="badge err">不可用 {{ info.python_error }}</span>
          </div>
        </div>
      </div>
      <n-alert v-if="msg" type="success" :bordered="false" :show-icon="false" style="margin-bottom: 12px">{{ msg }}</n-alert>
      <div class="row">
        <n-button type="primary" :disabled="busy" @click="save">保存设置</n-button>
        <n-button :disabled="busy" @click="backup">立即备份数据库</n-button>
      </div>
    </div>

    <div class="panel">
      <h3>数据迁移（换机继续判分）</h3>
      <n-alert type="info" :bordered="false" style="margin-bottom: 12px">
        在本机导出全部数据，到另一台电脑安装程序并完成首次设置后导入数据包。自动判分完成后，可在“数据中心上报”中上报成绩。
        <br />数据包包含全部学生、班级、机房、试卷、场次、提交与成绩、题干图片，以及本机学校机房、机房绑定与上报配置，请妥善保管。
      </n-alert>
      <div class="row">
        <n-button type="primary" :loading="exportBusy" :disabled="transferBusy" @click="exportData">
          {{ exportBusy ? '正在打包导出…' : '导出全部数据' }}
        </n-button>
        <n-button type="error" secondary :disabled="transferBusy" @click="triggerImport">导入数据</n-button>
        <input ref="transferInput" type="file" accept=".zip,application/zip" style="display: none" @change="onTransferFile" />
      </div>
      <div class="form-hint" style="margin-top: 10px">
        导入会覆盖本机现有的学生、试卷、提交与成绩、图片及上报配置（管理员账号保留），请谨慎操作。
      </div>
    </div>

    <div class="panel">
      <h3>修改管理员密码</h3>
      <div class="form-row">
        <label>原密码</label>
        <div class="ctl" style="max-width: 320px"><n-input v-model:value="pw.old" type="password" show-password-on="click" autocomplete="current-password" /></div>
      </div>
      <div class="form-row">
        <label>新密码</label>
        <div class="ctl" style="max-width: 320px"><n-input v-model:value="pw.n1" type="password" show-password-on="click" autocomplete="new-password" /></div>
      </div>
      <div class="form-row">
        <label>确认新密码</label>
        <div class="ctl" style="max-width: 320px"><n-input v-model:value="pw.n2" type="password" show-password-on="click" autocomplete="new-password" /></div>
      </div>
      <n-alert v-if="pwMsg" :type="pwOk ? 'success' : 'error'" :bordered="false" :show-icon="false" style="margin-bottom: 12px">{{ pwMsg }}</n-alert>
      <n-button type="primary" :disabled="busy" @click="changePw">修改密码</n-button>
    </div>

    <div class="panel">
      <h3>教师账号管理</h3>
      <div class="table-wrap" style="margin-bottom: 12px">
        <table>
          <thead><tr><th style="width: 56px">序号</th><th>用户名</th><th>状态</th><th style="width: 200px">操作</th></tr></thead>
          <tbody>
            <tr v-for="(a, idx) in admins" :key="a.username">
              <td class="muted">{{ idx + 1 }}</td>
              <td>
                <strong>{{ a.username }}</strong>
                <span v-if="me && a.username === me.username" class="badge ok" style="margin-left: 6px">当前登录</span>
              </td>
              <td><span class="badge" :class="a.must_change ? 'warn' : 'ok'">{{ a.must_change ? '首次登录需改密' : '正常' }}</span></td>
              <td>
                <div class="actions">
                  <n-button size="small" :disabled="me && a.username === me.username" @click="resetAdminPw(a.username)">重置密码</n-button>
                  <n-button size="small" type="error" secondary :disabled="me && a.username === me.username" @click="deleteAdmin(a.username)">删除</n-button>
                </div>
              </td>
            </tr>
            <tr v-if="admins.length === 0"><td colspan="4" class="empty">暂无账号</td></tr>
          </tbody>
        </table>
      </div>
      <div class="form-row">
        <label>批量添加账号</label>
        <div class="ctl">
          <n-input v-model:value="batchText" type="textarea" :autosize="{ minRows: 4, maxRows: 8 }" placeholder="每行一个账号：用户名,密码&#10;密码留空自动生成，例如：&#10;teacher01,Teacher@123&#10;teacher02" />
        </div>
      </div>
      <n-alert v-if="created.length" type="success" :bordered="false" style="margin-bottom: 12px">
        <div><strong>本次新增账号（明文密码仅显示一次，请及时记录）：</strong></div>
        <div v-for="c in created" :key="c.username" class="mono">{{ c.username }} / {{ c.password }}</div>
      </n-alert>
      <n-alert v-if="adminErr.length" type="error" :bordered="false" style="margin-bottom: 12px">
        <div v-for="(e, i) in adminErr" :key="i">{{ e }}</div>
      </n-alert>
      <n-button type="primary" :disabled="busy" @click="addAdmins">批量添加教师账号</n-button>
    </div>

    <div class="panel" style="border-color: #fecaca">
      <h3 style="color: var(--err)">危险操作</h3>
      <n-alert type="error" :bordered="false" style="margin-bottom: 12px">
        删除所有数据将清空本机全部数据：班级、机房、学生、试卷、提交与成绩、上传图片、上报日志、审计日志、数据库备份文件、上报配置与绑定、本机学校/机房设置，以及全部教师/管理员账号和密码，且<strong>无法恢复</strong>。删除后将回到首次使用前的全新状态，需要重新在教师机本机初始化管理员账号。
      </n-alert>
      <n-button type="error" :disabled="busy" @click="openClearAll">删除所有数据</n-button>
    </div>

    <n-modal v-model:show="showClear" preset="card" title="删除所有数据" style="max-width: 520px; width: calc(100% - 32px)">
      <n-alert type="error" :bordered="false" style="margin-bottom: 12px">
        此操作不可恢复！将删除本机全部数据（包括管理员账号与密码、上报配置、全部设置和数据库备份），并退出当前登录，恢复到首次使用前的全新状态。
      </n-alert>
      <div class="form-hint" style="margin-bottom: 8px">请输入「删除所有数据」以确认：</div>
      <n-input v-model:value="clearConfirm" placeholder="删除所有数据" autocomplete="off" />
      <template #footer>
        <div class="modal-foot">
          <n-button :disabled="clearBusy" @click="showClear = false">取消</n-button>
          <n-button type="error" :loading="clearBusy" :disabled="clearBusy || clearConfirm.trim() !== '删除所有数据'" @click="doClearAll">
            {{ clearBusy ? '删除中…' : '确认删除所有数据' }}
          </n-button>
        </div>
      </template>
    </n-modal>

    <n-modal v-model:show="showImport" preset="card" title="导入数据（覆盖本机）" style="max-width: 520px; width: calc(100% - 32px)">
      <n-alert type="warning" :bordered="false" style="margin-bottom: 12px">
        导入将覆盖本机现有的学生、班级、机房、试卷、场次、提交与成绩、题干图片，以及上报配置和本机学校机房设置，且<strong>不可撤销</strong>。管理员账号保持不变。
      </n-alert>
      <div class="form-hint" style="margin-bottom: 8px">
        数据包：<strong>{{ importFile?.name }}</strong>
        <template v-if="importFile">（{{ (importFile.size / 1024 / 1024).toFixed(2) }} MB）</template>
      </div>
      <div class="form-hint" style="margin-bottom: 8px">请输入「导入数据」以确认：</div>
      <n-input v-model:value="importConfirm" placeholder="导入数据" autocomplete="off" />
      <template #footer>
        <div class="modal-foot">
          <n-button :disabled="importBusy" @click="showImport = false">取消</n-button>
          <n-button type="error" :loading="importBusy" :disabled="importBusy || importConfirm.trim() !== '导入数据'" @click="doImportData">
            {{ importBusy ? '导入中…' : '确认导入数据' }}
          </n-button>
        </div>
      </template>
    </n-modal>

    <IdentitySetup v-model:show="showIdentity" @saved="onIdentitySaved" />

    <div class="panel" v-if="info">
      <h3>服务器信息</h3>
      <table>
        <tbody>
          <tr><td style="width: 160px">程序</td><td>{{ info.app_name }} v{{ info.version }}</td></tr>
          <tr><td>数据目录</td><td class="mono">{{ info.data_dir }}</td></tr>
          <tr><td>监听端口</td><td>{{ info.port }}</td></tr>
          <tr><td>局域网地址</td><td class="mono">{{ (info.ips || []).join(' , ') }}</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, h, reactive, ref, onMounted, watch } from 'vue'
import { NInput, NInputNumber } from 'naive-ui'
import { adminApi } from '../shared/api'
import { useFeedback } from '../shared/feedback'
import IdentitySetup from './IdentitySetup.vue'

const fb = useFeedback()

defineProps<{ me: any }>()
const emit = defineEmits<{ (e: 'password-changed'): void; (e: 'machine-changed'): void }>()

const localSchools = ref<string[]>([])
const centerSchools = ref<string[]>([])
const centerRooms = ref<{ room_id?: string; school: string; room_name: string }[]>([])
const schoolOptions = computed(() => {
  const set = new Set<string>()
  const base = centerSchools.value.length ? centerSchools.value : localSchools.value
  for (const s of [...base, form.school]) {
    const v = (s || '').trim()
    if (v) set.add(v)
  }
  return [...set].map((v) => ({ label: v, value: v }))
})
const roomOptions = computed(() => {
  const sch = (form.school || '').trim()
  const set = new Set<string>()
  for (const r of centerRooms.value) {
    const name = (r.room_name || '').trim()
    const rsch = (r.school || '').trim()
    if (name && rsch === sch) set.add(name)
  }
  const cur = (form.room_name || '').trim()
  if (cur) set.add(cur)
  return Array.from(set).map((v) => ({ label: v, value: v }))
})
const showIdentity = ref(false)
const transferInput = ref<HTMLInputElement | null>(null)
const exportBusy = ref(false)
const showImport = ref(false)
const importBusy = ref(false)
const importFile = ref<File | null>(null)
const importConfirm = ref('')
const transferBusy = computed(() => exportBusy.value || importBusy.value)
const info = ref<any>(null)
// 预热期间只刷新运行状态，避免重新加载表单覆盖尚未保存的设置。
watch(() => info.value?.python_initializing, (initializing, _, onCleanup) => {
  if (!initializing) return
  const timer = setInterval(async () => {
    try {
      const next = await adminApi<any>('GET', '/api/admin/info')
      if (info.value?.python_initializing) info.value = next
    } catch {
      /* 下次刷新重试 */
    }
  }, 2000)
  onCleanup(() => clearInterval(timer))
})
const admins = ref<any[]>([])
const batchText = ref('')
const created = ref<any[]>([])
const adminErr = ref<string[]>([])
const form = reactive({ school: '', room_id: '', room_name: '', python_path: '' })
const pw = reactive({ old: '', n1: '', n2: '' })
const busy = ref(false)
const msg = ref('')
const pwMsg = ref('')
const pwOk = ref(true)
const showClear = ref(false)
const clearConfirm = ref('')
const clearBusy = ref(false)

async function load() {
  try {
    const [s, inf, as, opts] = await Promise.all([
      adminApi<any>('GET', '/api/admin/settings'),
      adminApi<any>('GET', '/api/admin/info'),
      adminApi<any[]>('GET', '/api/admin/admins'),
      adminApi<any>('GET', '/api/admin/machine/options'),
    ])
    info.value = inf
    centerSchools.value = []
    centerRooms.value = []
    try {
      const d = await adminApi<any>('GET', '/api/admin/report/directory')
      centerSchools.value = Array.isArray(d.schools) ? d.schools : []
      centerRooms.value = Array.isArray(d.rooms) ? d.rooms : []
    } catch (e) {
      /* 拉取失败时回退本机数据 */
    }
    admins.value = as
    localSchools.value = Array.isArray(opts.schools) ? opts.schools : []
    form.school = s.school || ''
    form.room_id = s.room_id || ''
    form.room_name = (inf && inf.room_name) || (opts && opts.room_name) || ''
    form.python_path = s.python_path || ''
  } catch (e: any) {
    fb.error(e.message || '加载失败')
  }
}

async function onIdentitySaved() {
  msg.value = '本机学校与机房已保存'
  await load()
  emit('machine-changed')
}

async function save() {
  if (!form.school.trim() || !form.room_name.trim()) {
    fb.error('本机学校与机房为必填项，请填写后再保存')
    return
  }
  busy.value = true
  msg.value = ''
  try {
    const payload: any = { ...form, room_id: '' }
    await adminApi('POST', '/api/admin/settings', payload)
    // 学校/机房变化后自动向数据中心申请绑定（已绑定同一机房时不重复申请）
    let bindErr = ''
    try {
      const sch = form.school.trim()
      const room = form.room_name.trim()
      const found = centerRooms.value.find((r) => (r.school || '').trim() === sch && (r.room_name || '').trim() === room)
      const st = await adminApi<any>('GET', '/api/admin/report/binding')
      const sameApproved =
        st?.status === 'approved' && st.school === sch && st.room_name === room && (!found?.room_id || !st.room_id || found.room_id === st.room_id)
      const samePending = st?.status === 'pending' && st.school === sch && st.room_name === room
      if (!sameApproved && !samePending) {
        await adminApi('POST', '/api/admin/report/binding', {
          school: sch,
          room_name: room,
          room_id: found?.room_id || '',
        })
      }
    } catch (e: any) {
      bindErr = e?.message || '无法连接数据中心'
    }
    info.value = await adminApi<any>('GET', '/api/admin/info')
    emit('machine-changed')
    msg.value = '设置已保存'
    if (bindErr) fb.warn(`设置已保存，但自动申请机房绑定失败：${bindErr}（可在「数据中心上报」页重试）`)
  } catch (e: any) {
    fb.error(e.message || '保存失败')
  } finally {
    busy.value = false
  }
}

function openClearAll() {
  clearConfirm.value = ''
  showClear.value = true
}

async function doClearAll() {
  if (clearConfirm.value.trim() !== '删除所有数据') return
  clearBusy.value = true
  try {
    const res = await adminApi<any>('POST', '/api/admin/clear-data', { confirm: 'DELETE_ALL' })
    showClear.value = false
    clearConfirm.value = ''
    fb.dialog.success({
      title: '已删除所有数据',
      content: `班级 ${res.classes}、机房 ${res.rooms}、学生 ${res.students}、试卷 ${res.exams}、提交 ${res.submissions}、上传图片 ${res.uploads}、上报日志 ${res.report_logs}、管理员账号 ${res.admins}、数据库备份 ${res.backups} 已清空。即将返回首次初始化页面。`,
      positiveText: '知道了',
      onPositiveClick: () => {
        window.location.reload()
      },
    })
  } catch (e: any) {
    fb.error(e.message || '删除失败')
  } finally {
    clearBusy.value = false
  }
}

async function backup() {
  busy.value = true
  try {
    const res = await adminApi<any>('POST', '/api/admin/settings/backup')
    fb.dialog.success({ title: '备份成功', content: res.path, positiveText: '知道了' })
  } catch (e: any) {
    fb.error(e.message || '备份失败')
  } finally {
    busy.value = false
  }
}

async function exportData() {
  if (transferBusy.value) return
  exportBusy.value = true
  try {
    const resp = await fetch('/api/admin/data/export', { credentials: 'same-origin' })
    if (!resp.ok) {
      let msg = `导出失败（HTTP ${resp.status}）`
      try {
        const j = await resp.json()
        if (j && j.message) msg = j.message
      } catch (e) {
        /* ignore */
      }
      throw new Error(msg)
    }
    const blob = await resp.blob()
    const cd = resp.headers.get('Content-Disposition') || ''
    const m = /filename="?([^";]+)"?/i.exec(cd)
    const filename = m ? m[1] : 'tzpython-data.zip'
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = filename
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
    fb.dialog.success({ title: '导出成功', content: `已下载数据包：${filename}`, positiveText: '知道了' })
  } catch (e: any) {
    fb.error(e.message || '导出失败')
  } finally {
    exportBusy.value = false
  }
}

function triggerImport() {
  if (transferBusy.value) return
  if (transferInput.value) transferInput.value.value = ''
  transferInput.value?.click()
}

function onTransferFile(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files && input.files[0]
  if (!f) return
  if (!/\.zip$/i.test(f.name)) {
    fb.error('请选择本程序导出的 .zip 数据包')
    return
  }
  importFile.value = f
  importConfirm.value = ''
  showImport.value = true
}

async function doImportData() {
  if (importBusy.value || importConfirm.value.trim() !== '导入数据' || !importFile.value) return
  importBusy.value = true
  try {
    const fd = new FormData()
    fd.append('file', importFile.value)
    fd.append('confirm', '导入数据')
    const res = await adminApi<any>('POST', '/api/admin/data/import', fd)
    showImport.value = false
    importFile.value = null
    importConfirm.value = ''
    await load()
    emit('machine-changed')
    fb.dialog.success({
      title: '导入成功',
      content: `已导入：班级 ${res.classes}、机房 ${res.rooms}、学生 ${res.students}、试卷 ${res.exams}、场次 ${res.sessions}、提交 ${res.submissions}、图片 ${res.uploads}。`,
      positiveText: '知道了',
    })
  } catch (e: any) {
    fb.error(e.message || '导入失败')
  } finally {
    importBusy.value = false
  }
}

async function changePw() {
  pwMsg.value = ''
  if (!pw.old || !pw.n1) {
    pwMsg.value = '请填写原密码和新密码'
    pwOk.value = false
    return
  }
  if (pw.n1.length < 6) {
    pwMsg.value = '新密码至少 6 位'
    pwOk.value = false
    return
  }
  if (pw.n1 !== pw.n2) {
    pwMsg.value = '两次输入的新密码不一致'
    pwOk.value = false
    return
  }
  busy.value = true
  try {
    await adminApi('POST', '/api/admin/password', { old_password: pw.old, new_password: pw.n1 })
    pw.old = pw.n1 = pw.n2 = ''
    pwMsg.value = '密码已修改'
    pwOk.value = true
    emit('password-changed')
  } catch (e: any) {
    pwMsg.value = e.message || '修改失败'
    pwOk.value = false
  } finally {
    busy.value = false
  }
}

function parseBatch(text: string): { username: string; password: string }[] {
  const out: { username: string; password: string }[] = []
  const lines = text.split(/\r?\n/)
  for (const raw of lines) {
    const line = raw.trim()
    if (!line || line.startsWith('#')) continue
    const parts = line.split(/[,，\t]+/).map((x) => x.trim())
    if (parts.length === 0 || !parts[0]) continue
    if (/^(用户名|账号|username)$/i.test(parts[0])) continue
    out.push({ username: parts[0], password: parts[1] || '' })
  }
  return out
}

async function loadAdmins() {
  try {
    admins.value = await adminApi<any[]>('GET', '/api/admin/admins')
  } catch (e) {
    /* ignore */
  }
}

async function addAdmins() {
  adminErr.value = []
  const accounts = parseBatch(batchText.value)
  if (accounts.length === 0) {
    adminErr.value = ['请先输入要添加的账号，每行一个：用户名,密码']
    return
  }
  busy.value = true
  try {
    const res = await adminApi<any>('POST', '/api/admin/admins', { accounts })
    created.value = res.created || []
    adminErr.value = res.errors || []
    batchText.value = ''
    await loadAdmins()
  } catch (e: any) {
    adminErr.value = [e.message || '添加失败']
  } finally {
    busy.value = false
  }
}

async function resetAdminPw(username: string) {
  const input = ref('')
  fb.dialog.create({
    title: `重置账号 ${username} 的密码`,
    content: () =>
      h('div', { style: 'margin-top: 12px' }, [
        h('div', { style: 'margin-bottom: 8px; color: #6b7280; font-size: 13px' }, '留空则自动生成 TA+4位数字密码（不区分大小写）'),
        h(NInput, {
          value: input.value,
          placeholder: '新密码（留空自动生成 TA+4位数字密码）',
          'onUpdate:value': (v: string) => {
            input.value = v
          },
        }),
      ]),
    positiveText: '确定',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        const res = await adminApi<any>('POST', '/api/admin/admins/reset-password', { username, password: input.value })
        fb.dialog.success({
          title: '密码已重置',
          content: `账号 ${username} 的新密码：${res.password}（请及时记录，该账号原有会话已失效）`,
          positiveText: '知道了',
        })
      } catch (e: any) {
        fb.error(e.message || '重置失败')
      }
    },
  })
}

async function deleteAdmin(username: string) {
  if (!(await fb.confirm(`确定删除教师账号 ${username} 吗？其现有登录会话将立即失效。`))) return
  try {
    await adminApi('DELETE', `/api/admin/admins/${encodeURIComponent(username)}`)
    created.value = created.value.filter((c) => c.username !== username)
    await loadAdmins()
  } catch (e: any) {
    fb.error(e.message || '删除失败')
  }
}

onMounted(load)
</script>

<template>
  <div>
    <div class="panel">
      <div class="panel-title-row">
        <h3>本机房与运行设置</h3>
        <div class="actions" style="display: flex; align-items: center; gap: 10px">
          <span v-if="netOnline !== null" class="badge" :class="netOnline ? 'ok' : 'err'">
            {{ netOnline ? '已连接外网' : '未连接外网' }}
          </span>
          <n-button size="small" @click="showIdentity = true">从数据中心拉取 / 选择学校机房</n-button>
        </div>
      </div>
      <div class="form-row">
        <label>本机学校</label>
        <div class="ctl" style="max-width: 380px">
          <n-select v-if="netOnline !== false" v-model:value="form.school" :options="schoolOptions" filterable tag placeholder="选择或输入学校名称" />
          <n-input v-else v-model:value="form.school" :maxlength="100" placeholder="请输入学校名称" />
          <div class="form-hint">
            用于数据上报默认学校；{{ netOnline === false ? '当前无网络，可直接手动填写学校与机房' : '联网时可通过右上角按钮从数据中心下拉选择' }}
          </div>
        </div>
      </div>
      <div class="form-row">
        <label>本机房</label>
        <div class="ctl" style="max-width: 380px">
          <n-select
            v-if="netOnline !== false"
            v-model:value="form.room_name"
            :options="roomOptions"
            :disabled="!form.school"
            filterable
            placeholder="从数据中心选择机房"
          />
          <n-input v-else v-model:value="form.room_name" :maxlength="64" placeholder="请输入机房名称" />
        </div>
      </div>
      <div class="form-row">
        <label>机房归属校验</label>
        <div class="ctl"><n-checkbox v-model:checked="form.enforce_room">只允许名单中属于“本机房”的学生登录（名单中未填写机房的学生将被拒绝）</n-checkbox></div>
      </div>
      <div class="form-row">
        <label>Python 路径</label>
        <div class="ctl">
          <n-input v-model:value="form.python_path" placeholder="留空自动使用内嵌 Python 3.8（推荐）" />
          <div class="form-hint">
            当前可用：<span v-if="info && info.python_ok" class="badge ok">正常</span><span v-else class="badge err">不可用 {{ info?.python_error }}</span>
            <span class="mono">{{ info?.python_path }}</span>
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
          <thead><tr><th>用户名</th><th>状态</th><th style="width: 200px">操作</th></tr></thead>
          <tbody>
            <tr v-for="a in admins" :key="a.username">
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
            <tr v-if="admins.length === 0"><td colspan="3" class="empty">暂无账号</td></tr>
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
        删除所有数据将清空全部班级、机房、学生、试卷、提交与成绩、上传图片和上报日志，且<strong>无法恢复</strong>。管理员账号、AI 与上报配置、Python 路径会保留，建议先备份数据库。
      </n-alert>
      <n-button type="error" :disabled="busy" @click="openClearAll">删除所有数据</n-button>
    </div>

    <n-modal v-model:show="showClear" preset="card" title="删除所有数据" style="max-width: 520px; width: calc(100% - 32px)">
      <n-alert type="error" :bordered="false" style="margin-bottom: 12px">
        此操作不可恢复！将删除所有班级、机房、学生、试卷、提交与成绩、上传图片、上报日志和学生会话。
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
import { computed, h, reactive, ref, onMounted } from 'vue'
import { NInput, NInputNumber } from 'naive-ui'
import { adminApi } from '../shared/api'
import { useFeedback } from '../shared/feedback'
import IdentitySetup from './IdentitySetup.vue'

const fb = useFeedback()

defineProps<{ me: any }>()
const emit = defineEmits<{ (e: 'password-changed'): void; (e: 'machine-changed'): void }>()

const rooms = ref<any[]>([])
const localSchools = ref<string[]>([])
const centerSchools = ref<string[]>([])
const centerRooms = ref<{ school: string; room_name: string }[]>([])
const netOnline = ref<boolean | null>(null)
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
  if (centerRooms.value.length) {
    for (const r of centerRooms.value) {
      const name = (r.room_name || '').trim()
      const rsch = (r.school || '').trim()
      if (name && rsch === sch) set.add(name)
    }
  } else {
    for (const r of rooms.value) {
      const name = (r.name || '').trim()
      if (name) set.add(name)
    }
  }
  const cur = (form.room_name || '').trim()
  if (cur) set.add(cur)
  return [{ label: '未设置', value: '' }, ...Array.from(set).map((v) => ({ label: v, value: v }))]
})
const showIdentity = ref(false)
const info = ref<any>(null)
const admins = ref<any[]>([])
const batchText = ref('')
const created = ref<any[]>([])
const adminErr = ref<string[]>([])
const form = reactive({ school: '', room_id: '', room_name: '', enforce_room: false, python_path: '' })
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
    const [s, rs, inf, as, opts, net] = await Promise.all([
      adminApi<any>('GET', '/api/admin/settings'),
      adminApi<any[]>('GET', '/api/admin/rooms'),
      adminApi<any>('GET', '/api/admin/info'),
      adminApi<any[]>('GET', '/api/admin/admins'),
      adminApi<any>('GET', '/api/admin/machine/options'),
      adminApi<any>('GET', '/api/admin/network/status').catch(() => null),
    ])
    if (net) netOnline.value = !!net.online
    centerSchools.value = []
    centerRooms.value = []
    if (netOnline.value) {
      try {
        const d = await adminApi<any>('GET', '/api/admin/report/directory')
        centerSchools.value = Array.isArray(d.schools) ? d.schools : []
        centerRooms.value = Array.isArray(d.rooms) ? d.rooms : []
      } catch (e) {
        /* 拉取失败时回退本机数据 */
      }
    }
    rooms.value = rs
    info.value = inf
    admins.value = as
    localSchools.value = Array.isArray(opts.schools) ? opts.schools : []
    form.school = s.school || ''
    form.room_id = s.room_id || ''
    form.room_name = (inf && inf.room_name) || (opts && opts.room_name) || ''
    form.enforce_room = !!s.enforce_room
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
  busy.value = true
  msg.value = ''
  try {
    const payload: any = { ...form, room_id: '' }
    await adminApi('POST', '/api/admin/settings', payload)
    info.value = await adminApi<any>('GET', '/api/admin/info')
    emit('machine-changed')
    msg.value = '设置已保存'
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
    await load()
    fb.dialog.success({
      title: '已删除所有数据',
      content: `班级 ${res.classes}、机房 ${res.rooms}、学生 ${res.students}、试卷 ${res.exams}、提交 ${res.submissions}、上传图片 ${res.uploads}、上报日志 ${res.report_logs} 已清空。`,
      positiveText: '知道了',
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
        h('div', { style: 'margin-bottom: 8px; color: #6b7280; font-size: 13px' }, '留空则自动生成随机密码'),
        h(NInput, {
          value: input.value,
          placeholder: '新密码（留空自动生成）',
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

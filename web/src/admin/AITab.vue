<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <h3>外网连接</h3>
      <div class="row" style="align-items: center; flex-wrap: wrap">
        <span class="badge" :class="net.loading ? 'info' : net.online ? 'ok' : 'err'">
          {{ net.loading ? '检测中…' : net.online ? '已连接外网' : '未连接外网' }}
        </span>
        <span v-for="t in net.targets" :key="t.name" class="muted" style="font-size: 13px">
          {{ t.name }}：<span :style="{ color: t.ok ? 'var(--ok)' : 'var(--err)' }">{{ t.ok ? `可达（${t.latency_ms}ms）` : '不可达' }}</span>
        </span>
        <n-button size="small" :loading="net.loading" :disabled="net.loading" @click="checkNetwork">重新检测</n-button>
      </div>
      <div class="form-hint" style="margin-top: 8px">检测能否访问数据中心与 DeepSeek AI 服务，任一可达即视为已连接外网</div>
    </div>

    <div class="panel">
      <h3>AI 阅卷（DeepSeek）</h3>
      <div class="form-row">
        <label>启用 AI 阅卷</label>
        <div class="ctl"><n-checkbox v-model:checked="aiForm.enabled">启用（仅对运行成功的程序题生效）</n-checkbox></div>
      </div>
      <div class="form-row">
        <label>DeepSeek API Key</label>
        <div class="ctl">
          <n-input v-model:value="aiForm.api_key" type="password" show-password-on="click" :placeholder="aiView && aiView.has_key ? `已配置：${aiView.api_key_masked}（留空表示不修改）` : 'sk-...'" autocomplete="off" />
        </div>
      </div>
      <div class="form-row">
        <label>AI 分数生效方式</label>
        <div class="ctl"><n-checkbox v-model:checked="aiForm.auto_apply">AI 评分直接生效（不勾选则需教师确认后计入总分）</n-checkbox></div>
      </div>
      <n-alert v-if="aiMsg" :type="aiMsgOk ? 'success' : 'error'" :bordered="false" :show-icon="false" style="margin-bottom: 12px">{{ aiMsg }}</n-alert>
      <div class="row">
        <n-button type="primary" :disabled="aiBusy" :loading="aiBusy" @click="saveAI(false)">{{ aiBusy ? '处理中…' : '保存配置' }}</n-button>
        <n-button :disabled="aiBusy" @click="saveAI(true)">保存并测试连接</n-button>
        <n-button v-if="aiView && aiView.has_key" type="error" secondary :disabled="aiBusy" @click="clearKey">清除已保存的 Key</n-button>
      </div>
    </div>

    <div class="panel">
      <h3>数据上报（外部中心）</h3>
      <div class="form-row">
        <label>自动定时上报</label>
        <div class="ctl"><n-checkbox v-model:checked="reportForm.enabled">启用（每 30 秒尝试上报一次未同步数据）</n-checkbox></div>
      </div>
      <div class="form-row">
        <label>学校名称</label>
        <div class="ctl" style="max-width: 420px">
          <n-input v-model:value="reportForm.school" placeholder="例如：台州市第一职业技术学校" />
          <div class="form-hint">自动从学生名单的“学校”字段带出，可修改</div>
        </div>
      </div>
      <div class="form-row">
        <label>机房名称</label>
        <div class="ctl" style="max-width: 420px">
          <n-input v-model:value="reportForm.room_name" placeholder="例如：1号机房" />
          <div class="form-hint">自动从“本机房”设置带出，可修改</div>
        </div>
      </div>
      <div class="form-row">
        <label>教师姓名</label>
        <div class="ctl" style="max-width: 420px">
          <n-input v-model:value="reportForm.teacher_name" placeholder="例如：张三" />
          <div class="form-hint">默认当前登录教师账号，可修改为真实姓名</div>
        </div>
      </div>
      <div class="form-row">
        <label>数据中心机房</label>
        <div class="ctl" style="max-width: 420px">
          <div class="row">
            <n-button :disabled="dirBusy" :loading="dirBusy" @click="pullDirectory">{{ dirBusy ? '拉取中…' : '拉取数据中心学校机房' }}</n-button>
          </div>
          <div v-if="directory.rooms.length > 0" style="margin-top: 8px">
            <n-select v-model:value="dirSelected" :options="dirOptions" filterable clearable placeholder="选择学校/机房，自动填入下方学校名称和机房名称" @update:value="onDirSelect" />
          </div>
          <div class="form-hint">{{ directoryLoaded ? '已拉取数据中心学校机房，选择后自动填入学校名称和机房名称' : '从数据中心已登记的学校机房中拉取并选择' }}</div>
        </div>
      </div>
      <div class="form-row">
        <label>上报时机</label>
        <div class="ctl" style="max-width: 360px">
          <n-select v-model:value="reportForm.mode" :options="reportModeOptions" />
        </div>
      </div>
      <n-alert v-if="reportMsg" type="success" :bordered="false" :show-icon="false" style="margin-bottom: 12px">{{ reportMsg }}</n-alert>
      <div class="row">
        <n-button type="primary" :disabled="reportBusy" @click="saveReport">保存上报配置</n-button>
        <n-button :disabled="reportBusy" @click="pushNow">立即上报</n-button>
        <n-button @click="loadLogs">刷新日志</n-button>
      </div>
    </div>

    <div class="panel">
      <h3>上报日志</h3>
      <div class="table-wrap" style="max-height: 300px; overflow-y: auto">
        <table>
          <thead><tr><th>时间</th><th>类型</th><th>条数</th><th>结果</th><th>错误信息</th><th>批次</th></tr></thead>
          <tbody>
            <tr v-for="l in logs" :key="l.id">
              <td class="muted" style="font-size: 12px">{{ fmtDateTime(l.created_at) }}</td>
              <td>{{ l.kind }}</td>
              <td>{{ l.count }}</td>
              <td><span class="badge" :class="l.status === 'ok' ? 'ok' : 'err'">{{ l.status === 'ok' ? '成功' : '失败' }}</span></td>
              <td class="wrap-cell" style="color: var(--err); font-size: 13px; max-width: 360px; word-break: break-word">{{ l.error || '-' }}</td>
              <td class="mono muted" style="font-size: 11px">{{ l.payload_id }}</td>
            </tr>
            <tr v-if="logs.length === 0"><td colspan="6" class="empty">暂无上报记录</td></tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, onMounted } from 'vue'
import { adminApi, fmtDateTime } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()
const emit = defineEmits<{ (e: 'network-status', online: boolean): void }>()

type NetTarget = { name: string; url: string; ok: boolean; latency_ms: number; error?: string }
const net = reactive<{ loading: boolean; online: boolean; checked_at: string; targets: NetTarget[] }>({
  loading: false, online: false, checked_at: '', targets: [],
})
async function checkNetwork() {
  if (net.loading) return
  net.loading = true
  try {
    const res = await adminApi<any>('GET', '/api/admin/network/status')
    net.online = !!res.online
    net.checked_at = res.checked_at || ''
    net.targets = res.targets || []
    emit('network-status', net.online)
  } catch (e: any) {
    net.online = false
    net.targets = []
    emit('network-status', false)
  } finally {
    net.loading = false
  }
}

const error = ref('')
const aiView = ref<any>(null)
const aiBusy = ref(false)
const aiMsg = ref('')
const aiMsgOk = ref(true)
const aiForm = reactive({ enabled: false, api_key: '', base_url: 'https://api.deepseek.com', model: 'deepseek-chat', timeout_ms: 30000, max_concurrency: 2, auto_apply: false })

const defaultReportURL = 'https://tzpython.xuyue.cc/api/report'
const reportForm = reactive({ enabled: false, url: defaultReportURL, token: '', mode: 'after_grading', room_id: '', school: '', room_name: '', teacher_name: '' })
const reportModeOptions = [
  { label: '阅卷完成后上报（推荐，成绩完整）', value: 'after_grading' },
  { label: '提交即上报', value: 'on_submit' },
]
const dirBusy = ref(false)
const directoryLoaded = ref(false)
const dirSelected = ref<string | null>(null)
type DirRoom = { school: string; room_name: string }
const directory = reactive<{ schools: string[]; rooms: DirRoom[] }>({ schools: [], rooms: [] })
const dirOptions = computed(() => {
  const groups = new Map<string, { label: string; value: string }[]>()
  for (const r of directory.rooms) {
    const list = groups.get(r.school) || []
    list.push({ label: r.room_name, value: `${r.school}\u0000${r.room_name}` })
    groups.set(r.school, list)
  }
  return Array.from(groups.entries()).map(([school, children]) => ({ type: 'group', label: school, key: school, children }))
})
function onDirSelect(v: string | null) {
  if (!v) return
  const i = v.indexOf('\u0000')
  if (i < 0) return
  reportForm.school = v.slice(0, i)
  reportForm.room_name = v.slice(i + 1)
}
async function pullDirectory() {
  if (dirBusy.value) return
  dirBusy.value = true
  reportMsg.value = ''
  try {
    const d = await adminApi<any>('GET', '/api/admin/report/directory')
    directory.schools = d.schools || []
    directory.rooms = d.rooms || []
    directoryLoaded.value = true
    dirSelected.value = null
    if (directory.rooms.length === 0) {
      reportMsg.value = '数据中心暂无已登记的学校机房'
      fb.info(reportMsg.value)
    } else {
      reportMsg.value = `已从数据中心拉取 ${directory.schools.length} 所学校、${directory.rooms.length} 个机房`
      fb.ok(reportMsg.value)
    }
  } catch (e: any) {
    reportMsg.value = e.message || '拉取失败'
    fb.error(reportMsg.value)
  } finally {
    dirBusy.value = false
  }
}
const reportBusy = ref(false)
const reportMsg = ref('')
const logs = ref<any[]>([])

function fillAI(v: any) {
  aiView.value = v
  aiForm.enabled = !!v.enabled
  aiForm.api_key = ''
  aiForm.base_url = v.base_url || 'https://api.deepseek.com'
  aiForm.model = v.model || 'deepseek-chat'
  aiForm.timeout_ms = v.timeout_ms || 30000
  aiForm.max_concurrency = v.max_concurrency || 2
  aiForm.auto_apply = !!v.auto_apply
}

async function loadAI() {
  try {
    fillAI(await adminApi<any>('GET', '/api/admin/ai/config'))
  } catch (e: any) {
    error.value = e.message || '加载失败'
  }
}

async function saveAI(test: boolean) {
  if (aiBusy.value) return
  aiBusy.value = true
  aiMsg.value = ''
  try {
    const payload: any = {
      enabled: aiForm.enabled,
      api_key: aiForm.api_key || '',
      base_url: aiForm.base_url,
      model: aiForm.model,
      timeout_ms: Number(aiForm.timeout_ms) || 30000,
      max_concurrency: Number(aiForm.max_concurrency) || 2,
      auto_apply: !!aiForm.auto_apply,
    }
    const v = await adminApi<any>('POST', '/api/admin/ai/config', payload)
    fillAI(v)
    if (test) {
      try {
        const res = await adminApi<any>('POST', '/api/admin/ai/test')
        aiMsg.value = res.message || '连接成功'
        aiMsgOk.value = true
      } catch (e: any) {
        aiMsg.value = e.message || '测试失败'
        aiMsgOk.value = false
      }
    } else {
      aiMsg.value = 'AI 配置已保存'
      aiMsgOk.value = true
    }
  } catch (e: any) {
    aiMsg.value = e.message || '保存失败'
    aiMsgOk.value = false
  } finally {
    aiBusy.value = false
  }
}

async function clearKey() {
  if (!(await fb.confirm('确定清除已保存的 DeepSeek API Key 吗？'))) return
  aiBusy.value = true
  try {
    const v = await adminApi<any>('POST', '/api/admin/ai/config', {
      enabled: aiForm.enabled,
      api_key: '',
      clear_key: true,
      base_url: aiForm.base_url,
      model: aiForm.model,
      timeout_ms: Number(aiForm.timeout_ms) || 30000,
      max_concurrency: Number(aiForm.max_concurrency) || 2,
      auto_apply: !!aiForm.auto_apply,
    })
    fillAI(v)
    aiMsg.value = '已清除 API Key'
    aiMsgOk.value = true
  } catch (e: any) {
    aiMsg.value = e.message || '操作失败'
    aiMsgOk.value = false
  } finally {
    aiBusy.value = false
  }
}

async function loadReport() {
  try {
    const c = await adminApi<any>('GET', '/api/admin/report/config')
    reportForm.enabled = !!c.enabled
    reportForm.url = defaultReportURL
    reportForm.token = c.token || ''
    reportForm.mode = c.mode || 'after_grading'
    reportForm.room_id = c.room_id || ''
    reportForm.school = c.school || ''
    reportForm.room_name = c.room_name || ''
    reportForm.teacher_name = c.teacher_name || ''
  } catch (e) {
    /* ignore */
  }
}

async function saveReport() {
  reportBusy.value = true
  reportMsg.value = ''
  try {
    const c = await adminApi<any>('POST', '/api/admin/report/config', { ...reportForm, token: '' })
    reportForm.enabled = !!c.enabled
    reportForm.url = defaultReportURL
    reportForm.token = c.token || ''
    reportForm.mode = c.mode || 'after_grading'
    reportForm.room_id = c.room_id || ''
    reportForm.school = c.school || ''
    reportForm.room_name = c.room_name || ''
    reportForm.teacher_name = c.teacher_name || ''
    reportMsg.value = '上报配置已保存'
  } catch (e: any) {
    fb.error(e.message || '保存失败')
  } finally {
    reportBusy.value = false
  }
}

async function pushNow() {
  reportBusy.value = true
  reportMsg.value = ''
  try {
    const res = await adminApi<any>('POST', '/api/admin/report/push')
    reportMsg.value = res.message || `已上报 ${res.count} 条`
    await loadLogs()
  } catch (e: any) {
    reportMsg.value = e.message || '上报失败'
    fb.error(reportMsg.value)
    await loadLogs()
  } finally {
    reportBusy.value = false
  }
}

async function loadLogs() {
  try {
    logs.value = await adminApi<any[]>('GET', '/api/admin/report/logs')
  } catch (e) {
    /* ignore */
  }
}

onMounted(async () => {
  await Promise.all([checkNetwork(), loadAI(), loadReport(), loadLogs()])
})
</script>

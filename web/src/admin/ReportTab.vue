<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <h3>数据上报（数据中心）</h3>
      <div class="form-row">
        <label>上报地址</label>
        <div class="ctl" style="max-width: 520px">
          <n-input v-model:value="reportForm.url" placeholder="https://tzpython.xuyue.cc/api/report" />
          <div class="form-hint">默认使用线上数据中心地址；本地调试时可改为 http://127.0.0.1:端口/api/report</div>
        </div>
      </div>
      <div class="form-row">
        <label>机房上报码（可选）</label>
        <div class="ctl" style="max-width: 420px">
          <n-input v-model:value="reportForm.token" type="password" show-password-on="click" placeholder="留空则使用免上报码方式" autocomplete="off" />
          <div class="form-hint">留空时按「学校名称 + 机房名称」免码上报；若需考后从数据中心取回试卷答案，需填写机房上报码</div>
        </div>
      </div>
      <div class="form-row">
        <label>学校名称</label>
        <div class="ctl" style="max-width: 420px">
          <n-input v-model:value="reportForm.school" placeholder="例如：台州市第一职业技术学校" />
          <div class="form-hint">自动从“本机学校”设置带出（未设置时取学生名单的学校），可修改</div>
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
        <label>上报时机</label>
        <div class="ctl" style="max-width: 360px">
          <n-select v-model:value="reportForm.mode" :options="reportModeOptions" disabled />
          <div class="form-hint">固定为阅卷后上报：考试结束且阅卷完成后才上报该场次成绩</div>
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
          <thead><tr><th style="width: 56px">序号</th><th>时间</th><th>类型</th><th>条数</th><th>结果</th><th>错误信息</th><th>批次</th></tr></thead>
          <tbody>
            <tr v-for="(l, idx) in logs" :key="l.id">
              <td class="muted">{{ idx + 1 }}</td>
              <td class="muted" style="font-size: 12px">{{ fmtDateTime(l.created_at) }}</td>
              <td>{{ l.kind }}</td>
              <td>{{ l.count }}</td>
              <td><span class="badge" :class="l.status === 'ok' ? 'ok' : 'err'">{{ l.status === 'ok' ? '成功' : '失败' }}</span></td>
              <td class="wrap-cell" style="color: var(--err); font-size: 13px; max-width: 360px; word-break: break-word">{{ l.error || '-' }}</td>
              <td class="mono muted" style="font-size: 11px">{{ l.payload_id }}</td>
            </tr>
            <tr v-if="logs.length === 0"><td colspan="7" class="empty">暂无上报记录</td></tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref, onMounted } from 'vue'
import { adminApi, fmtDateTime } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()

const error = ref('')
const defaultReportURL = 'https://tzpython.xuyue.cc/api/report'
const reportForm = reactive({ url: defaultReportURL, token: '', mode: 'after_grading', room_id: '', school: '', room_name: '' })
const reportModeOptions = [{ label: '阅卷后上报（成绩完整）', value: 'after_grading' }]
const reportBusy = ref(false)
const reportMsg = ref('')
const logs = ref<any[]>([])

function fillReport(c: any) {
  reportForm.url = c.url || defaultReportURL
  reportForm.token = c.token || ''
  reportForm.mode = 'after_grading'
  reportForm.room_id = c.room_id || ''
  reportForm.school = c.school || ''
  reportForm.room_name = c.room_name || ''
}

async function loadReport() {
  try {
    fillReport(await adminApi<any>('GET', '/api/admin/report/config'))
  } catch (e: any) {
    error.value = e.message || '加载失败'
  }
}

async function saveReport() {
  if (reportBusy.value) return
  reportBusy.value = true
  reportMsg.value = ''
  try {
    const c = await adminApi<any>('POST', '/api/admin/report/config', {
      url: reportForm.url.trim() || defaultReportURL,
      token: reportForm.token.trim(),
      mode: 'after_grading',
      room_id: reportForm.room_id,
      school: reportForm.school,
      room_name: reportForm.room_name,
    })
    fillReport(c)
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
  await Promise.all([loadReport(), loadLogs()])
})
</script>

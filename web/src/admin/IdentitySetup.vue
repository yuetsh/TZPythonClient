<template>
  <n-modal
    :show="show"
    preset="card"
    title="设置本机学校与机房"
    style="max-width: 580px; width: calc(100% - 32px)"
    :mask-closable="false"
    :closable="!required"
    :close-on-esc="!required"
    @update:show="onShowChange"
  >
    <div class="form-hint" style="margin-bottom: 12px; line-height: 1.7">
      选择本机所在的学校和机房（必填），用于数据上报和考试归属。有网络时从数据中心下拉选择；没有网络时直接填写学校与机房名称。
    </div>

    <div class="row" style="align-items: center; flex-wrap: wrap; margin-bottom: 14px">
      <span class="badge" :class="netBadgeClass">{{ netBadgeText }}</span>
      <n-button size="small" :loading="pulling" :disabled="pulling" @click="pullCenter">从数据中心拉取</n-button>
    </div>

    <div class="form-row">
      <label>学校名称</label>
      <div class="ctl" style="max-width: 380px">
        <n-select
          v-if="isOnline"
          v-model:value="school"
          :options="schoolOptions"
          :loading="loadingOptions"
          filterable
          placeholder="从数据中心选择学校"
        />
        <n-input v-else v-model:value="school" :maxlength="100" placeholder="请输入学校名称" />
      </div>
    </div>
    <div class="form-row">
      <label>机房名称</label>
      <div class="ctl" style="max-width: 380px">
        <n-select
          v-if="isOnline"
          v-model:value="roomName"
          :options="roomOptions"
          :loading="loadingOptions"
          :disabled="!school"
          filterable
          placeholder="从数据中心选择机房"
        />
        <n-input v-else v-model:value="roomName" :maxlength="64" placeholder="请输入机房名称" />
      </div>
    </div>
    <div class="form-hint" v-if="!hasLocalData" style="margin-bottom: 8px">
      本机还没有导入学生名单或机房数据，可直接手动输入，或联网后从数据中心拉取；保存后会同步创建机房。
    </div>
    <n-alert v-if="error" type="error" :bordered="false" :show-icon="false" style="margin-top: 10px">{{ error }}</n-alert>

    <template #footer>
      <div class="modal-foot">
        <n-button v-if="!required" :disabled="saving" @click="onShowChange(false)">稍后设置</n-button>
        <n-button type="primary" :loading="saving" :disabled="saving || loading || !school || !roomName" @click="save">
          {{ saving ? '保存中…' : '保存' }}
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { adminApi } from '../shared/api'

const props = defineProps<{ show: boolean; required?: boolean }>()
const emit = defineEmits<{ (e: 'update:show', v: boolean): void; (e: 'saved'): void }>()

type DirRoom = { school: string; room_name: string }

const loading = ref(false)
const loadingOptions = ref(false)
const pulling = ref(false)
const saving = ref(false)
const error = ref('')
const settings = ref<any>(null)

const localSchools = ref<string[]>([])
const localRooms = ref<DirRoom[]>([])
const centerSchools = ref<string[]>([])
const centerRooms = ref<DirRoom[]>([])

const school = ref<string | null>(null)
const roomName = ref<string | null>(null)

// checking / online / offline / failed
const netState = ref<'checking' | 'online' | 'offline' | 'failed'>('checking')
const netError = ref('')

const isOnline = computed(() => netState.value === 'online')

// 有网络时学校/机房来自数据中心目录；选择学校后机房只列该校的机房。
const schoolOptions = computed(() => {
  const set = new Set<string>()
  for (const s of centerSchools.value) {
    const v = (s || '').trim()
    if (v) set.add(v)
  }
  const cur = (school.value || '').trim()
  if (cur) set.add(cur)
  return [...set].map((v) => ({ label: v, value: v }))
})

const roomOptions = computed(() => {
  const sch = (school.value || '').trim()
  const set = new Set<string>()
  for (const r of centerRooms.value) {
    const name = (r.room_name || '').trim()
    const rsch = (r.school || '').trim()
    if (!name) continue
    if (rsch === sch) set.add(name)
  }
  const cur = (roomName.value || '').trim()
  if (cur) set.add(cur)
  return [...set].map((v) => ({ label: v, value: v }))
})

const hasLocalData = computed(() => localSchools.value.length > 0 || localRooms.value.length > 0)

const netBadgeClass = computed(() => {
  if (netState.value === 'online') return 'ok'
  if (netState.value === 'offline' || netState.value === 'failed') return 'err'
  return 'info'
})
const netBadgeText = computed(() => {
  switch (netState.value) {
    case 'checking':
      return '正在检测外网连接…'
    case 'online':
      return `已连接外网，已从数据中心拉取 ${centerSchools.value.length} 所学校、${centerRooms.value.length} 个机房`
    case 'offline':
      return '未连接外网，仅使用本地数据，可手动输入'
    case 'failed':
      return `外网已连接，但拉取数据中心失败：${netError.value || '未知错误'}`
  }
  return ''
})

function onShowChange(v: boolean) {
  if (!v && props.required) return
  if (!saving.value) emit('update:show', v)
}

async function pullCenter() {
  if (pulling.value) return
  pulling.value = true
  netState.value = 'checking'
  netError.value = ''
  try {
    let online = false
    try {
      const st = await adminApi<any>('GET', '/api/admin/network/status')
      online = !!st.online
    } catch (e: any) {
      online = false
    }
    if (!online) {
      netState.value = 'offline'
      return
    }
    try {
      const d = await adminApi<any>('GET', '/api/admin/report/directory')
      centerSchools.value = Array.isArray(d.schools) ? d.schools : []
      centerRooms.value = Array.isArray(d.rooms) ? d.rooms : []
      netState.value = 'online'
    } catch (e: any) {
      netState.value = 'failed'
      netError.value = e.message || '拉取失败'
    }
  } finally {
    pulling.value = false
  }
}

async function load() {
  error.value = ''
  netError.value = ''
  centerSchools.value = []
  centerRooms.value = []
  netState.value = 'checking'
  loading.value = true
  loadingOptions.value = true
  try {
    const [s, opts] = await Promise.all([
      adminApi<any>('GET', '/api/admin/settings'),
      adminApi<any>('GET', '/api/admin/machine/options'),
    ])
    settings.value = s
    localSchools.value = Array.isArray(opts.schools) ? opts.schools : []
    localRooms.value = Array.isArray(opts.rooms) ? opts.rooms : []
    school.value = (s.school || opts.school || '').trim() || null
    roomName.value = (opts.room_name || '').trim() || null
  } catch (e: any) {
    error.value = e.message || '加载选项失败'
  } finally {
    loading.value = false
    loadingOptions.value = false
  }
  if (!error.value) await pullCenter()
}

async function save() {
  if (saving.value || loading.value) return
  error.value = ''
  const sch = (school.value || '').trim()
  const room = (roomName.value || '').trim()
  if (!sch || !room) {
    error.value = '请选择或填写学校和机房名称'
    return
  }
  saving.value = true
  try {
    const s = settings.value || {}
    await adminApi('POST', '/api/admin/settings', {
      school: sch,
      room_id: '',
      room_name: room,
      python_path: s.python_path || '',
    })
    emit('saved')
    emit('update:show', false)
  } catch (e: any) {
    error.value = e.message || '保存失败'
  } finally {
    saving.value = false
  }
}

watch(
  () => props.show,
  (v) => {
    if (v) load()
  },
)
</script>

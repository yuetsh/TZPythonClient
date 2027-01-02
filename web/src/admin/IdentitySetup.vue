<template>
  <n-modal
    :show="show"
    preset="card"
    title="绑定数据中心机房"
    style="max-width: 580px; width: calc(100% - 32px)"
    :mask-closable="false"
    :closable="false"
    :close-on-esc="false"
  >
    <p class="form-hint" style="margin: 0 0 12px">
      首次使用需要绑定本机所在学校与机房。绑定是一次性的，完成后不能更改；如绑定错误，只能在「系统设置」中删除所有数据后重新开始。
    </p>
    <div class="row" style="align-items: center; flex-wrap: wrap; margin-bottom: 14px">
      <span class="badge" :class="netBadgeClass">{{ netBadgeText }}</span>
      <n-button size="small" :loading="pulling" :disabled="pulling" @click="pullCenter">重新拉取</n-button>
    </div>
    <div class="form-row">
      <label>学校名称</label>
      <div class="ctl" style="max-width: 380px">
        <n-select
          v-model:value="school"
          :options="schoolOptions"
          :loading="pulling"
          :disabled="!dirLoaded"
          filterable
          placeholder="从数据中心选择学校"
        />
      </div>
    </div>
    <div class="form-row">
      <label>机房名称</label>
      <div class="ctl" style="max-width: 380px">
        <n-select
          v-model:value="roomName"
          :options="roomOptions"
          :loading="pulling"
          :disabled="!dirLoaded || !school"
          filterable
          placeholder="从数据中心选择机房"
        />
      </div>
    </div>
    <div class="form-hint">申请人自动使用当前登录的教师姓名。</div>
    <n-alert v-if="error" type="error" :bordered="false" :show-icon="false" style="margin-top: 10px">{{ error }}</n-alert>

    <template #footer>
      <div class="modal-foot">
        <n-button type="primary" :loading="saving" :disabled="saving || !dirLoaded || !school || !roomName" @click="save">
          {{ saving ? '绑定中…' : '确认绑定' }}
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { adminApi } from '../shared/api'
import { setBindingState } from '../shared/binding'

const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{ (e: 'update:show', v: boolean): void; (e: 'saved'): void }>()

type DirRoom = { room_id?: string; school: string; room_name: string }

const pulling = ref(false)
const saving = ref(false)
const error = ref('')
const dirLoaded = ref(false)
const centerSchools = ref<string[]>([])
const centerRooms = ref<DirRoom[]>([])
const school = ref<string | null>(null)
const roomName = ref<string | null>(null)

const schoolOptions = computed(() => {
  const set = new Set<string>()
  for (const s of centerSchools.value) {
    const v = (s || '').trim()
    if (v) set.add(v)
  }
  for (const r of centerRooms.value) {
    const v = (r.school || '').trim()
    if (v) set.add(v)
  }
  return [...set].map((v) => ({ label: v, value: v }))
})

const roomOptions = computed(() => {
  const sch = (school.value || '').trim()
  const set = new Set<string>()
  for (const r of centerRooms.value) {
    const name = (r.room_name || '').trim()
    if (name && (r.school || '').trim() === sch) set.add(name)
  }
  return [...set].map((v) => ({ label: v, value: v }))
})

const netBadgeClass = computed(() => {
  if (dirLoaded.value) return 'ok'
  return pulling.value ? 'info' : 'err'
})
const netBadgeText = computed(() => {
  if (dirLoaded.value) return `已从数据中心拉取 ${schoolOptions.value.length} 所学校、${centerRooms.value.length} 个机房`
  return pulling.value ? '正在从数据中心拉取学校与机房…' : '未能从数据中心拉取学校与机房，请检查网络后重试'
})

async function pullCenter() {
  if (pulling.value) return
  pulling.value = true
  error.value = ''
  try {
    const d = await adminApi<any>('GET', '/api/admin/report/directory')
    centerSchools.value = Array.isArray(d.schools) ? d.schools : []
    centerRooms.value = Array.isArray(d.rooms) ? d.rooms : []
    dirLoaded.value = true
  } catch (e: any) {
    dirLoaded.value = false
    error.value = `拉取数据中心学校与机房失败：${e?.message || '未知错误'}`
  } finally {
    pulling.value = false
  }
}

function reset() {
  error.value = ''
  dirLoaded.value = false
  centerSchools.value = []
  centerRooms.value = []
  school.value = null
  roomName.value = null
}

async function save() {
  if (saving.value) return
  const sch = (school.value || '').trim()
  const room = (roomName.value || '').trim()
  if (!sch || !room) return
  const found = centerRooms.value.find((r) => (r.school || '').trim() === sch && (r.room_name || '').trim() === room)
  saving.value = true
  error.value = ''
  try {
    const st = await adminApi<any>('POST', '/api/admin/report/binding', {
      school: sch,
      room_name: room,
      room_id: found?.room_id || '',
    })
    setBindingState(st)
    emit('saved')
    emit('update:show', false)
  } catch (e: any) {
    error.value = e?.message || '绑定失败'
  } finally {
    saving.value = false
  }
}

watch(
  () => props.show,
  (v) => {
    if (v) {
      reset()
      void pullCenter()
    }
  },
)
</script>

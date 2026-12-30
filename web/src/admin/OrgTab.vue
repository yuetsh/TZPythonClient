<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <h3>班级管理</h3>
      <div class="row" style="margin-bottom: 12px">
        <n-input v-model:value="newClass" placeholder="输入班级名称，如：计算机2401" style="width: 280px; max-width: 100%" @keyup.enter="addClass" />
        <n-button type="primary" @click="addClass">新增班级</n-button>
      </div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>班级名称</th><th style="width: 100px">学生数</th><th style="width: 200px">操作</th></tr></thead>
          <tbody>
            <tr v-for="c in classes" :key="c.id">
              <td>
                <template v-if="editClassId === c.id">
                  <n-input v-model:value="editClassName" size="small" style="width: 240px; max-width: 100%" @keyup.enter="saveClass(c.id)" />
                </template>
                <template v-else>{{ c.name }}</template>
              </td>
              <td>{{ c.student_count }}</td>
              <td>
                <div class="actions" v-if="editClassId === c.id">
                  <n-button size="small" type="primary" @click="saveClass(c.id)">保存</n-button>
                  <n-button size="small" @click="editClassId = ''">取消</n-button>
                </div>
                <div class="actions" v-else>
                  <n-button size="small" @click="startEditClass(c)">重命名</n-button>
                  <n-button size="small" type="error" secondary @click="removeClass(c)">删除</n-button>
                </div>
              </td>
            </tr>
            <tr v-if="classes.length === 0"><td colspan="3" class="empty">还没有班级</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="panel">
      <h3>机房管理</h3>
      <div class="row" style="margin-bottom: 12px">
        <n-input v-model:value="newRoomName" placeholder="机房名称，如：第一机房" style="width: 240px; max-width: 100%" @keyup.enter="addRoom" />
        <n-input v-model:value="newRoomNote" placeholder="备注（可选），如：实训楼 302" style="width: 300px; max-width: 100%" @keyup.enter="addRoom" />
        <n-button type="primary" @click="addRoom">新增机房</n-button>
      </div>
      <div class="table-wrap">
        <table>
          <thead><tr><th style="width: 220px">机房名称</th><th>备注</th><th style="width: 100px">学生数</th><th style="width: 200px">操作</th></tr></thead>
          <tbody>
            <tr v-for="r in rooms" :key="r.id">
              <td>
                <template v-if="editRoomId === r.id">
                  <n-input v-model:value="editRoomName" size="small" style="width: 200px; max-width: 100%" />
                </template>
                <template v-else>{{ r.name }}</template>
              </td>
              <td>
                <template v-if="editRoomId === r.id">
                  <n-input v-model:value="editRoomNote" size="small" placeholder="备注" style="width: 180px; max-width: 100%" />
                </template>
                <template v-else>{{ r.note || '-' }}</template>
              </td>
              <td>{{ r.student_count }}</td>
              <td>
                <div class="actions" v-if="editRoomId === r.id">
                  <n-button size="small" type="primary" @click="saveRoom(r.id)">保存</n-button>
                  <n-button size="small" @click="editRoomId = ''">取消</n-button>
                </div>
                <div class="actions" v-else>
                  <n-button size="small" @click="startEditRoom(r)">编辑</n-button>
                  <n-button size="small" type="error" secondary @click="removeRoom(r)">删除</n-button>
                </div>
              </td>
            </tr>
            <tr v-if="rooms.length === 0"><td colspan="4" class="empty">还没有机房</td></tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { adminApi } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()

const error = ref('')
const classes = ref<any[]>([])
const rooms = ref<any[]>([])
const newClass = ref('')
const newRoomName = ref('')
const newRoomNote = ref('')
const editClassId = ref('')
const editClassName = ref('')
const editRoomId = ref('')
const editRoomName = ref('')
const editRoomNote = ref('')

async function load() {
  try {
    const [cs, rs] = await Promise.all([adminApi<any[]>('GET', '/api/admin/classes'), adminApi<any[]>('GET', '/api/admin/rooms')])
    classes.value = cs
    rooms.value = rs
    error.value = ''
  } catch (e: any) {
    error.value = e.message || '加载失败'
  }
}

async function addClass() {
  if (!newClass.value) return
  try {
    await adminApi('POST', '/api/admin/classes', { name: newClass.value })
    newClass.value = ''
    await load()
  } catch (e: any) {
    fb.error(e.message || '新增失败')
  }
}

function startEditClass(c: any) {
  editClassId.value = c.id
  editClassName.value = c.name
}
async function saveClass(id: string) {
  try {
    await adminApi('PUT', `/api/admin/classes/${encodeURIComponent(id)}`, { name: editClassName.value })
    editClassId.value = ''
    await load()
  } catch (e: any) {
    fb.error(e.message || '保存失败')
  }
}
async function removeClass(c: any) {
  if (!(await fb.confirm(`确定删除班级“${c.name}”吗？`))) return
  try {
    await adminApi('DELETE', `/api/admin/classes/${encodeURIComponent(c.id)}`)
    await load()
  } catch (e: any) {
    fb.error(e.message || '删除失败')
  }
}

async function addRoom() {
  if (!newRoomName.value) return
  try {
    await adminApi('POST', '/api/admin/rooms', { name: newRoomName.value, note: newRoomNote.value })
    newRoomName.value = ''
    newRoomNote.value = ''
    await load()
  } catch (e: any) {
    fb.error(e.message || '新增失败')
  }
}
function startEditRoom(r: any) {
  editRoomId.value = r.id
  editRoomName.value = r.name
  editRoomNote.value = r.note || ''
}
async function saveRoom(id: string) {
  try {
    await adminApi('PUT', `/api/admin/rooms/${encodeURIComponent(id)}`, { name: editRoomName.value, note: editRoomNote.value })
    editRoomId.value = ''
    await load()
  } catch (e: any) {
    fb.error(e.message || '保存失败')
  }
}
async function removeRoom(r: any) {
  if (!(await fb.confirm(`确定删除机房“${r.name}”吗？`))) return
  try {
    await adminApi('DELETE', `/api/admin/rooms/${encodeURIComponent(r.id)}`)
    await load()
  } catch (e: any) {
    fb.error(e.message || '删除失败')
  }
}

onMounted(load)
</script>

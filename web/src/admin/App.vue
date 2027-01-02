<template>
  <div class="a-app">
    <div v-if="!booted" class="a-center">加载中…</div>

    <!-- 首次初始化（仅教师机本机） -->
    <div v-else-if="setup.needs_setup && setup.local" class="a-login">
      <div class="a-login-card card">
        <div class="a-brand">
          <div class="a-logo">Py</div>
          <h1>台州市中职Python技能测试程序</h1>
          <p class="muted" style="margin: 0">首次使用｜设置管理员账号</p>
        </div>
        <p class="form-hint" style="margin: 0 0 12px">
          当前还没有任何管理员账号。请设置管理员用户名和密码（密码至少 6 位），完成后自动进入管理台。
        </p>
        <form @submit.prevent="doSetup">
          <label class="a-label">管理员用户名</label>
          <n-input v-model:value="setupForm.username" autocomplete="username" placeholder="admin" :disabled="busy" />
          <label class="a-label">密码</label>
          <n-input v-model:value="setupForm.password" type="password" show-password-on="click" autocomplete="new-password" placeholder="至少 6 位" :disabled="busy" />
          <label class="a-label">确认密码</label>
          <n-input v-model:value="setupForm.confirm" type="password" show-password-on="click" autocomplete="new-password" placeholder="再次输入密码" :disabled="busy" />
          <n-alert v-if="setupError" type="error" :bordered="false" style="margin-top: 12px">{{ setupError }}</n-alert>
          <n-button type="primary" block attr-type="submit" style="margin-top: 16px" :disabled="busy" :loading="busy">
            {{ busy ? '设置中…' : '完成设置并进入管理台' }}
          </n-button>
        </form>
        <p class="form-hint" style="margin: 14px 0 0; text-align: center">
          仅能在运行本程序的教师机上完成此步骤，局域网内其他设备无法设置
        </p>
      </div>
    </div>

    <!-- 尚未初始化时的局域网访问提示 -->
    <div v-else-if="setup.needs_setup" class="a-login">
      <div class="a-login-card card">
        <div class="a-brand">
          <div class="a-logo">Py</div>
          <h1>台州市中职Python技能测试程序</h1>
          <p class="muted" style="margin: 0">系统尚未初始化</p>
        </div>
        <n-alert type="info" :bordered="false" style="margin-top: 12px">
          管理员账号尚未设置。为防止局域网内他人抢先设置，首次初始化只能在运行本程序的<strong>教师机本机</strong>完成。
        </n-alert>
        <p class="form-hint" style="margin: 12px 0 0">
          请在教师机浏览器打开 <span class="mono">http://127.0.0.1:端口/admin</span>（以控制台打印的“管理台地址”为准），按页面提示设置管理员用户名和密码。
        </p>
        <n-button block style="margin-top: 14px" @click="reloadSetup">重新检测</n-button>
      </div>
    </div>

    <!-- 登录 / 找回密码 -->
    <div v-else-if="!me" class="a-login">
      <!-- 找回密码 -->
      <div v-if="loginMode === 'recover'" class="a-login-card card">
        <div class="a-brand">
          <div class="a-logo">Py</div>
          <h1>台州市中职Python技能测试程序</h1>
          <p class="muted" style="margin: 0">找回管理员密码</p>
        </div>
        <template v-if="setup.local">
          <p class="form-hint" style="margin: 0 0 12px">
            将把管理员账号 <span class="mono">admin</span> 的密码重置为下面的新密码，并自动登录管理台；其他教师账号不受影响。
          </p>
          <form @submit.prevent="doRecover">
            <label class="a-label">新密码</label>
            <n-input v-model:value="recoverForm.password" type="password" show-password-on="click" autocomplete="new-password" placeholder="至少 6 位" :disabled="busy" />
            <label class="a-label">确认新密码</label>
            <n-input v-model:value="recoverForm.confirm" type="password" show-password-on="click" autocomplete="new-password" placeholder="再次输入新密码" :disabled="busy" />
            <n-alert v-if="recoverError" type="error" :bordered="false" style="margin-top: 12px">{{ recoverError }}</n-alert>
            <n-button type="primary" block attr-type="submit" style="margin-top: 16px" :disabled="busy" :loading="busy">
              {{ busy ? '重置中…' : '重置密码并登录' }}
            </n-button>
          </form>
          <p class="form-hint" style="margin: 14px 0 0; text-align: center">仅限在运行本程序的教师机上操作，局域网内其他设备无法重置</p>
        </template>
        <template v-else>
          <n-alert type="info" :bordered="false" style="margin-top: 12px">
            忘记密码只能在运行本程序的<strong>教师机本机</strong>重置，请到教师机浏览器打开管理台操作。
          </n-alert>
        </template>
        <n-button size="small" block style="margin-top: 10px" @click="closeRecover">返回登录</n-button>
      </div>

      <!-- 正常登录 -->
      <div v-else class="a-login-card card">
        <div class="a-brand">
          <div class="a-logo">Py</div>
          <h1>台州市中职Python技能测试程序</h1>
          <p class="muted" style="margin: 0">教师管理台</p>
        </div>
        <form @submit.prevent="doLogin">
          <label class="a-label">用户名</label>
          <n-input v-model:value="loginForm.username" autocomplete="username" placeholder="admin" />
          <label class="a-label">密码</label>
          <n-input v-model:value="loginForm.password" type="password" show-password-on="click" autocomplete="current-password" placeholder="请输入密码" />
          <n-alert v-if="loginError" type="error" :bordered="false" style="margin-top: 12px">{{ loginError }}</n-alert>
          <n-button type="primary" block attr-type="submit" style="margin-top: 16px" :disabled="busy" :loading="busy">
            {{ busy ? '登录中…' : '登录' }}
          </n-button>
        </form>
        <n-button size="small" block style="margin-top: 10px" @click="openRecover">忘记密码？</n-button>
        <p class="form-hint" style="margin: 12px 0 0; text-align: center">
          教师账号由管理员在“系统设置 → 教师账号管理”中创建；忘记密码时可在教师机本机点击“忘记密码”重置
        </p>
      </div>
    </div>

    <!-- 强制改密 -->
    <div v-else-if="me.must_change" class="a-login">
      <div class="a-login-card card">
        <h2 style="margin-top: 0">首次登录请修改密码</h2>
        <p class="muted">为保证安全，请设置新密码（至少 6 位）。</p>
        <form @submit.prevent="doChangePw">
          <label class="a-label">原密码</label>
          <n-input v-model:value="pwForm.old" type="password" show-password-on="click" autocomplete="current-password" />
          <label class="a-label">新密码</label>
          <n-input v-model:value="pwForm.n1" type="password" show-password-on="click" autocomplete="new-password" />
          <label class="a-label">确认新密码</label>
          <n-input v-model:value="pwForm.n2" type="password" show-password-on="click" autocomplete="new-password" />
          <n-alert v-if="pwError" type="error" :bordered="false" style="margin-top: 12px">{{ pwError }}</n-alert>
          <n-button type="primary" block attr-type="submit" style="margin-top: 16px" :disabled="busy" :loading="busy">保存并进入管理台</n-button>
        </form>
        <n-button size="small" block style="margin-top: 10px" @click="doLogout">退出登录</n-button>
      </div>
    </div>

    <!-- 主界面 -->
    <template v-else>
      <aside class="a-side">
        <div class="a-side-brand">
          <div class="a-logo small">Py</div>
          <div>
            <div class="a-side-title">台州市中职Python</div>
            <div class="a-side-title">技能测试程序</div>
          </div>
        </div>
        <nav class="a-nav">
          <button v-for="t in tabs" :key="t.key" :class="{ active: tab === t.key }" @click="switchTab(t.key)">
            {{ t.label }}
          </button>
        </nav>
        <div class="a-side-foot">
          <span class="small-text muted">v0.2.1</span>
          <n-button size="small" quaternary style="color: #cbd5e1" @click="doLogout">退出登录</n-button>
        </div>
      </aside>
      <div class="a-main">
        <header class="a-top">
          <h2 style="display: flex; align-items: center; gap: 8px">
            {{ currentTabLabel }}
          </h2>
          <div class="row" style="gap: 12px; align-items: center; flex-wrap: wrap">
            <span v-if="machine.school || machine.roomName" class="muted">
              {{ machine.school || '未设置学校' }} / {{ machine.roomName || '未设置机房' }}
            </span>
            <span v-if="bindBadgeInfo" class="badge" :class="bindBadgeInfo.cls" :title="bindMessage">{{ bindBadgeInfo.text }}</span>
          </div>
        </header>
        <div class="a-content">
          <router-view v-slot="{ Component }">
            <component :is="Component" :key="viewKey" :initial-exam-id="gradingExamId" @navigate="switchTab" @goto-grading="gotoGrading" :me="me" @password-changed="fetchMe" @machine-changed="loadMachine" />
          </router-view>
        </div>
      </div>
    </template>

    <IdentitySetup v-model:show="showIdentity" required @saved="onIdentitySaved" />
  </div>
</template>

<script setup lang="ts">
import { reactive, ref, computed, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { adminApi, ApiError, setCsrfToken } from '../shared/api'
import { adminTabs } from './router'
import IdentitySetup from './IdentitySetup.vue'
import { bindingBadge, bindingState, clearBindingState, refreshBinding } from '../shared/binding'

const route = useRoute()
const router = useRouter()
const tabs = adminTabs

const booted = ref(false)
const me = ref<any>(null)
const tab = computed(() => (route.meta.tab as string) || 'overview')
const gradingExamId = computed(() => (route.query.exam_id as string) || '')
const busy = ref(false)
const loginError = ref('')
const pwError = ref('')
const loginForm = reactive({ username: 'admin', password: '' })
const pwForm = reactive({ old: '', n1: '', n2: '' })
const setup = ref<any>({ needs_setup: false, local: false, default_username: 'admin' })
const setupForm = reactive({ username: 'admin', password: '', confirm: '' })
const setupError = ref('')
const loginMode = ref<'login' | 'recover'>('login')
const recoverForm = reactive({ password: '', confirm: '' })
const recoverError = ref('')
const showIdentity = ref(false)
let identityChecked = false
const machine = reactive({ school: '', roomName: '' })

const currentTabLabel = computed(() => tabs.find((t) => t.key === tab.value)?.label || '')
const bindBadgeInfo = computed(() => (bindingState.value ? bindingBadge(bindingState.value.status) : null))
const bindMessage = computed(() => bindingState.value?.message || '')

function switchTab(key: string) {
  if (tabs.some((x) => x.key === key)) router.push({ name: key })
}

function gotoGrading(examID: string) {
  router.push({ name: 'grading', query: examID ? { exam_id: examID } : {} })
}

async function fetchMe() {
  try {
    const data = await adminApi<any>('GET', '/api/admin/me')
    setCsrfToken(data.csrf_token || '')
    me.value = data
    if (!data.must_change) {
      await checkIdentityNeeded()
      await loadMachine()
    }
  } catch (e: any) {
    setCsrfToken('')
    me.value = null
    identityChecked = false
    machine.school = ''
    machine.roomName = ''
    clearBindingState()
  }
}

// 首次登录（本机学校与机房均未设置）时引导选择
async function checkIdentityNeeded() {
  if (identityChecked) return
  identityChecked = true
  try {
    const s = await adminApi<any>('GET', '/api/admin/settings')
    if (!s.school || !s.room_id) showIdentity.value = true
  } catch (e) {
    /* ignore */
  }
}

const viewKey = ref(0)

function onIdentitySaved() {
  loadMachine()
  // 重新挂载当前页面，让设置/概览/上报等页面重新拉取刚保存的学校与机房
  viewKey.value++
}

async function loadMachineInfo() {
  try {
    const info = await adminApi<any>('GET', '/api/admin/info')
    machine.school = info.school || ''
    machine.roomName = info.room_name || ''
  } catch (e) {
    /* ignore */
  }
}

async function loadMachine() {
  await loadMachineInfo()
  // 顶栏同步显示机房绑定状态（待裁决时自动轮询，确认后自动更新）
  try {
    await refreshBinding()
  } catch (e) {
    /* ignore */
  }
}

// 绑定生效（自动通过或管理员裁决通过）后，后端会把本机学校/机房同步为绑定机房，
// 这里刷新顶栏显示，保证右上角学校/机房与绑定状态一致。
watch(
  () => [bindingState.value?.status, bindingState.value?.school, bindingState.value?.room_name] as const,
  ([status, school, roomName]) => {
    if (status !== 'approved') return
    const sch = (school || '').trim()
    const room = (roomName || '').trim()
    if (sch && room && (machine.school !== sch || machine.roomName !== room)) void loadMachineInfo()
  },
)

async function loadSetup() {
  try {
    const st = await adminApi<any>('GET', '/api/admin/setup')
    setup.value = st
    if (st.needs_setup && st.local) {
      const cur = (setupForm.username || '').trim()
      if (!cur) setupForm.username = st.default_username || 'admin'
    }
  } catch (e) {
    setup.value = { needs_setup: false, local: false, default_username: 'admin' }
  }
}

async function reloadSetup() {
  setupError.value = ''
  await loadSetup()
  if (!setup.value.needs_setup) await fetchMe()
}

async function doSetup() {
  if (busy.value) return
  setupError.value = ''
  const username = (setupForm.username || '').trim() || 'admin'
  if (setupForm.password.length < 6) {
    setupError.value = '密码至少 6 位'
    return
  }
  if (setupForm.password !== setupForm.confirm) {
    setupError.value = '两次输入的密码不一致'
    return
  }
  busy.value = true
  try {
    const res = await adminApi<any>('POST', '/api/admin/setup', { username, password: setupForm.password })
    setCsrfToken(res.csrf_token || '')
    setupForm.password = ''
    setupForm.confirm = ''
    setup.value = { ...setup.value, needs_setup: false }
    await fetchMe()
    if (!me.value) {
      setCsrfToken('')
      await loadSetup()
      setupError.value = '自动登录失败，请使用刚设置的账号密码登录'
    }
  } catch (e: any) {
    setupError.value = e.message || '初始化失败'
    await loadSetup()
  } finally {
    busy.value = false
  }
}

function openRecover() {
  loginError.value = ''
  recoverError.value = ''
  recoverForm.password = ''
  recoverForm.confirm = ''
  loginMode.value = 'recover'
  loadSetup()
}

function closeRecover() {
  loginMode.value = 'login'
  recoverError.value = ''
}

async function doRecover() {
  if (busy.value) return
  recoverError.value = ''
  if (recoverForm.password.length < 6) {
    recoverError.value = '新密码至少 6 位'
    return
  }
  if (recoverForm.password !== recoverForm.confirm) {
    recoverError.value = '两次输入的新密码不一致'
    return
  }
  busy.value = true
  try {
    const res = await adminApi<any>('POST', '/api/admin/recover', { password: recoverForm.password })
    setCsrfToken(res.csrf_token || '')
    recoverForm.password = ''
    recoverForm.confirm = ''
    loginMode.value = 'login'
    await fetchMe()
    if (!me.value) {
      setCsrfToken('')
      loginError.value = '自动登录失败，请使用用户名 admin 和刚设置的新密码登录'
    }
  } catch (e: any) {
    recoverError.value = e.message || '重置失败'
  } finally {
    busy.value = false
  }
}

async function doLogin() {
  if (busy.value) return
  loginError.value = ''
  if (!loginForm.username || !loginForm.password) {
    loginError.value = '请输入用户名和密码'
    return
  }
  busy.value = true
  try {
    await adminApi('POST', '/api/admin/login', { username: loginForm.username, password: loginForm.password })
    loginForm.password = ''
    await fetchMe()
  } catch (e: any) {
    loginError.value = e.message || '登录失败'
  } finally {
    busy.value = false
  }
}

async function doChangePw() {
  if (busy.value) return
  pwError.value = ''
  if (!pwForm.old || !pwForm.n1) {
    pwError.value = '请填写原密码和新密码'
    return
  }
  if (pwForm.n1.length < 6) {
    pwError.value = '新密码至少 6 位'
    return
  }
  if (pwForm.n1 !== pwForm.n2) {
    pwError.value = '两次输入的新密码不一致'
    return
  }
  busy.value = true
  try {
    await adminApi('POST', '/api/admin/password', { old_password: pwForm.old, new_password: pwForm.n1 })
    pwForm.old = pwForm.n1 = pwForm.n2 = ''
    await fetchMe()
  } catch (e: any) {
    pwError.value = e.message || '修改失败'
  } finally {
    busy.value = false
  }
}

async function doLogout() {
  try {
    await adminApi('POST', '/api/admin/logout')
  } catch (e) {
    /* ignore */
  }
  setCsrfToken('')
  me.value = null
  identityChecked = false
  clearBindingState()
  showIdentity.value = false
  router.push({ name: 'overview' })
  loginMode.value = 'login'
  loginError.value = ''
  booted.value = true
  await loadSetup()
}

onMounted(async () => {
  await fetchMe()
  await loadSetup()
  booted.value = true
})
</script>

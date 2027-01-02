import { ref } from 'vue'
import { adminApi } from './api'

// 机房绑定状态由管理台顶栏与「数据中心上报」页共享，
// 统一在这里加载与轮询，避免两处重复向数据中心查询。
export const bindingState = ref<any>(null)

let pollTimer: number | null = null
let pendingRequest: Promise<any> | null = null

function startPoll() {
  if (pollTimer !== null) return
  pollTimer = window.setInterval(() => {
    void refreshBinding().catch(() => {
      /* 下次轮询重试；错误由调用方通过 refreshBinding 感知 */
    })
  }, 2000)
}

export function stopBindingPoll() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

export function setBindingState(st: any) {
  bindingState.value = st
  if (st?.status === 'pending') startPoll()
  else stopBindingPoll()
}

export function clearBindingState() {
  stopBindingPoll()
  bindingState.value = null
}

export function refreshBinding(): Promise<any> {
  if (pendingRequest) return pendingRequest
  pendingRequest = adminApi<any>('GET', '/api/admin/report/binding')
    .then((st) => {
      setBindingState(st)
      return st
    })
    .finally(() => {
      pendingRequest = null
    })
  return pendingRequest
}

export function bindingBadge(status?: string): { cls: string; text: string } {
  switch (status) {
    case 'approved':
      return { cls: 'ok', text: '已绑定' }
    case 'pending':
      return { cls: 'warn', text: '等待管理员确认' }
    case 'rejected':
      return { cls: 'err', text: '申请被拒绝' }
    case 'revoked':
      return { cls: 'err', text: '绑定已失效' }
    default:
      return { cls: 'info', text: '未绑定' }
  }
}

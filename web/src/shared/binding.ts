import { ref } from 'vue'
import { adminApi } from './api'

// 机房绑定状态由管理台顶栏与页面共享，统一在这里加载。
export const bindingState = ref<any>(null)

export function setBindingState(st: any) {
  bindingState.value = st
}

export function clearBindingState() {
  bindingState.value = null
}

export function refreshBinding(): Promise<any> {
  return adminApi<any>('GET', '/api/admin/report/binding').then((st) => {
    setBindingState(st)
    return st
  })
}

export function bindingBadge(status?: string): { cls: string; text: string } {
  if (status === 'approved') return { cls: 'ok', text: '已绑定' }
  return { cls: 'info', text: '未绑定' }
}

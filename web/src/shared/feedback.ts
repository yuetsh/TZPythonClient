import { useDialog, useMessage } from 'naive-ui'

export function useFeedback() {
  const message = useMessage()
  const dialog = useDialog()

  function confirm(content: string, title = '请确认'): Promise<boolean> {
    return new Promise((resolve) => {
      let settled = false
      const done = (v: boolean) => {
        if (!settled) {
          settled = true
          resolve(v)
        }
      }
      dialog.warning({
        title,
        content,
        positiveText: '确定',
        negativeText: '取消',
        onPositiveClick: () => done(true),
        onNegativeClick: () => done(false),
        onClose: () => done(false),
        onMaskClick: () => done(false),
      })
    })
  }

  return {
    message,
    dialog,
    confirm,
    ok: (text: string) => message.success(text),
    info: (text: string) => message.info(text),
    warn: (text: string) => message.warning(text),
    error: (text: string) => message.error(text),
  }
}

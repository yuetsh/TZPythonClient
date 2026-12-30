import type { Completion, CompletionContext, CompletionResult, CompletionSource } from '@codemirror/autocomplete'
import type { EditorView } from '@codemirror/view'
import { pythonCompletions } from './pythonCompletions'

/**
 * Python 中文补全提示（参考 OJ2 的实现）：
 * 输入或按 Ctrl-Space 时给出内置函数、关键字、常用方法的名称与中文说明；
 * 函数/方法补全成 `print()` 这种形式，并把光标放进括号里。
 */
export const pythonHintCompletion: CompletionSource = async (
  context: CompletionContext,
): Promise<CompletionResult | null> => {
  const word = context.matchBefore(/\w+/)
  if (!word && !context.explicit) return null

  const options: Completion[] = pythonCompletions.map((completion) => {
    const item = completion
    const insertText = typeof item.apply === 'string' ? item.apply : item.label
    const cursorOffset = insertText.includes('(') ? insertText.indexOf('(') + 1 : insertText.length

    if ((item.type === 'function' || item.type === 'method') && insertText.includes(')')) {
      return {
        ...item,
        apply: (view: EditorView, _completion: Completion, from: number, to: number) => {
          view.dispatch({
            changes: { from, to, insert: insertText },
            selection: { anchor: from + cursorOffset },
          })
        },
      }
    }
    return item
  })

  return {
    from: word ? word.from : context.pos,
    options,
    validFor: /^\w+$/,
  }
}

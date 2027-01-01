const KEYWORDS = new Set([
  'False', 'None', 'True', 'and', 'as', 'assert', 'async', 'await', 'break', 'class', 'continue',
  'def', 'del', 'elif', 'else', 'except', 'finally', 'for', 'from', 'global', 'if', 'import', 'in',
  'is', 'lambda', 'nonlocal', 'not', 'or', 'pass', 'raise', 'return', 'try', 'while', 'with', 'yield',
])

const BUILTINS = new Set([
  'abs', 'all', 'any', 'bin', 'bool', 'chr', 'dict', 'dir', 'divmod', 'enumerate', 'eval', 'filter',
  'float', 'format', 'getattr', 'hasattr', 'hash', 'hex', 'id', 'input', 'int', 'isinstance', 'issubclass',
  'iter', 'len', 'list', 'map', 'max', 'min', 'next', 'object', 'oct', 'open', 'ord', 'pow', 'print',
  'range', 'repr', 'reversed', 'round', 'set', 'setattr', 'slice', 'sorted', 'str', 'sum', 'super',
  'tuple', 'type', 'vars', 'zip', 'Exception', 'ValueError', 'TypeError', 'IndexError', 'KeyError',
  'ZeroDivisionError', 'StopIteration', 'RuntimeError', 'NameError', 'AttributeError',
])

function esc(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}

function span(cls: string, text: string): string {
  return `<span class="${cls}">${esc(text)}</span>`
}

/** 轻量 Python 语法高亮，返回可直接用于 v-html 的 HTML（所有文本均转义）。 */
export function highlightPython(code: string): string {
  let out = ''
  let i = 0
  const n = code.length
  let prevWord = ''
  while (i < n) {
    const ch = code[i]
    const rest = code.slice(i)

    // 注释
    if (ch === '#') {
      let j = code.indexOf('\n', i)
      if (j < 0) j = n
      out += span('tok-com', code.slice(i, j))
      i = j
      continue
    }

    // 三引号字符串
    if (rest.startsWith('"""') || rest.startsWith("'''")) {
      const q = rest.slice(0, 3)
      let j = code.indexOf(q, i + 3)
      j = j < 0 ? n : j + 3
      out += span('tok-str', code.slice(i, j))
      i = j
      prevWord = ''
      continue
    }

    // 普通字符串
    if (ch === '"' || ch === "'") {
      let j = i + 1
      while (j < n && code[j] !== ch && code[j] !== '\n') {
        if (code[j] === '\\') j++
        j++
      }
      if (j < n && code[j] === ch) j++
      out += span('tok-str', code.slice(i, j))
      i = j
      prevWord = ''
      continue
    }

    // 数字
    if (/[0-9]/.test(ch) || (ch === '.' && /[0-9]/.test(code[i + 1] || ''))) {
      let j = i + 1
      while (j < n && /[0-9a-fA-FxXoObB._]/.test(code[j])) j++
      out += span('tok-num', code.slice(i, j))
      i = j
      prevWord = ''
      continue
    }

    // 标识符 / 关键字
    if (/[A-Za-z_]/.test(ch)) {
      let j = i + 1
      while (j < n && /[A-Za-z0-9_]/.test(code[j])) j++
      const word = code.slice(i, j)
      if (KEYWORDS.has(word)) {
        out += span('tok-kw', word)
        prevWord = word
      } else if (prevWord === 'def' || prevWord === 'class') {
        out += span('tok-def', word)
        prevWord = ''
      } else if (BUILTINS.has(word)) {
        out += span('tok-bi', word)
        prevWord = ''
      } else {
        // 后面紧跟括号视为函数调用
        let k = j
        while (k < n && (code[k] === ' ' || code[k] === '\t')) k++
        if (code[k] === '(') out += span('tok-fn', word)
        else out += esc(word)
        prevWord = ''
      }
      i = j
      continue
    }

    // 空白直接输出
    if (/\s/.test(ch)) {
      out += ch
      i++
      continue
    }

    // 运算符
    if ('+-*/%=<>!&|^~@:'.includes(ch)) {
      let j = i + 1
      while (j < n && '+-*/%=<>!&|^~@:'.includes(code[j])) j++
      out += span('tok-op', code.slice(i, j))
      i = j
      prevWord = ''
      continue
    }

    out += esc(ch)
    i++
  }
  return out
}

const stemCache = new Map<string, string>()

/**
 * 对题干富文本中的代码块（pre/code）做 Python 语法高亮，返回可直接用于 v-html 的 HTML。
 * 题干本身由富文本编辑器生成；这里只替换代码块内部文本，其余 HTML 保持不变。
 */
export function highlightStemHtml(html: string): string {
  const src = html || ''
  if (!src.includes('<pre')) return src
  const hit = stemCache.get(src)
  if (hit !== undefined) return hit
  let out = src
  try {
    const doc = new DOMParser().parseFromString(`<div id="__stem_root">${src}</div>`, 'text/html')
    const root = doc.getElementById('__stem_root')
    if (root) {
      root.querySelectorAll('pre').forEach((pre) => {
        const code = pre.querySelector('code')
        const target = code || pre
        target.innerHTML = highlightPython(target.textContent || '')
      })
      out = root.innerHTML
    }
  } catch {
    out = src
  }
  if (stemCache.size > 500) stemCache.clear()
  stemCache.set(src, out)
  return out
}

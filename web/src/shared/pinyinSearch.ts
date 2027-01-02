import { pinyin } from 'pinyin-pro'

export interface NamePinyin {
  /** 全拼（小写、无空格，ü 写作 v） */
  full: string
  /** 姓名中每个汉字拼音的首字母（小写） */
  initials: string
}

const cache = new Map<string, NamePinyin>()

/** 计算姓名的全拼与拼音缩写，按姓名缓存结果。 */
export function namePinyin(name: string): NamePinyin {
  const cached = cache.get(name)
  if (cached) return cached
  const syllables = pinyin(name, {
    toneType: 'none',
    type: 'array',
    mode: 'surname',
    nonZh: 'consecutive',
    v: true,
  })
  const full = syllables.join('').toLowerCase()
  const initials = syllables.map((s) => s.slice(0, 1)).join('').toLowerCase()
  const result = { full, initials }
  cache.set(name, result)
  return result
}

/** 统一查询串：忽略大小写与空白，ü 按 v 处理。 */
export function normalizeSearchQuery(query: string): string {
  return String(query || '')
    .trim()
    .toLowerCase()
    .replace(/[\s\u3000]+/g, '')
    .replace(/ü/g, 'v')
}

/**
 * 判断姓名/准考证号是否匹配搜索词：
 * 支持姓名原文、准考证号、完整拼音（hanke）和拼音缩写（hk）。
 */
export function matchesPersonSearch(person: { name?: string; exam_no?: string }, query: string): boolean {
  const q = normalizeSearchQuery(query)
  if (!q) return true
  const name = String(person.name || '')
  if (name.toLowerCase().includes(q)) return true
  const examNo = String(person.exam_no || '').toLowerCase()
  if (examNo.replace(/\s+/g, '').includes(q)) return true
  const py = namePinyin(name)
  return py.full.includes(q) || py.initials.includes(q)
}

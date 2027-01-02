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

/** 将查询串按空白拆分为多个关键词：忽略大小写，ü 按 v 处理。 */
export function splitSearchTerms(query: string): string[] {
  return String(query || '')
    .toLowerCase()
    .replace(/ü/g, 'v')
    .split(/[\s\u3000]+/)
    .filter(Boolean)
}

function matchTerm(nameLower: string, examNo: string, py: NamePinyin, term: string): boolean {
  return nameLower.includes(term) || examNo.includes(term) || py.full.includes(term) || py.initials.includes(term)
}

/**
 * 判断姓名/准考证号是否匹配搜索词：
 * 支持姓名原文、准考证号、完整拼音（hanke）和拼音缩写（hk）。
 * 多个关键词以空格分隔，可同时搜索多人，匹配任一关键词即命中（OR）。
 */
export function matchesPersonSearch(person: { name?: string; exam_no?: string }, query: string): boolean {
  const terms = splitSearchTerms(query)
  if (!terms.length) return true
  const name = String(person.name || '')
  const nameLower = name.toLowerCase()
  const examNo = String(person.exam_no || '').toLowerCase().replace(/\s+/g, '')
  const py = namePinyin(name)
  return terms.some((term) => matchTerm(nameLower, examNo, py, term))
}

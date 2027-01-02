import { expect, test } from 'bun:test'
import { matchesPersonSearch, namePinyin, splitSearchTerms } from './pinyinSearch'

test('namePinyin returns full pinyin and initials', () => {
  expect(namePinyin('韩可')).toEqual({ full: 'hanke', initials: 'hk' })
  expect(namePinyin('姜俊雨')).toEqual({ full: 'jiangjunyu', initials: 'jjy' })
  // 姓氏读音与 ü → v
  expect(namePinyin('单雄信')).toEqual({ full: 'shanxiongxin', initials: 'sxx' })
  expect(namePinyin('吕一')).toEqual({ full: 'lvyi', initials: 'ly' })
})

test('splitSearchTerms splits on whitespace, lowercases and maps ü to v', () => {
  expect(splitSearchTerms('  Han Ke ')).toEqual(['han', 'ke'])
  expect(splitSearchTerms('LÜ　YI')).toEqual(['lv', 'yi'])
  expect(splitSearchTerms('   ')).toEqual([])
})

test('matches by chinese, full pinyin, initials and exam number', () => {
  const han = { name: '韩可', exam_no: '2026120101' }
  expect(matchesPersonSearch(han, '韩')).toBe(true)
  expect(matchesPersonSearch(han, 'han')).toBe(true)
  expect(matchesPersonSearch(han, 'HANKE')).toBe(true)
  expect(matchesPersonSearch(han, 'han ke')).toBe(true)
  expect(matchesPersonSearch(han, 'hk')).toBe(true)
  expect(matchesPersonSearch(han, '20261201')).toBe(true)
  expect(matchesPersonSearch(han, '付刚')).toBe(false)
  expect(matchesPersonSearch(han, 'fg')).toBe(false)
  expect(matchesPersonSearch(han, '')).toBe(true)
})

test('space-separated multiple terms search several people at once (OR)', () => {
  const han = { name: '韩可', exam_no: '2026120101' }
  expect(matchesPersonSearch(han, 'h k')).toBe(true)
  expect(matchesPersonSearch(han, 'hanke')).toBe(true)
  expect(matchesPersonSearch(han, '韩 2027')).toBe(true)
  expect(matchesPersonSearch(han, 'hanke fg')).toBe(true)
  expect(matchesPersonSearch(han, 'fg zw')).toBe(false)
})

test('matches surname pronunciation and v spelling', () => {
  expect(matchesPersonSearch({ name: '单雄信' }, 'sxx')).toBe(true)
  expect(matchesPersonSearch({ name: '单雄信' }, 'shan')).toBe(true)
  expect(matchesPersonSearch({ name: '吕一' }, 'lv')).toBe(true)
  expect(matchesPersonSearch({ name: '吕一' }, 'ly')).toBe(true)
})

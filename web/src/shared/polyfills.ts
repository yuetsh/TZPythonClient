// Chrome 91 兼容补丁：部分依赖（TipTap 等）使用了 Chrome 91 之后才提供的内置 API。
// 在所有入口最先导入，保证后续模块（含异步加载的 TipTap）运行时这些方法已存在。
/* eslint-disable @typescript-eslint/no-explicit-any */

const defineMethod = (target: any, key: string, fn: any) => {
  if (target && typeof target[key] !== 'function') {
    Object.defineProperty(target, key, { value: fn, configurable: true, writable: true, enumerable: false })
  }
}

if (typeof (Object as any).hasOwn !== 'function') {
  defineMethod(Object, 'hasOwn', function (obj: any, prop: PropertyKey) {
    if (obj === null || obj === undefined) throw new TypeError('Cannot convert undefined or null to object')
    return Object.prototype.hasOwnProperty.call(Object(obj), prop)
  })
}

defineMethod(Array.prototype, 'at', function (this: any[], n: number) {
  n = Math.trunc(Number(n)) || 0
  if (n < 0) n += this.length
  if (n < 0 || n >= this.length) return undefined
  return this[n]
})

defineMethod(String.prototype, 'at', function (this: string, n: number) {
  n = Math.trunc(Number(n)) || 0
  if (n < 0) n += this.length
  if (n < 0 || n >= this.length) return undefined
  return this.charAt(n)
})

defineMethod(Array.prototype, 'findLast', function (this: any[], pred: any, thisArg?: any) {
  if (typeof pred !== 'function') throw new TypeError('callback is not a function')
  for (let i = this.length - 1; i >= 0; i--) {
    if (pred.call(thisArg, this[i], i, this)) return this[i]
  }
  return undefined
})

defineMethod(Array.prototype, 'findLastIndex', function (this: any[], pred: any, thisArg?: any) {
  if (typeof pred !== 'function') throw new TypeError('callback is not a function')
  for (let i = this.length - 1; i >= 0; i--) {
    if (pred.call(thisArg, this[i], i, this)) return i
  }
  return -1
})

defineMethod(Array.prototype, 'toSorted', function (this: any[], compareFn?: any) {
  return Array.prototype.slice.call(this).sort(compareFn)
})

defineMethod(Array.prototype, 'toReversed', function (this: any[]) {
  return Array.prototype.slice.call(this).reverse()
})

defineMethod(Array.prototype, 'toSpliced', function (this: any[], ...args: any[]) {
  const copy = Array.prototype.slice.call(this)
  ;(copy as any).splice(...args)
  return copy
})

defineMethod(Array.prototype, 'with', function (this: any[], index: number, value: any) {
  const copy = Array.prototype.slice.call(this)
  const n = Math.trunc(Number(index)) || 0
  const i = n < 0 ? copy.length + n : n
  if (i < 0 || i >= copy.length) throw new RangeError('Invalid index')
  copy[i] = value
  return copy
})

if (typeof (globalThis as any).structuredClone !== 'function') {
  ;(globalThis as any).structuredClone = function (value: any) {
    return JSON.parse(JSON.stringify(value))
  }
}

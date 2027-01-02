import { describe, expect, test } from 'bun:test'
import { createSaveBarrier } from './saveBarrier'

describe('createSaveBarrier', () => {
  test('wait waits for the latest slow save', async () => {
    const barrier = createSaveBarrier()
    let release!: () => void
    const slow = new Promise<void>((resolve) => {
      release = resolve
    })
    barrier.track(slow)

    let settled = false
    const waiting = barrier.wait().then(() => {
      settled = true
    })
    await Promise.resolve()
    expect(settled).toBe(false)
    release()
    await waiting
    expect(settled).toBe(true)
  })

  test('a newer save replaces the tracked promise and failures do not block waiting', async () => {
    const barrier = createSaveBarrier()
    const failed = Promise.reject(new Error('network'))
    barrier.track(failed)
    await barrier.wait()

    let release!: () => void
    const next = new Promise<void>((resolve) => {
      release = resolve
    })
    barrier.track(next)
    let waited = false
    const waiting = barrier.wait().then(() => {
      waited = true
    })
    await Promise.resolve()
    expect(waited).toBe(false)
    release()
    await waiting
    expect(waited).toBe(true)
    barrier.reset()
    await barrier.wait()
  })

  test('submission step runs only after the slow save completes', async () => {
    const barrier = createSaveBarrier()
    const order: string[] = []
    let releaseSave!: () => void
    const save = new Promise<void>((resolve) => {
      releaseSave = resolve
    }).then(() => {
      order.push('save')
    })
    barrier.track(save)
    const submit = barrier.wait().then(() => {
      order.push('submit')
    })
    await Promise.resolve()
    expect(order).toEqual([])
    releaseSave()
    await Promise.all([save, submit])
    expect(order).toEqual(['save', 'submit'])
  })
})

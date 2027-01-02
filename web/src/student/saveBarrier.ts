// 跟踪学生端最近一次草稿保存，供自动交卷前等待保存回执。
export interface SaveBarrier {
  track(promise: Promise<unknown>): void
  wait(): Promise<void>
  reset(): void
}

export function createSaveBarrier(): SaveBarrier {
  let latest: Promise<void> = Promise.resolve()
  return {
    track(promise) {
      latest = Promise.resolve(promise).then(
        () => undefined,
        () => undefined,
      )
    },
    async wait() {
      await latest
    },
    reset() {
      latest = Promise.resolve()
    },
  }
}

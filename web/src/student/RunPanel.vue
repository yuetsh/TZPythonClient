<template>
  <div class="run-panel">
    <div class="run-input">
      <div class="muted">{{ inputHint }}</div>
      <n-input
        :value="modelValue"
        type="textarea"
        :autosize="{ minRows: 1, maxRows: 4 }"
        :placeholder="placeholder"
        style="font-family: Consolas, 'Courier New', monospace; font-size: 15px"
        @update:value="(v: string) => emit('update:modelValue', v)"
      />
    </div>
    <div class="run-bar">
      <n-button size="small" :loading="!!result?.running" :disabled="!!result?.running || disabled" @click="emit('run')">运行测试</n-button>
      <span v-if="disabled && !result?.running" class="hint">已有试运行正在执行，请稍候</span>
      <span v-else class="hint">用当前代码试运行，不计入成绩</span>
    </div>
    <div v-if="result?.running" class="run-queue">
      <template v-if="queue?.state === 'queued'">
        {{ (queue.position || 1) > 1 ? `正在排队，前方 ${(queue.position || 1) - 1} 个试运行请求` : '正在排队，等待执行' }}
      </template>
      <template v-else-if="queue?.state === 'running'">正在执行代码…</template>
      <template v-else>正在提交运行请求…</template>
    </div>
    <div v-if="result && !result.running" class="run-result">
      <div class="run-head">
        <span class="run-status" :class="statusClass(result.status)">{{ statusLabel(result.status) }}</span>
        <span class="muted">用时 {{ result.duration_ms || 0 }} ms</span>
        <span v-if="result.status === 'failed' && result.exit_code >= 0" class="muted">退出码 {{ result.exit_code }}</span>
      </div>
      <div v-if="result.stdout" class="run-block">
        <div class="muted">输出</div>
        <pre>{{ result.stdout }}</pre>
      </div>
      <div v-if="result.stderr" class="run-block">
        <div class="muted">错误信息</div>
        <pre class="err">{{ result.stderr }}</pre>
      </div>
      <div v-if="!result.stdout && !result.stderr" class="muted">（无输出）</div>
    </div>
  </div>
</template>

<script setup lang="ts">
defineProps<{
  modelValue: string
  result: any
  inputHint?: string
  placeholder?: string
  disabled?: boolean
  queue?: any
}>()
const emit = defineEmits<{
  (e: 'update:modelValue', v: string): void
  (e: 'run'): void
}>()

function statusLabel(st: string) {
  const m: Record<string, string> = { success: '运行成功', failed: '运行失败', timeout: '运行超时', error: '运行出错' }
  return m[st] || '运行结束'
}
function statusClass(st: string) {
  if (st === 'success') return 'ok'
  if (st === 'timeout') return 'warn'
  return 'err'
}
</script>

<template>
  <div class="paper-preview">
    <div class="row" style="margin-bottom: 12px; flex-wrap: wrap">
      <strong style="font-size: 17px">{{ paper.title }}</strong>
      <span class="tag">{{ (paper.questions || []).length }} 题</span>
      <span class="tag">总分 {{ totalScore }}</span>
      <span class="tag">时长 {{ paper.duration_min }} 分钟</span>
      <span v-if="paper.multiple_partial" class="tag">多选少选得一半分</span>
    </div>

    <div v-for="(q, qi) in paper.questions || []" :key="q.id" class="card q-preview" style="padding: 14px 16px; margin-bottom: 12px">
      <div class="row" style="margin-bottom: 8px">
        <span class="q-no">{{ qi + 1 }}</span>
        <strong class="mono">{{ q.id }}</strong>
        <span class="tag">{{ typeLabel(q.type) }}</span>
        <span v-if="q.scoring === 'void'" class="badge warn">作废（原 {{ q.score }} 分）</span>
        <span v-else-if="q.scoring === 'full_credit'" class="badge warn">全员给分 {{ q.score }} 分</span>
        <span v-else class="muted">{{ q.score }} 分</span>
      </div>

      <div class="qstem-view" v-html="highlightStemHtml(q.stem)"></div>

      <!-- 单选 / 多选 -->
      <template v-if="q.type === 'single' || q.type === 'multiple'">
        <div v-for="o in q.options || []" :key="o.key" class="opt-view">
          <span class="opt-key-view">{{ o.key }}.</span>{{ o.text }}
        </div>
        <div v-if="q.type === 'multiple'" class="form-hint" style="margin-top: 6px">多选题（少选得一半分时多选规则以考试设置为准）</div>
      </template>

      <!-- 判断 -->
      <template v-else-if="q.type === 'judge'">
        <div class="muted" style="margin-top: 8px">判断题</div>
      </template>

      <!-- 代码填空 -->
      <template v-else-if="q.type === 'blank'">
        <div class="muted" style="margin: 8px 0 4px">代码模板：</div>
        <pre class="code-block"><code v-html="highlightPython(q.code_template || '')"></code></pre>
        <div class="muted" style="font-size: 13px">共 {{ (q.blanks || []).length }} 个空</div>
      </template>

      <!-- 程序题 -->
      <template v-else-if="q.type === 'program'">
        <div class="row" style="margin-top: 8px">
          <span class="muted">运行时限：{{ q.time_limit_ms || 2000 }} ms</span>
        </div>
        <div v-if="q.test_cases && q.test_cases.length" class="muted" style="margin-top: 6px">测试用例（{{ q.test_cases.length }} 个）：</div>
        <div v-for="(tc, ti) in q.test_cases || []" :key="ti" style="margin-top: 6px">
          <div class="muted" style="font-size: 12px">用例 {{ ti + 1 }} 输入：</div>
          <pre class="out-block">{{ tc.input || '（空）' }}</pre>
          <div class="muted" style="font-size: 12px; margin-top: 4px">期望输出：</div>
          <pre class="out-block">{{ tc.output || '（空）' }}</pre>
        </div>
        <template v-if="q.starter_code">
          <div class="muted" style="margin-top: 8px">初始代码模板：</div>
          <pre class="code-block"><code v-html="highlightPython(q.starter_code)"></code></pre>
        </template>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { highlightPython, highlightStemHtml } from '../shared/highlight'

const props = defineProps<{ paper: any }>()

const totalScore = computed(() => {
  let s = 0
  for (const q of props.paper?.questions || []) if (q.scoring !== 'void') s += Number(q.score) || 0
  return Math.round(s * 100) / 100
})

function typeLabel(t: string) {
  const m: Record<string, string> = { single: '单选题', multiple: '多选题', judge: '判断题', blank: '代码填空题', program: '程序题' }
  return m[t] || t
}
</script>

<style scoped>
.q-no { width: 24px; height: 24px; border-radius: 999px; background: var(--primary); color: #fff; font-weight: 700; font-size: 13px; display: inline-flex; align-items: center; justify-content: center; flex: none; }
.opt-view { border: 1px solid var(--line); border-radius: 8px; padding: 7px 10px; margin-top: 6px; display: flex; align-items: flex-start; gap: 4px; flex-wrap: wrap; }
.opt-key-view { font-weight: 600; flex: none; }
</style>

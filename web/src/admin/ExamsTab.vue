<template>
  <div>
    <!-- 试卷列表 -->
    <template v-if="!editing">
      <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>
      <div class="panel">
        <div class="panel-title-row">
          <h3>试卷与考试</h3>
          <div class="actions">
            <n-button @click="load">刷新</n-button>
            <n-button @click="openCenterModal">从数据中心拉取</n-button>
            <n-button type="primary" @click="newExam">新建试卷</n-button>
          </div>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th style="width: 56px">序号</th><th>标题</th><th>状态</th><th>场次</th><th>时长</th><th>题数</th><th>总分</th><th>提交</th><th>更新时间</th><th style="width: 300px">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(e, idx) in exams" :key="e.id">
                <td class="muted">{{ idx + 1 }}</td>
                <td><strong>{{ e.title }}</strong>
                  <span v-if="e.source === 'center'" class="tag" style="margin-left: 6px">数据中心</span>
                  <div class="muted mono" style="font-size: 12px">{{ e.id }}</div>
                </td>
                <td><n-tag size="small" :type="statusType(e.status)" :bordered="false" round>{{ statusLabel(e.status) }}</n-tag></td>
                <td>{{ e.session_count || 0 }}</td>
                <td>{{ e.duration_min }} 分钟</td>
                <td>{{ e.question_count }}</td>
                <td>{{ e.total_score }}</td>
                <td>{{ e.submitted_count }} / {{ e.submission_count }}</td>
                <td class="muted" style="font-size: 12px">{{ fmtDateTime(e.updated_at) }}</td>
                <td>
                  <div class="actions">
                    <n-button v-if="e.source === 'center'" size="small" @click="openPreview(e.id)">预览</n-button>
                    <n-button v-else-if="!e.session_count && e.status !== 'running' && e.status !== 'ended'" size="small" @click="openEdit(e.id)">编辑</n-button>
                    <n-button v-if="e.source === 'center' && !e.answers_ready && e.status === 'ended'" size="small" :loading="fetchingAnswersId === e.id" :disabled="!!fetchingAnswersId" @click="fetchAnswers(e)">获取答案并判分</n-button>
                    <n-button size="small" type="primary" @click="openSessionModal(e)">安排场次</n-button>
                    <n-button v-if="e.status === 'ended' || e.submitted_count > 0" size="small" @click="emit('goto-grading', e.id)">阅卷 / 成绩</n-button>
                    <n-button v-if="e.status !== 'running' && e.submission_count === 0 && !e.session_count" size="small" type="error" secondary @click="deleteExam(e)">删除</n-button>
                  </div>
                </td>
              </tr>
              <tr v-if="exams.length === 0"><td colspan="10" class="empty">还没有试卷，点击右上角“新建试卷”开始出题</td></tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- 考试场次 -->
      <div class="panel" style="margin-top: 16px">
        <div class="panel-title-row">
          <h3>考试场次</h3>
          <div class="muted" style="font-size: 13px">同一考生的场次时间不能重叠</div>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th style="width: 56px">序号</th><th>场次</th><th>试卷</th><th>考生</th><th>考试时间</th><th>状态</th><th>提交</th><th style="width: 380px">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(ss, idx) in sessions" :key="ss.id">
                <td class="muted">{{ idx + 1 }}</td>
                <td><strong>{{ ss.name }}</strong><div class="muted mono" style="font-size: 12px">{{ ss.id }}</div></td>
                <td>{{ ss.exam_title }}</td>
                <td>{{ ss.student_count }} 人</td>
                <td style="font-size: 12px">
                  <div>{{ fmtShort(ss.start_at) }}</div>
                  <div class="muted">至 {{ fmtShort(ss.end_at) }}</div>
                </td>
                <td>
                  <n-tag size="small" :type="sessionStatusType(ss.status)" :bordered="false" round>{{ sessionStatusLabel(ss.status) }}</n-tag>
                  <span v-if="ss.status === 'running'" class="muted" style="font-size: 12px; margin-left: 6px">剩 {{ fmtRemain(ss.remaining_seconds) }}</span>
                </td>
                <td>{{ ss.submitted_count }} / {{ ss.submission_count }}</td>
                <td>
                  <div class="actions" style="flex-wrap: nowrap">
                    <n-button v-if="ss.status === 'scheduled'" size="small" @click="openSessionSettings(ss)">编辑场次</n-button>
                    <n-button v-if="ss.status === 'scheduled' || ss.status === 'running'" size="small" @click="openSessionStudents(ss)">考生名单</n-button>
                    <n-button v-if="ss.status === 'running'" size="small" @click="extendSession(ss)">延时</n-button>
                    <n-button v-if="ss.status !== 'ended'" size="small" type="error" secondary @click="endSession(ss)">结束</n-button>
                    <n-button v-if="ss.status !== 'running' && ss.submission_count === 0" size="small" type="error" secondary @click="deleteSession(ss)">删除</n-button>
                  </div>
                </td>
              </tr>
              <tr v-if="sessions.length === 0"><td colspan="8" class="empty">还没有考试场次，请在试卷列表中点击“安排场次”</td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <!-- 试卷编辑 -->
    <template v-else>
      <div class="panel">
        <div class="panel-title-row">
          <h3>{{ form.id ? '编辑试卷' : '新建试卷' }}</h3>
          <div class="actions">
            <n-button @click="editing = false">返回列表</n-button>
            <n-button type="primary" :disabled="saving" :loading="saving" @click="saveExam">{{ saving ? '保存中…' : '保存试卷' }}</n-button>
          </div>
        </div>
        <n-alert v-if="editError" type="error" :bordered="false" style="margin-bottom: 12px">{{ editError }}</n-alert>
        <div class="form-row">
          <label>考试标题</label>
          <div class="ctl"><n-input v-model:value="form.title" placeholder="如：2026 学年第一学期 Python 技能测试" :maxlength="120" /></div>
        </div>
        <div class="form-row">
          <label>考试时长（分钟）</label>
          <div class="ctl" style="display: flex; gap: 16px; align-items: center; flex-wrap: wrap">
            <n-input-number v-model:value="form.duration_min" :min="1" :max="600" style="width: 130px" />
            <n-checkbox v-model:checked="form.multiple_partial">多选题少选得一半分（错选 0 分）</n-checkbox>
          </div>
        </div>
      </div>

      <div v-for="(q, qi) in form.questions" :key="q._key" class="panel q-edit">
        <div class="panel-title-row">
          <div class="row">
            <strong>第 {{ qi + 1 }} 题</strong>
            <span class="tag">{{ typeLabel(q.type) }}</span>
          </div>
          <div class="actions">
            <n-button size="small" :disabled="qi === 0" @click="moveQ(qi, -1)">上移</n-button>
            <n-button size="small" :disabled="qi === form.questions.length - 1" @click="moveQ(qi, 1)">下移</n-button>
            <n-button size="small" type="error" secondary @click="removeQ(qi)">删除</n-button>
          </div>
        </div>
        <div class="form-row">
          <label>题号 / 类型 / 分值</label>
          <div class="ctl row">
            <n-input v-model:value="q.id" placeholder="题号" style="width: 110px" />
            <n-select :value="q.type" :options="typeOptions" style="width: 140px" @update:value="(v: string) => changeQType(q, v)" />
            <n-input-number v-model:value="q.score" :min="0.5" :step="0.5" style="width: 120px" />
            <span class="muted">分</span>
          </div>
        </div>
        <div class="form-row" style="align-items: flex-start">
          <label style="padding-top: 6px">题干（富文本）</label>
          <div class="ctl"><RichEditor v-model="q.stem" /></div>
        </div>

        <!-- 单选 / 多选 -->
        <template v-if="q.type === 'single' || q.type === 'multiple'">
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">选项（勾选正确答案）</label>
            <div class="ctl stack">
              <div v-for="(o, oi) in q.options" :key="oi" class="opt-row">
                <n-radio
                  v-if="q.type === 'single'"
                  :checked="Array.isArray(q.answer) && q.answer[0] === o.key"
                  @update:checked="(v: boolean) => v && (q.answer = [o.key])"
                />
                <n-checkbox
                  v-else
                  :checked="Array.isArray(q.answer) && q.answer.includes(o.key)"
                  @update:checked="(v: boolean) => toggleMultiple(q, o.key, v)"
                />
                <n-input class="opt-key" :value="o.key" size="small" style="width: 70px" placeholder="A" @update:value="(v: string) => changeOptionKey(q, oi, v)" />
                <n-input class="opt-text" v-model:value="o.text" placeholder="选项内容" />
                <n-button size="small" type="error" secondary @click="removeOption(q, oi)">删</n-button>
              </div>
              <div>
                <n-button size="small" @click="addOption(q)">+ 添加选项</n-button>
                <span class="form-hint" style="margin-left: 8px">已选答案：{{ Array.isArray(q.answer) && q.answer.length ? q.answer.join('、') : '未选' }}</span>
              </div>
            </div>
          </div>
        </template>

        <!-- 判断 -->
        <template v-else-if="q.type === 'judge'">
          <div class="form-row">
            <label>正确答案</label>
            <div class="ctl" style="max-width: 200px">
              <n-radio-group v-model:value="q.answer">
                <n-radio :value="true">正确</n-radio>
                <n-radio :value="false">错误</n-radio>
              </n-radio-group>
            </div>
          </div>
        </template>

        <!-- 代码填空 -->
        <template v-else-if="q.type === 'blank'">
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">代码模板</label>
            <div class="ctl">
              <CodeEditor v-model="q.code_template" placeholder="填写 Python 代码，用 {{1}}、{{2}} 表示第 1、2 空，例如：print({{1}})" height="180px" />
            </div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">填空答案</label>
            <div class="ctl stack">
              <div v-for="(b, bi) in q.blanks" :key="bi" class="opt-row">
                <span class="muted" style="width: 56px; flex: none">第 {{ bi + 1 }} 空</span>
                <n-input class="opt-text" :value="acceptText(b)" placeholder="可接受答案，多个用 | 分隔，如：2 | 二" @update:value="(v: string) => onAcceptInput(b, v)" />
                <n-checkbox v-model:checked="b.ignore_case" style="flex: none">忽略大小写</n-checkbox>
                <n-button size="small" type="error" secondary @click="q.blanks.splice(bi, 1)">删</n-button>
              </div>
              <div><n-button size="small" @click="addBlank(q)">+ 添加空</n-button></div>
              <div class="muted" style="font-size: 12px">学生填写内容与答案文本不一致时，会用第一个可接受答案生成参考程序并比较运行输出，输出一致即判对。</div>
            </div>
          </div>
          <div class="form-row">
            <label>运行时限（毫秒）</label>
            <div class="ctl" style="max-width: 200px">
              <n-input-number v-model:value="q.time_limit_ms" :min="100" :max="10000" :step="100" />
            </div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">运行输入 stdin</label>
            <div class="ctl"><n-input v-model:value="q.run_input" type="textarea" :autosize="{ minRows: 2, maxRows: 6 }" placeholder="运行代码模板时提供给 input() 的输入，可留空" style="font-family: Consolas, monospace" /></div>
          </div>
        </template>

        <!-- 程序题 -->
        <template v-else-if="q.type === 'program'">
          <div class="form-row">
            <label>运行时限（毫秒）</label>
            <div class="ctl" style="max-width: 200px">
              <n-input-number v-model:value="q.time_limit_ms" :min="100" :max="10000" :step="100" />
            </div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">测试用例</label>
            <div class="ctl stack">
              <div v-for="(tc, ti) in q.test_cases" :key="ti" style="border: 1px solid var(--line); border-radius: 8px; padding: 10px; background: #fafafa">
                <div class="row" style="margin-bottom: 6px">
                  <span class="muted" style="font-size: 13px">用例 {{ ti + 1 }}</span>
                  <span style="flex: 1"></span>
                  <n-button size="small" type="error" secondary @click="q.test_cases.splice(ti, 1)">删</n-button>
                </div>
                <div style="display: grid; grid-template-columns: 1fr 1fr; gap: 10px">
                  <div>
                    <div class="muted" style="font-size: 12px; margin-bottom: 3px">输入 stdin</div>
                    <n-input v-model:value="tc.input" type="textarea" :autosize="{ minRows: 2, maxRows: 6 }" placeholder="运行时提供给 input() 的输入，可为空" style="font-family: Consolas, monospace" />
                  </div>
                  <div>
                    <div class="muted" style="font-size: 12px; margin-bottom: 3px">期望输出 stdout</div>
                    <n-input v-model:value="tc.output" type="textarea" :autosize="{ minRows: 2, maxRows: 6 }" placeholder="程序应输出的内容（为空表示期望无输出）" style="font-family: Consolas, monospace" />
                  </div>
                </div>
              </div>
              <div><n-button size="small" @click="addTestCase(q)">+ 添加测试用例</n-button></div>
              <div v-if="!q.test_cases || !q.test_cases.length" style="font-size: 12px; color: #b45309">未配置测试用例时仅按程序能否运行成功判分；建议添加输入和期望输出，按输出是否一致判分。</div>
              <div class="muted" style="font-size: 12px">按通过用例比例给分；输出比较忽略行尾空格与末尾空行。</div>
            </div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">初始代码模板</label>
            <div class="ctl"><CodeEditor v-model="q.starter_code" placeholder="可选，学生答题框中的占位提示代码" height="200px" /></div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">参考答案 / 评分要点</label>
            <div class="ctl"><n-input v-model:value="q.reference" type="textarea" :autosize="{ minRows: 4, maxRows: 10 }" placeholder="供 AI 阅卷或人工阅卷参考，不计入学生得分" /></div>
          </div>
        </template>
      </div>

      <div class="panel">
        <div class="row">
          <span>添加题目：</span>
          <n-button size="small" @click="addQ('single')">+ 单选题</n-button>
          <n-button size="small" @click="addQ('multiple')">+ 多选题</n-button>
          <n-button size="small" @click="addQ('judge')">+ 判断题</n-button>
          <n-button size="small" @click="addQ('blank')">+ 代码填空题</n-button>
          <n-button size="small" @click="addQ('program')">+ 程序题(Python)</n-button>
        </div>
        <div class="row" style="margin-top: 14px">
          <span class="muted">共 {{ form.questions.length }} 题，总分 {{ totalScore }} 分</span>
          <span style="flex: 1"></span>
          <n-button @click="editing = false">返回列表</n-button>
          <n-button type="primary" :disabled="saving" :loading="saving" @click="saveExam">{{ saving ? '保存中…' : '保存试卷' }}</n-button>
        </div>
      </div>
    </template>

    <!-- 试卷预览（数据中心拉取的试卷不能修改，且不显示正确答案） -->
    <n-modal v-model:show="previewModal.show" preset="card" :title="'试卷预览' + (previewModal.exam ? ' · ' + previewModal.exam.title : '')" style="max-width: 940px; width: calc(100% - 32px)">
      <div v-if="previewModal.loading" class="empty">加载中…</div>
      <div v-else-if="previewModal.error" class="empty">{{ previewModal.error }}</div>
      <div v-else-if="previewPaper" class="preview-scroll">
        <n-alert type="info" :bordered="false" style="margin-bottom: 12px">该试卷来自数据中心，只能预览，不能修改；正确答案保存在数据中心，不会下发到本机。</n-alert>
        <PaperPreview :paper="previewPaper" />
      </div>
      <template #footer>
        <div style="display: flex; justify-content: flex-end">
          <n-button @click="previewModal.show = false">关闭</n-button>
        </div>
      </template>
    </n-modal>

    <!-- 从数据中心拉取试卷 -->
    <n-modal v-model:show="centerModal.show" preset="card" title="从数据中心拉取试卷" :mask-closable="!centerModal.pullingId" style="max-width: 780px; width: calc(100% - 32px)">
      <div class="row" style="margin-bottom: 10px; align-items: center; flex-wrap: wrap">
        <span class="badge" :class="centerNetBadgeClass">{{ centerNetBadgeText }}</span>
        <span style="flex: 1"></span>
        <n-button size="small" :loading="centerModal.loading" :disabled="!!centerModal.pullingId" @click="loadCenterPapers">刷新</n-button>
      </div>
      <n-alert v-if="centerModal.error" type="error" :bordered="false" style="margin-bottom: 12px">{{ centerModal.error }}</n-alert>

      <div class="muted" style="font-size: 13px; margin-bottom: 10px">
        试卷由数据中心「试卷库」统一维护，拉取后直接导入本机试卷列表（草稿状态）。
      </div>
      <div class="table-wrap">
        <table>
          <thead><tr><th style="width: 56px">序号</th><th>标题</th><th>文件名</th><th>大小</th><th>更新时间</th><th style="width: 100px">操作</th></tr></thead>
          <tbody>
            <tr v-for="(p, idx) in centerModal.papers" :key="p.id">
              <td class="muted">{{ idx + 1 }}</td>
              <td><strong>{{ p.title }}</strong></td>
              <td class="muted break">{{ p.filename }}</td>
              <td class="muted" style="white-space: nowrap">{{ fmtSize(p.size) }}</td>
              <td class="muted" style="font-size: 12px; white-space: nowrap">{{ fmtDateTime(p.updated_at) }}</td>
              <td>
                <n-button size="small" type="primary" :loading="centerModal.pullingId === p.id" :disabled="!!centerModal.pullingId" @click="pullCenterPaper(p)">拉取</n-button>
              </td>
            </tr>
            <tr v-if="centerModal.loading"><td colspan="6" class="empty">正在拉取数据中心试卷列表…</td></tr>
            <tr v-else-if="centerModal.netState === 'failed'"><td colspan="6" class="empty">连接数据中心失败，可点击“刷新”重试</td></tr>
            <tr v-else-if="centerModal.papers.length === 0"><td colspan="6" class="empty">数据中心试卷库暂无试卷</td></tr>
          </tbody>
        </table>
      </div>

      <div class="row" style="justify-content: flex-end; margin-top: 16px; align-items: center">
        <span style="flex: 1"></span>
        <n-button :disabled="!!centerModal.pullingId" @click="centerModal.show = false">关闭</n-button>
      </div>
    </n-modal>

    <!-- 新建场次 / 编辑场次信息 / 编辑考生名单 -->
    <n-modal v-model:show="sessionModal.show" preset="card" :title="sessionModalTitle" :mask-closable="false" style="max-width: 720px; width: calc(100% - 32px)">
      <div v-if="sessionMode === 'full'" class="wizard-steps">
        <span :class="{ active: createStep === 1 }">1 确定场次</span>
        <em>›</em>
        <span :class="{ active: createStep === 2 }">2 确认场次</span>
      </div>
      <div v-if="sessionMode === 'students'" class="preview-info" style="margin-bottom: 12px">
        <div><span class="muted">试卷：</span><strong>{{ sessionModal.examTitle }}</strong></div>
        <div><span class="muted">场次：</span>{{ sessionModal.name || '—' }}</div>
        <div><span class="muted">时间：</span>{{ sessionTimeRangeText }}</div>
      </div>
      <n-alert v-if="sessionMode === 'students' && sessionModal.status === 'running'" type="info" :bordered="false" style="margin-bottom: 10px">
        考试进行中：可以新增考生（迟到/补考），不能移除已登录或已提交/有草稿记录的考生。
      </n-alert>
      <template v-if="sessionMode !== 'students' && (sessionMode !== 'full' || createStep === 1)">
      <div class="start-row">
        <label>场次名称</label>
        <n-input v-model:value="sessionModal.name" placeholder="如：上午第一场（留空自动命名）" :maxlength="60" />
      </div>
      <div class="start-row">
        <label>开始方式</label>
        <n-radio-group v-model:value="sessionModal.startMode">
          <n-radio value="absolute">指定开始时间</n-radio>
          <n-radio value="delay">距现在 X 分钟后开始</n-radio>
        </n-radio-group>
      </div>
      <div class="start-row" v-if="sessionModal.startMode === 'delay'">
        <label>开始时间</label>
        <div class="row" style="align-items: center; gap: 8px; flex-wrap: wrap">
          <span>现在起</span>
          <n-input-number v-model:value="sessionModal.delayMinutes" :min="1" :max="1440" :step="1" style="width: 110px" />
          <span>分钟后开始</span>
          <span class="muted">（预计 {{ delayStartText }} 开始，以确认创建时刻为准）</span>
        </div>
      </div>
      <div class="start-row" v-else>
        <label>开始时间</label>
        <div class="row" style="align-items: center; gap: 8px; flex: 1">
          <n-date-picker
            v-model:value="sessionModal.startDate"
            type="date"
            format="yyyy-MM-dd"
            :clearable="false"
            style="width: 180px"
          />
          <n-time-picker
            v-model:formatted-value="sessionModal.startTime"
            format="HH:mm"
            value-format="HH:mm"
            :clearable="false"
            style="width: 120px"
          />
        </div>
      </div>
      <div class="start-row">
        <label>考试时长</label>
        <div class="row" style="align-items: center; gap: 8px">
          <n-input-number v-model:value="sessionModal.duration" :min="1" :max="600" style="width: 130px" />
          <span class="muted">分钟（默认取试卷时长，可按场次调整）</span>
        </div>
      </div>
      <div class="start-row">
        <label>结束时间</label>
        <span>{{ sessionEndText }}</span>
      </div>
      </template>
      <template v-if="sessionMode === 'full' && createStep === 2">
        <div class="preview-info">
          <div><span class="muted">试卷：</span><strong>{{ sessionModal.examTitle }}</strong></div>
          <div><span class="muted">场次：</span>{{ sessionModal.name || '（留空自动命名）' }}</div>
          <div><span class="muted">时间：</span>{{ sessionPreview.startText }} 至 {{ sessionPreview.endText }}</div>
        </div>
        <div class="muted" style="font-size: 12px; margin-top: 10px">请核对场次信息，确认后创建场次；创建后再在本场次的「考生名单」中选择参加本场的考生。</div>
      </template>
      <template v-if="sessionMode === 'students'">
      <div class="muted" style="margin: 4px 0 10px">
        考生名单（已选 <strong>{{ sessionModal.student_exam_nos.length }}</strong> 人）：只有名单内的学生能看到并参加本场考试；已提交过本试卷的考生标记“已提交”，默认不选中，如需补考可手动勾选
      </div>
      <div class="row" style="margin-bottom: 8px; flex-wrap: wrap">
        <n-input v-model:value="sessionFilter.q" placeholder="搜索姓名 / 准考证号" clearable style="width: 190px" />
        <n-select v-model:value="sessionFilter.class_ids" multiple collapse-tags clearable :options="sessionClassFilterOptions" placeholder="全部班级" style="width: 220px" />
        <span style="flex: 1"></span>
        <n-button size="small" @click="selectAllFilteredStudents">全选当前筛选未提交</n-button>
        <n-button size="small" @click="sessionModal.student_exam_nos = []">清空已选</n-button>
      </div>
      <n-alert v-if="extraSessionStudents.length" type="warning" :bordered="false" style="margin-bottom: 8px">
        本场名单中有 {{ extraSessionStudents.length }} 名已删除学生，无法保存；请取消勾选后保存，或先在学生名单中恢复。
      </n-alert>
      <div v-if="hiddenSelectedCount > 0" class="row" style="margin-bottom: 8px; align-items: center; flex-wrap: wrap">
        <span class="muted" style="font-size: 12px">另有 {{ hiddenSelectedCount }} 名已选考生不在当前筛选范围内</span>
        <n-button size="tiny" @click="removeHiddenSelected">移除筛选外已选</n-button>
      </div>
      <div class="student-pick">
        <n-checkbox-group v-model:value="sessionModal.student_exam_nos">
          <div v-for="st in extraSessionStudents" :key="'extra-' + st.exam_no" class="pick-row">
            <n-checkbox :value="st.exam_no" :label="`${st.name || '未知'}（${st.exam_no}）${st.class_name || '无班级'}`" />
            <span class="muted" style="font-size: 12px; color: #c2410c">已删除</span>
          </div>
          <div v-for="st in filteredSessionStudents" :key="st.exam_no" class="pick-row">
            <n-checkbox :value="st.exam_no" :label="`${st.name}（${st.exam_no}）${st.class_name || '无班级'}`" />
            <span v-if="st.status !== 'active'" class="muted" style="font-size: 12px; color: #c2410c">已禁用，不可加入</span>
            <span v-else-if="submittedExamNoSet.has(st.exam_no)" class="muted" style="font-size: 12px; color: #c2410c">已提交</span>
          </div>
          <div v-if="extraSessionStudents.length === 0 && filteredSessionStudents.length === 0" class="muted" style="padding: 12px">没有符合条件的学生</div>
        </n-checkbox-group>
      </div>
      </template>
      <div class="row" style="justify-content: flex-end; margin-top: 16px">
        <n-button @click="sessionModal.show = false">取消</n-button>
        <template v-if="sessionMode === 'settings'">
          <n-button type="primary" @click="requestSaveSettings">下一步：预览场次</n-button>
        </template>
        <template v-else-if="sessionMode === 'full'">
          <n-button v-if="createStep > 1" @click="createStep--">上一步</n-button>
          <n-button v-if="createStep === 1" type="primary" @click="goCreateStep2">下一步：预览场次</n-button>
          <n-button v-else type="primary" :loading="sessionModal.saving" :disabled="sessionModal.saving" @click="saveSession">{{ sessionModal.saving ? '处理中…' : '确认创建场次' }}</n-button>
        </template>
        <n-button v-else type="primary" @click="requestSaveSession">下一步：预览考生</n-button>
      </div>
    </n-modal>

    <!-- 创建/保存前预览本场考生 -->
    <n-modal v-model:show="sessionPreview.show" preset="card" :title="sessionPreviewTitle" :mask-closable="!sessionModal.saving" style="max-width: 780px; width: calc(100% - 32px)">
      <div class="preview-info">
        <div><span class="muted">试卷：</span><strong>{{ sessionModal.examTitle }}</strong></div>
        <div><span class="muted">场次：</span>{{ sessionModal.name || '（留空自动命名）' }}</div>
        <div><span class="muted">时间：</span>{{ sessionPreview.startText }} 至 {{ sessionPreview.endText }}</div>
        <div><span class="muted">本场考生：</span><strong>{{ sessionPreview.students.length }}</strong> 人</div>
      </div>
      <div class="table-wrap" style="max-height: 360px; overflow-y: auto; border: 1px solid var(--line); border-radius: 8px">
        <table>
          <thead>
            <tr><th style="width: 56px">序号</th><th>班级</th><th>姓名</th><th>准考证号</th><th>备注</th></tr>
          </thead>
          <tbody>
            <tr v-for="(st, idx) in sessionPreview.students" :key="st.exam_no">
              <td class="muted">{{ idx + 1 }}</td>
              <td>{{ st.class_name || '无班级' }}</td>
              <td>{{ st.name }}</td>
              <td class="mono">{{ st.exam_no }}</td>
              <td>
                <span v-if="submittedExamNoSet.has(st.exam_no)" class="muted" style="color: #c2410c">已提交过本试卷（补考）</span>
                <span v-else class="muted">正常</span>
              </td>
            </tr>
            <tr v-if="sessionPreview.students.length === 0"><td colspan="5" class="empty">暂无考生</td></tr>
          </tbody>
        </table>
      </div>
      <div class="muted" style="font-size: 12px; margin-top: 10px">请核对以上考生名单与考试时间，确认后才会{{ sessionPreviewConfirmText }}。</div>
      <template #footer>
        <div style="display: flex; justify-content: flex-end; gap: 10px">
          <n-button :disabled="sessionModal.saving" @click="sessionPreview.show = false">返回修改</n-button>
          <n-button type="primary" :loading="sessionModal.saving" :disabled="sessionModal.saving" @click="saveSession">{{ sessionModal.saving ? '处理中…' : sessionPreviewButtonText }}</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { defineAsyncComponent, h, reactive, ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { NInputNumber } from 'naive-ui'
import { adminApi, fmtDateTime } from '../shared/api'
import { useFeedback } from '../shared/feedback'
const RichEditor = defineAsyncComponent(() => import('./RichEditor.vue'))
const CodeEditor = defineAsyncComponent(() => import('../shared/CodeEditor.vue'))
const PaperPreview = defineAsyncComponent(() => import('./PaperPreview.vue'))

const fb = useFeedback()

const emit = defineEmits<{ (e: 'goto-grading', examID: string): void }>()

const exams = ref<any[]>([])
const classes = ref<any[]>([])
const students = ref<any[]>([])
const sessions = ref<any[]>([])
const submittedExamNos = ref<string[]>([])
const submittedExamNoSet = computed(() => new Set(submittedExamNos.value))
const error = ref('')
const editing = ref(false)
const saving = ref(false)
const editError = ref('')
const previewModal = reactive({
  show: false,
  loading: false,
  error: '',
  exam: null as any,
})
const fetchingAnswersId = ref('')
const centerModal = reactive({
  show: false,
  loading: false,
  error: '',
  netState: 'checking' as 'checking' | 'online' | 'failed',
  papers: [] as any[],
  pullingId: '',
})
let keySeq = 0

const form = reactive<any>({ id: '', title: '', duration_min: 60, multiple_partial: false, questions: [] as any[] })

const sessionModal = reactive<any>({
  show: false, saving: false, id: '', exam_id: '', examTitle: '', duration: 60,
  name: '', room_id: '', startDate: null as number | null, startTime: '', student_exam_nos: [] as string[],
  extraStudents: [] as any[], startMode: 'absolute' as 'absolute' | 'delay', delayMinutes: 10, status: '',
})
const createStep = ref(1)
const sessionMode = ref<'full' | 'settings' | 'students'>('full')
const sessionModalTitle = computed(() => {
  if (sessionMode.value === 'settings') return '编辑场次'
  if (sessionMode.value === 'students') return '编辑考生名单'
  return `安排场次：${sessionModal.examTitle}`
})
const sessionPreview = reactive({
  show: false,
  students: [] as any[],
  startText: '',
  endText: '',
  payload: null as any,
})
const sessionPreviewTitle = computed(() => {
  if (sessionMode.value === 'settings') return '确认保存场次'
  if (sessionMode.value === 'students') return '确认保存考生名单'
  return '确认创建并开考'
})
const sessionPreviewConfirmText = computed(() => {
  if (sessionMode.value === 'settings') return '保存修改'
  if (sessionMode.value === 'students') return '保存考生名单'
  return '创建场次并开考'
})
const sessionPreviewButtonText = computed(() => {
  if (sessionMode.value === 'settings') return '确认保存'
  if (sessionMode.value === 'students') return '确认保存考生名单'
  return '确认创建并开考'
})
const sessionFilter = reactive({ q: '', school: '', class_ids: [] as string[] })
const machineSchool = ref('')
const sessionNowTick = ref(Date.now())
const sessionStartAt = computed(() => {
  if (sessionModal.startMode === 'delay') {
    const mins = Number(sessionModal.delayMinutes || 0)
    return mins > 0 ? sessionNowTick.value + mins * 60000 : 0
  }
  if (!sessionModal.startDate || !sessionModal.startTime) return 0
  const m = /^(\d{1,2}):(\d{2})/.exec(String(sessionModal.startTime))
  if (!m) return 0
  const d = new Date(Number(sessionModal.startDate))
  d.setHours(Number(m[1]), Number(m[2]), 0, 0)
  return d.getTime()
})
const delayStartText = computed(() =>
  sessionStartAt.value ? fmtShort(new Date(sessionStartAt.value).toISOString()) : '—',
)
const sessionEndAt = computed(() => {
  const start = sessionStartAt.value
  const dur = Number(sessionModal.duration || 0)
  return start > 0 && dur > 0 ? start + dur * 60000 : 0
})
const sessionEndText = computed(() => (sessionEndAt.value ? fmtShort(new Date(sessionEndAt.value).toISOString()) : '请先选择开始时间'))
const sessionTimeRangeText = computed(() => {
  const start = sessionStartAt.value
  const end = sessionEndAt.value
  if (!start || !end) return '—'
  return `${fmtShort(new Date(start).toISOString())} 至 ${fmtShort(new Date(end).toISOString())}`
})

const schoolScopedStudents = computed(() =>
  sessionFilter.school ? students.value.filter((st) => (st.school || '').trim() === sessionFilter.school) : students.value,
)
const sessionClassFilterOptions = computed(() => classes.value.map((c) => ({ label: c.name, value: c.id })))
const sessionSelectedSet = computed(() => new Set<string>(sessionModal.student_exam_nos || []))
const extraSessionStudents = computed(() => {
  const known = new Set(students.value.map((st: any) => st.exam_no))
  return (sessionModal.extraStudents || []).filter((st: any) => !known.has(st.exam_no))
})
const filteredSessionStudents = computed(() => {
  const q = (sessionFilter.q || '').trim().toLowerCase()
  const selected = sessionSelectedSet.value
  return schoolScopedStudents.value.filter((st) => {
    // 只显示启用学生；被禁用的学生若已在名单中则保留显示，便于取消勾选
    if (st.status !== 'active' && !selected.has(st.exam_no)) return false
    if (sessionFilter.class_ids.length && !sessionFilter.class_ids.includes(st.class_id)) return false
    if (q) {
      const hay = `${st.name || ''} ${st.exam_no || ''}`.toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})
const visibleSessionExamNoSet = computed(() => {
  const set = new Set<string>()
  for (const st of extraSessionStudents.value) set.add(st.exam_no)
  for (const st of filteredSessionStudents.value) set.add(st.exam_no)
  return set
})
const hiddenSelectedCount = computed(() => {
  const visible = visibleSessionExamNoSet.value
  return (sessionModal.student_exam_nos || []).filter((no: string) => !visible.has(no)).length
})
const typeOptions = [
  { label: '单选题', value: 'single' },
  { label: '多选题', value: 'multiple' },
  { label: '判断题', value: 'judge' },
  { label: '代码填空题', value: 'blank' },
  { label: '程序题(Python)', value: 'program' },
]

const totalScore = computed(() => {
  let s = 0
  for (const q of form.questions) s += Number(q.score) || 0
  return Math.round(s * 100) / 100
})

function typeLabel(t: string) {
  const m: Record<string, string> = { single: '单选题', multiple: '多选题', judge: '判断题', blank: '代码填空题', program: '程序题' }
  return m[t] || t
}
function fmtShort(s?: string | null) {
  const full = fmtDateTime(s)
  return full ? full.slice(0, 16) : ''
}
function statusLabel(s: string) {
  const m: Record<string, string> = { draft: '草稿', ready: '待开考', running: '进行中', ended: '已结束' }
  return m[s] || s
}
function statusType(s: string): 'success' | 'default' | 'warning' | 'error' {
  return s === 'running' ? 'success' : s === 'ended' ? 'default' : 'warning'
}
function sessionStatusLabel(s: string) {
  const m: Record<string, string> = { scheduled: '未开始', running: '进行中', ended: '已结束' }
  return m[s] || s
}
function sessionStatusType(s: string): 'success' | 'default' | 'warning' | 'error' {
  return s === 'running' ? 'success' : s === 'ended' ? 'default' : 'warning'
}
const centerNetBadgeClass = computed(() => {
  if (centerModal.netState === 'online') return 'ok'
  if (centerModal.netState === 'failed') return 'err'
  return 'info'
})
const centerNetBadgeText = computed(() => {
  switch (centerModal.netState) {
    case 'checking':
      return '正在从数据中心拉取试卷列表…'
    case 'online':
      return `已连接外网，数据中心共有 ${centerModal.papers.length} 份试卷可拉取`
    case 'failed':
      return `外网已连接，但拉取数据中心试卷列表失败`
  }
  return ''
})

const previewPaper = computed(() => {
  const e = previewModal.exam
  if (!e) return null
  return {
    title: e.title,
    duration_min: e.duration_min,
    multiple_partial: !!e.paper?.multiple_partial,
    questions: e.paper?.questions || [],
  }
})

function fmtSize(n: number) {
  const v = Number(n) || 0
  if (v < 1024) return `${v} B`
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`
  return `${(v / 1024 / 1024).toFixed(2)} MB`
}
function fmtRemain(sec: number) {
  sec = Math.max(0, Math.floor(sec || 0))
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = sec % 60
  const p = (n: number) => String(n).padStart(2, '0')
  return h > 0 ? `${h}:${p(m)}:${p(s)}` : `${p(m)}:${p(s)}`
}

async function load() {
  try {
    const [es, cs, sts, sss, info] = await Promise.all([
      adminApi<any[]>('GET', '/api/admin/exams'),
      adminApi<any[]>('GET', '/api/admin/classes'),
      adminApi<any[]>('GET', '/api/admin/students'),
      adminApi<any[]>('GET', '/api/admin/sessions'),
      adminApi<any>('GET', '/api/admin/info'),
    ])
    exams.value = es
    classes.value = cs
    students.value = sts
    sessions.value = sss
    machineSchool.value = (info.school || '').trim()
    error.value = ''
  } catch (e: any) {
    error.value = e.message || '加载失败'
  }
}

function makeQuestion(type: string, id: string): any {
  const base: any = { _key: ++keySeq, id, type, stem: '', score: type === 'program' ? 20 : 2 }
  if (type === 'single' || type === 'multiple') {
    base.options = [
      { key: 'A', text: '' },
      { key: 'B', text: '' },
      { key: 'C', text: '' },
      { key: 'D', text: '' },
    ]
    base.answer = []
  } else if (type === 'judge') {
    base.answer = true
  } else if (type === 'blank') {
    base.code_template = ''
    base.blanks = [{ accept: [], ignore_case: false }]
    base.run_input = ''
    base.time_limit_ms = 2000
  } else if (type === 'program') {
    base.language = 'python'
    base.starter_code = ''
    base.run_input = ''
    base.test_cases = [{ input: '', output: '' }]
    base.time_limit_ms = 2000
    base.reference = ''
  }
  return base
}

function nextQid(): string {
  const used = new Set(form.questions.map((q: any) => (q.id || '').trim()))
  let n = form.questions.length + 1
  while (used.has('q' + n)) n++
  return 'q' + n
}

function addQ(type: string) {
  form.questions.push(makeQuestion(type, nextQid()))
}

async function removeQ(idx: number) {
  if (!(await fb.confirm('确定删除这道题吗？'))) return
  form.questions.splice(idx, 1)
}

function moveQ(idx: number, dir: number) {
  const j = idx + dir
  if (j < 0 || j >= form.questions.length) return
  const arr = form.questions
  const t = arr[idx]
  arr[idx] = arr[j]
  arr[j] = t
}

function changeQType(q: any, type: string) {
  q.type = type
  onTypeChange(q)
}

function onTypeChange(q: any) {
  const type = q.type
  if (type === 'single' || type === 'multiple') {
    if (!q.options || !q.options.length) q.options = [{ key: 'A', text: '' }, { key: 'B', text: '' }, { key: 'C', text: '' }, { key: 'D', text: '' }]
    if (!Array.isArray(q.answer)) q.answer = []
  } else if (type === 'judge') {
    if (typeof q.answer !== 'boolean') q.answer = true
  } else if (type === 'blank') {
    if (typeof q.code_template !== 'string') q.code_template = ''
    if (!q.blanks || !q.blanks.length) q.blanks = [{ accept: [], ignore_case: false }]
  } else if (type === 'program') {
    q.language = 'python'
    if (!q.time_limit_ms) q.time_limit_ms = 2000
    if (!Array.isArray(q.test_cases)) q.test_cases = []
  }
}

function addOption(q: any) {
  const keys = q.options.map((o: any) => o.key)
  let code = 65
  while (keys.includes(String.fromCharCode(code)) && code < 90) code++
  q.options.push({ key: String.fromCharCode(code), text: '' })
}

function removeOption(q: any, idx: number) {
  const removed = q.options[idx]
  q.options.splice(idx, 1)
  if (Array.isArray(q.answer)) q.answer = q.answer.filter((k: string) => k !== removed.key)
}

function changeOptionKey(q: any, idx: number, raw: string) {
  const old = q.options[idx].key
  const val = (raw || '').trim().toUpperCase()
  q.options[idx].key = val
  if (Array.isArray(q.answer)) q.answer = q.answer.map((k: string) => (k === old ? val : k))
}

function toggleMultiple(q: any, key: string, checked: boolean) {
  const arr: string[] = Array.isArray(q.answer) ? q.answer.slice() : []
  if (checked) {
    if (!arr.includes(key)) arr.push(key)
  } else {
    const i = arr.indexOf(key)
    if (i >= 0) arr.splice(i, 1)
  }
  arr.sort()
  q.answer = arr
}

function addTestCase(q: any) {
  if (!Array.isArray(q.test_cases)) q.test_cases = []
  q.test_cases.push({ input: '', output: '' })
}

function addBlank(q: any) {
  if (!Array.isArray(q.blanks)) q.blanks = []
  if (typeof q.code_template !== 'string') q.code_template = ''
  q.blanks.push({ accept: [], ignore_case: false })
  const n = q.blanks.length
  if (!new RegExp(`\\{\\{\\s*${n}\\s*\\}\\}`).test(q.code_template)) {
    const tpl: string = q.code_template
    q.code_template = (tpl ? (tpl.endsWith('\n') ? tpl : tpl + '\n') : '') + `{{${n}}}`
  }
}

function acceptText(b: any) {
  return (b.accept || []).join(' | ')
}
function onAcceptInput(b: any, v: string) {
  b.accept = (v || '').split(/[|｜]/).map((s) => s.trim()).filter((s) => s !== '')
}

function newExam() {
  Object.assign(form, { id: '', title: '', duration_min: 60, multiple_partial: false, questions: [] })
  editError.value = ''
  editing.value = true
  window.scrollTo(0, 0)
}

async function openEdit(id: string) {
  editError.value = ''
  try {
    const e = await adminApi<any>('GET', `/api/admin/exams/${id}`)
    form.id = e.id
    form.title = e.title
    form.duration_min = e.duration_min
    form.multiple_partial = !!e.paper?.multiple_partial
    form.questions = (e.paper?.questions || []).map((q: any) => {
      const nq = makeQuestion(q.type, q.id)
      nq.stem = q.stem || ''
      nq.score = q.score
      if (q.type === 'single' || q.type === 'multiple') {
        nq.options = (q.options || []).map((o: any) => ({ key: o.key, text: o.text }))
        nq.answer = Array.isArray(q.answer) ? q.answer.slice() : []
      } else if (q.type === 'judge') {
        nq.answer = typeof q.answer === 'boolean' ? q.answer : true
      } else if (q.type === 'blank') {
        nq.code_template = q.code_template || ''
        nq.blanks = (q.blanks || []).map((b: any) => ({ accept: (b.accept || []).slice(), ignore_case: !!b.ignore_case }))
        nq.run_input = q.run_input || ''
        nq.time_limit_ms = q.time_limit_ms || 2000
      } else if (q.type === 'program') {
        nq.language = 'python'
        nq.starter_code = q.starter_code || ''
        nq.run_input = q.run_input || ''
        nq.test_cases = Array.isArray(q.test_cases)
          ? q.test_cases.map((tc: any) => ({ input: tc.input || '', output: tc.output || '' }))
          : []
        nq.time_limit_ms = q.time_limit_ms || 2000
        nq.reference = q.reference || ''
      }
      return nq
    })
    editing.value = true
    window.scrollTo(0, 0)
  } catch (err: any) {
    fb.error(err.message || '加载试卷失败')
  }
}

async function saveExam() {
  if (saving.value) return
  editError.value = ''
  if (!form.title) {
    editError.value = '请填写考试标题'
    return
  }
  if (!form.questions.length) {
    editError.value = '试卷至少需要 1 道题'
    return
  }
  const questions = form.questions.map((q: any) => {
    const base: any = { id: (q.id || '').trim(), type: q.type, stem: q.stem || '', score: Number(q.score) || 0 }
    if (q.type === 'single' || q.type === 'multiple') {
      base.options = (q.options || []).map((o: any) => ({ key: (o.key || '').trim(), text: (o.text || '').trim() }))
      base.answer = Array.isArray(q.answer) ? q.answer.slice() : []
    } else if (q.type === 'judge') {
      base.answer = q.answer === false ? false : true
    } else if (q.type === 'blank') {
      base.code_template = q.code_template || ''
      base.blanks = (q.blanks || []).map((b: any) => ({ accept: b.accept || [], ignore_case: !!b.ignore_case }))
      base.run_input = q.run_input || ''
      base.time_limit_ms = Number(q.time_limit_ms) || 2000
    } else if (q.type === 'program') {
      base.language = 'python'
      base.starter_code = q.starter_code || ''
      base.run_input = q.run_input || ''
      base.test_cases = (q.test_cases || []).map((tc: any) => ({ input: tc.input || '', output: tc.output || '' }))
      base.time_limit_ms = Number(q.time_limit_ms) || 2000
      base.reference = q.reference || ''
    }
    return base
  })
  const payload = {
    id: form.id,
    title: form.title,
    duration_min: Number(form.duration_min) || 60,
    room_id: '',
    paper: { multiple_partial: !!form.multiple_partial, questions },
  }
  saving.value = true
  try {
    await adminApi('POST', '/api/admin/exams', payload)
    editing.value = false
    await load()
  } catch (e: any) {
    editError.value = e.message || '保存失败'
    window.scrollTo(0, 0)
  } finally {
    saving.value = false
  }
}

async function openPreview(id: string) {
  previewModal.show = true
  previewModal.loading = true
  previewModal.error = ''
  previewModal.exam = null
  try {
    previewModal.exam = await adminApi<any>('GET', `/api/admin/exams/${id}`)
  } catch (e: any) {
    previewModal.error = e.message || '加载试卷失败'
  } finally {
    previewModal.loading = false
  }
}

async function fetchAnswers(e: any) {
  if (fetchingAnswersId.value) return
  fetchingAnswersId.value = e.id
  try {
    const res = await adminApi<any>('POST', `/api/admin/exams/${e.id}/fetch-answers`, {})
    await load()
    fb.ok(`已从数据中心获取答案并完成判分${res && typeof res.regraded === 'number' ? `（重新判分 ${res.regraded} 份提交）` : ''}`)
  } catch (err: any) {
    fb.error('获取答案失败：' + (err.message || '未知错误'))
  } finally {
    fetchingAnswersId.value = ''
  }
}

async function openCenterModal() {
  centerModal.show = true
  centerModal.papers = []
  centerModal.error = ''
  await loadCenterPapers()
}

async function loadCenterPapers() {
  if (centerModal.loading) return
  centerModal.loading = true
  centerModal.error = ''
  centerModal.netState = 'checking'
  try {
    const list = await adminApi<any[]>('GET', '/api/admin/exams/center')
    centerModal.papers = Array.isArray(list) ? list : []
    centerModal.netState = 'online'
  } catch (e: any) {
    centerModal.papers = []
    centerModal.netState = 'failed'
    centerModal.error = e.message || '拉取数据中心试卷列表失败'
  } finally {
    centerModal.loading = false
  }
}

async function pullCenterPaper(p: any) {
  if (centerModal.pullingId) return
  centerModal.pullingId = p.id
  try {
    const created = await adminApi<any>('POST', '/api/admin/exams/import-center', { id: p.id })
    centerModal.show = false
    await load()
    fb.ok(`已从数据中心拉取试卷「${created.title}」：共 ${created.question_count} 题，总分 ${created.total_score} 分。可在列表中点击“预览”查看，或点击“安排场次”设置考试。`)
  } catch (e: any) {
    fb.error('拉取试卷失败：' + (e.message || '未知错误'))
  } finally {
    centerModal.pullingId = ''
  }
}

async function loadSubmittedExamNos(examID: string) {
  try {
    const list = await adminApi<string[]>('GET', `/api/admin/exams/${encodeURIComponent(examID)}/submitted-exam-nos`)
    submittedExamNos.value = Array.isArray(list) ? list : []
  } catch {
    submittedExamNos.value = []
  }
}

function resetSessionState() {
  sessionPreview.show = false
  sessionPreview.payload = null
  sessionPreview.students = []
  sessionFilter.q = ''
  sessionFilter.school = defaultSessionSchool()
  sessionFilter.class_ids = []
  createStep.value = 1
  sessionModal.startMode = 'absolute'
  sessionModal.status = ''
  sessionNowTick.value = Date.now()
}

async function loadSessionIntoModal(sess: any) {
  const full = await adminApi<any>('GET', `/api/admin/sessions/${sess.id}`)
  await loadSubmittedExamNos(full.exam_id)
  sessionModal.id = full.id
  sessionModal.status = full.status || ''
  sessionModal.exam_id = full.exam_id
  sessionModal.examTitle = full.exam_title
  sessionModal.name = full.name || ''
  sessionModal.room_id = full.room_id || ''
  sessionModal.startMode = 'absolute'
  const st = new Date(full.start_at)
  sessionModal.startDate = new Date(st.getFullYear(), st.getMonth(), st.getDate()).getTime()
  sessionModal.startTime = `${String(st.getHours()).padStart(2, '0')}:${String(st.getMinutes()).padStart(2, '0')}`
  const ms = new Date(full.end_at).getTime() - st.getTime()
  sessionModal.duration = Math.max(1, Math.round(ms / 60000) || Number(sessionModal.duration || 60))
  sessionModal.student_exam_nos = (full.student_exam_nos || []).slice()
  // 保留已删除学生的姓名等信息，使其在名单中可见、可取消勾选
  sessionModal.extraStudents = Array.isArray(full.students)
    ? full.students.map((x: any) => ({ exam_no: x.exam_no, name: x.name, class_name: x.class_name }))
    : []
}

async function openSessionModal(exam: any) {
  resetSessionState()
  sessionMode.value = 'full'
  const now = Date.now()
  const duration = Number(exam.duration_min || 60)
  sessionModal.id = ''
  sessionModal.exam_id = exam.id
  sessionModal.examTitle = exam.title
  sessionModal.duration = duration
  sessionModal.name = ''
  sessionModal.room_id = exam.room_id || ''
  sessionModal.extraStudents = []
  const nowDate = new Date(now)
  sessionModal.startDate = new Date(nowDate.getFullYear(), nowDate.getMonth(), nowDate.getDate()).getTime()
  sessionModal.startTime = `${String(nowDate.getHours()).padStart(2, '0')}:${String(nowDate.getMinutes()).padStart(2, '0')}`
  await loadSubmittedExamNos(exam.id)
  // 默认不选中任何考生，由教师手动勾选或点击“全选当前筛选未提交”
  sessionModal.student_exam_nos = []
  sessionModal.show = true
}

async function openSessionSettings(sess: any) {
  resetSessionState()
  sessionMode.value = 'settings'
  try {
    await loadSessionIntoModal(sess)
    sessionModal.show = true
  } catch (err: any) {
    fb.error(err.message || '加载场次失败')
  }
}

async function openSessionStudents(sess: any) {
  resetSessionState()
  sessionMode.value = 'students'
  try {
    await loadSessionIntoModal(sess)
    sessionModal.show = true
  } catch (err: any) {
    fb.error(err.message || '加载场次失败')
  }
}

function defaultSessionSchool() {
  if (!machineSchool.value) return ''
  return students.value.some((st) => (st.school || '').trim() === machineSchool.value) ? machineSchool.value : ''
}

function selectAllFilteredStudents() {
  const submitted = submittedExamNoSet.value
  sessionModal.student_exam_nos = filteredSessionStudents.value
    .filter((st) => st.status === 'active' && !submitted.has(st.exam_no))
    .map((st) => st.exam_no)
}

function removeHiddenSelected() {
  const visible = visibleSessionExamNoSet.value
  sessionModal.student_exam_nos = (sessionModal.student_exam_nos || []).filter((no: string) => visible.has(no))
}

function validateSessionTime(): { startISO: string; endISO: string } | null {
  if (!sessionModal.duration || Number(sessionModal.duration) <= 0) {
    fb.error('请填写考试时长')
    return null
  }
  if (sessionModal.startMode === 'delay') {
    const mins = Number(sessionModal.delayMinutes || 0)
    if (!mins || mins <= 0) {
      fb.error('请填写延迟开始的分钟数')
      return null
    }
    sessionNowTick.value = Date.now()
  }
  if (!sessionStartAt.value) {
    fb.error(sessionModal.startMode === 'delay' ? '请填写延迟开始的分钟数' : '请选择开始日期和时间')
    return null
  }
  const endAt = sessionEndAt.value
  if (!endAt || endAt <= sessionStartAt.value) {
    fb.error('结束时间必须晚于开始时间')
    return null
  }
  return {
    startISO: new Date(sessionStartAt.value).toISOString(),
    endISO: new Date(endAt).toISOString(),
  }
}

function goCreateStep2() {
  const times = validateSessionTime()
  if (!times) return
  sessionPreview.startText = fmtDateTime(times.startISO)
  sessionPreview.endText = fmtDateTime(times.endISO)
  createStep.value = 2
}

function buildSessionPayload(startISO: string, endISO: string) {
  return {
    exam_id: sessionModal.exam_id,
    room_id: sessionModal.room_id,
    name: sessionModal.name || '',
    start_at: startISO,
    end_at: endISO,
    student_exam_nos: (sessionModal.student_exam_nos || []).slice(),
  }
}

function buildPreviewStudents(selectedSet: Set<string>) {
  const list = students.value.filter((st: any) => selectedSet.has(st.exam_no))
  const known = new Set(list.map((st: any) => st.exam_no))
  for (const st of extraSessionStudents.value) {
    if (selectedSet.has(st.exam_no) && !known.has(st.exam_no)) list.push(st)
  }
  return list
}

function requestSaveSettings() {
  if (sessionModal.saving) return
  const times = validateSessionTime()
  if (!times) return
  const selectedSet = new Set<string>(sessionModal.student_exam_nos || [])
  sessionPreview.students = buildPreviewStudents(selectedSet)
  sessionPreview.startText = fmtDateTime(times.startISO)
  sessionPreview.endText = fmtDateTime(times.endISO)
  sessionPreview.payload = buildSessionPayload(times.startISO, times.endISO)
  sessionPreview.show = true
}

function requestSaveSession() {
  if (sessionModal.saving) return
  const times = validateSessionTime()
  if (!times) return
  const { startISO, endISO } = times
  if (!sessionModal.student_exam_nos || sessionModal.student_exam_nos.length === 0) {
    fb.error('请至少选择一名考生')
    return
  }
  const selectedSet = new Set<string>(sessionModal.student_exam_nos)
  const deletedSelected = extraSessionStudents.value.filter((st: any) => selectedSet.has(st.exam_no))
  if (deletedSelected.length) {
    fb.error(`本场名单中有已删除学生（${deletedSelected.map((st: any) => st.name || st.exam_no).join('、')}），请取消勾选后再保存，或先在学生名单中恢复`)
    return
  }
  const disabledSelected = students.value.filter((st: any) => st.status !== 'active' && selectedSet.has(st.exam_no))
  if (disabledSelected.length) {
    fb.error(`本场名单中有已禁用学生（${disabledSelected.map((st: any) => st.name || st.exam_no).join('、')}），请取消勾选后再保存`)
    return
  }
  sessionPreview.students = buildPreviewStudents(selectedSet)
  sessionPreview.startText = fmtDateTime(startISO)
  sessionPreview.endText = fmtDateTime(endISO)
  sessionPreview.payload = buildSessionPayload(startISO, endISO)
  sessionPreview.show = true
}

async function saveSession() {
  if (sessionModal.saving) return
  let payload = sessionPreview.payload
  if (sessionMode.value === 'full') {
    // 新建场次只确定场次信息，考生名单创建后再为该场选择
    const times = validateSessionTime()
    if (!times) return
    payload = {
      exam_id: sessionModal.exam_id,
      room_id: sessionModal.room_id,
      name: sessionModal.name || '',
      start_at: times.startISO,
      end_at: times.endISO,
      student_exam_nos: [],
    }
  }
  if (!payload) return
  const creating = sessionMode.value === 'full'
  sessionModal.saving = true
  try {
    let created: any = null
    if (sessionModal.id) {
      await adminApi('PUT', `/api/admin/sessions/${sessionModal.id}`, payload)
    } else {
      created = await adminApi('POST', '/api/admin/sessions', payload)
    }
    sessionPreview.show = false
    sessionModal.show = false
    await load()
    if (creating && created && (created.status === 'scheduled' || created.status === 'running')) {
      fb.ok('场次已创建，请为这一场选择考生')
      await openSessionStudents(created)
    } else if (creating) {
      fb.ok('场次已创建')
    }
  } catch (err: any) {
    fb.error(err.message || '保存场次失败')
  } finally {
    sessionModal.saving = false
  }
}

async function endSession(ss: any) {
  if (!(await fb.confirm(`确定结束场次“${ss.name}”吗？未提交的草稿将自动转为已提交，之后学生不能再修改。`))) return
  try {
    await adminApi('POST', `/api/admin/sessions/${ss.id}/end`)
    await load()
  } catch (err: any) {
    fb.error(err.message || '操作失败')
  }
}

async function deleteSession(ss: any) {
  if (!(await fb.confirm(`确定删除场次“${ss.name}”吗？此操作不可恢复。`))) return
  try {
    await adminApi('DELETE', `/api/admin/sessions/${ss.id}`)
    await load()
  } catch (err: any) {
    fb.error(err.message || '删除失败')
  }
}

async function extendSession(ss: any) {
  const n = ref(10)
  fb.dialog.create({
    title: `延时“${ss.name}”`,
    content: () =>
      h('div', { style: 'display: flex; align-items: center; gap: 8px; margin-top: 12px; white-space: nowrap' }, [
        h('span', { style: 'flex: none' }, '延长'),
        h(NInputNumber, {
          value: n.value,
          min: 1,
          max: 600,
          style: 'width: 150px',
          'onUpdate:value': (v: number | null) => {
            n.value = v || 0
          },
        }),
        h('span', { style: 'flex: none' }, '分钟'),
      ]),
    positiveText: '确定',
    negativeText: '取消',
    onPositiveClick: async () => {
      const minutesNum = n.value
      if (!minutesNum || minutesNum <= 0) return
      try {
        await adminApi('POST', `/api/admin/sessions/${ss.id}/extend`, { minutes: minutesNum })
        await load()
      } catch (err: any) {
        fb.error(err.message || '延时失败')
      }
    },
  })
}

async function deleteExam(e: any) {
  if (!(await fb.confirm(`确定删除试卷“${e.title}”吗？此操作不可恢复。`))) return
  try {
    await adminApi('DELETE', `/api/admin/exams/${e.id}`)
    await load()
  } catch (err: any) {
    fb.error(err.message || '删除失败')
  }
}

let refreshTimer: any = null
onMounted(() => {
  load()
  refreshTimer = setInterval(() => {
    if (!editing.value && !sessionModal.show && !centerModal.show) load()
  }, 5000)
})
onBeforeUnmount(() => clearInterval(refreshTimer))
</script>

<style scoped>
.wizard-steps { display: flex; align-items: center; gap: 8px; margin-bottom: 14px; font-size: 13px; color: var(--muted); }
.wizard-steps span { padding: 2px 10px; border-radius: 999px; background: #f1f5f9; }
.wizard-steps span.active { background: var(--primary); color: #fff; }
.wizard-steps em { font-style: normal; color: #cbd5e1; }
.preview-info { display: grid; gap: 4px; font-size: 13px; line-height: 1.7; margin-bottom: 10px; }
.q-edit { border-left: 4px solid var(--primary); }
.preview-scroll { max-height: 68vh; overflow-y: auto; padding-right: 4px; }
.start-row { display: flex; align-items: center; gap: 12px; margin-bottom: 12px; }
.start-row > label { flex: 0 0 72px; color: var(--muted); }
.student-pick { border: 1px solid var(--line); border-radius: 8px; padding: 8px; max-height: 240px; overflow-y: auto; background: #fff; }
.pick-row { padding: 4px 6px; border-radius: 6px; }
.pick-row:hover { background: #f1f5f9; }
.opt-row { display: flex; align-items: center; gap: 8px; flex-wrap: nowrap; }
.opt-row > .opt-key { flex: 0 0 70px; width: 70px; }
.opt-row > .opt-text { flex: 1 1 160px; min-width: 0; width: auto; }
@media (max-width: 900px) {
  .opt-row { flex-wrap: wrap; }
  .opt-row > .opt-text { flex: 1 1 140px; }
}
</style>

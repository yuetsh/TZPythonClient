# 接口与对接契约

所有 `/api/*` 接口返回统一 JSON 包装：

```json
{ "code": 0, "message": "ok", "data": {} }
```

常见错误码：`40001` 参数/业务错误（HTTP 400）、`40100` 未登录（401）、`40101` 会话失效/被踢（401）、`40301` CSRF 校验失败（403）、`40302` 首次初始化非本机请求（403）、`40901` 需先修改初始密码（403）、`40401` 不存在（404）、`50000` 服务器内部错误（500）。

## 1. 认证

- 学生登录后下发 Cookie `sid_student`（Path `/api/student`，8 小时）；同一场次内来源 IP 与考号绑定（一个机位一个考号、一个考号一个机位），同一考号同一机位再次登录会使旧会话失效（旧请求返回 401/40101），换机需管理员解除绑定。登录还要求考生在当前场次名单内且处于开考前 30 分钟至场次结束的登录窗口。
- 管理员登录后下发 Cookie `sid_admin`（Path `/api/admin`，12 小时）。除 `/login` 外，管理端非 GET 请求必须带 `X-CSRF-Token` 请求头（登录或 `/api/admin/me` 返回 `csrf_token`）。
- 首次启动且没有任何管理员账号时，需要在教师机本机（回环地址或本机网卡地址）调用 `GET /api/admin/setup` 查看状态、`POST /api/admin/setup` 设置第一个管理员账号 `{username, password}`（成功即下发会话 Cookie 并返回 `csrf_token`）；`username` 为必填的教师真实姓名（2-32 位中文、字母、数字、`_ . -`）；非本机请求返回 403/40302，已有管理员时返回 400/40001。
- 忘记管理员密码时，在教师机本机调用 `POST /api/admin/recover` `{password}`：把管理员主账号（首个管理员）重置为指定新密码并自动登录，返回 `{csrf_token, username}`；非本机请求返回 403/40302。其他教师账号不受影响。
- 经 `--reset-admin` 重置的密码首次登录后必须先调用 `POST /api/admin/password` 修改密码，否则除 `/me`、`/password`、`/logout` 外均返回 403/40901。
- 登录失败限速：同一准考证号或 IP 5 次/5 分钟失败后锁定 5 分钟。

## 2. 学生端接口

| 方法 | 路径 | 请求体 | data |
|---|---|---|---|
| GET | `/api/student/students` | - | `[{"class_name":"一班","name":"张三"}]`，仅列出进行中场次或下一开考时间的启用考生，同班同名合并，无场次时返回空数组 |
| POST | `/api/student/login` | `{"name":"张三","exam_no":"00123"}`，去除首尾空白后按姓名和准考证号校验；须在本人场次名单内且开考前 30 分钟至场次结束之间；同一场次来源 IP 与考号绑定，换机或该机位已绑定其他考号时返回 400 | `{"name":"张三"}` |
| POST | `/api/student/logout` | - | - |
| GET | `/api/student/exam` | - | 考试状态、题目、本人草稿（见下） |
| PUT | `/api/student/answers` | `{"session_id":"s_xxxx", "draft_seq": 1, "answers": {题号: 作答}}` | -（整卷覆盖，按场次和学生递增 draft_seq，已使用序号时拒绝旧序号和重复序号） |
| POST | `/api/student/submit` | `{"session_id":"s_xxxx", "answers": {...}}`，省略 `answers` 时使用已保存草稿；仅允许提交一次 | `{"revision","submitted_at"}` |
| GET | `/api/student/status` | - | `{"exam_status","session_id","paper_version","remaining_seconds","remaining_ms","submitted","revision","server_time"}` |
| POST | `/api/student/run-code` | `{"session_id","question_id","code"?, "blanks"?, "input"?}`（程序题传 `code`，代码填空题传 `blanks` 数组；`input` 为可选测试输入 stdin，留空时标准输入为空） | 试运行结果 `{"status","exit_code","stdout","stderr","duration_ms","reason"?}`，`status` 为 `success`/`failed`/`timeout`/`error`；仅考试进行中且未提交时可用，不计入成绩、不写入提交记录 |

`GET /api/student/exam` 的 `data` 主要字段：

```json
{
  "status": "running",          // no_exam / ready / running / closing / ended
  "exam_id": "e_xxx",
  "title": "第一次模拟测试",
  "duration_min": 30,
  "remaining_seconds": 1750,
  "remaining_ms": 1750000,
  "draft_seq": 0,
  "submitted": false,
  "revision": 0,
  "answers": {},
  "questions": [
    {"id": "q1", "type": "single", "stem": "<p>富文本题干</p>", "score": 5,
     "options": [{"key": "A", "text": "..."}]},
    {"id": "q4", "type": "blank", "blank_count": 2, "code_template": "print({{1}})\\nage = {{2}}(\"18\")", "score": 10},
    {"id": "q5", "type": "program", "language": "python", "score": 30,
     "starter_code": "...", "time_limit_ms": 4000}
  ],
  "student_name": "张三",
  "exam_no": "S001"
}
```

作答题 JSON 格式（`answers[题号]`）：

| 题型 | 格式 |
|---|---|
| single | `{"choice":"B"}` |
| multiple | `{"choices":["A","C"]}` |
| judge | `{"bool":true}` |
| blank | `{"blanks":["第一空","第二空"]}` |
| program | `{"code":"print(1)\n"}` |

保存、提交和试运行都必须提供当前 `session_id`。到达 `end_at` 后进入 `closing`，不再下发题目，也不再接受保存或试运行。30 秒内只能提交 `{"session_id":"s_xxxx"}` 确认教师机已保存的草稿，携带新作答将被拒绝。倒计时触发的请求还须带 `"closing_only":true`，教师机尚未进入收卷期时拒绝自动交卷。切换到下一场后，迟到的旧请求仍只作用于原场次。收卷完成时，教师机自动提交该场尚未交卷的非空草稿。每人每场只能提交一次，提交成功后再次调用 `PUT /answers` 或 `POST /submit` 会返回错误（“试卷已提交，不能修改答案” / “试卷已提交，不能重复提交”）。前端提交前会弹出二次确认框。

## 3. 管理端接口

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/admin/setup` | 公开：`{needs_setup, local}` |
| POST | `/api/admin/setup` | 公开但仅本机：`{username, password}` 首次初始化管理员，返回 `{csrf_token, username}` 并设置 Cookie |
| POST | `/api/admin/recover` | 公开但仅本机：`{password}` 找回管理员密码（重置管理员主账号并自动登录），返回 `{csrf_token, username}` 并设置 Cookie |
| POST | `/api/admin/login` | 登录，返回 `{must_change, csrf_token}` |
| POST | `/api/admin/logout` | 退出 |
| GET | `/api/admin/me` | `{username, must_change, csrf_token, app_name}` |
| POST | `/api/admin/password` | `{old_password, new_password}` |
| GET | `/api/admin/admins` | 教师/管理员账号列表 `[{username, must_change}]` |
| POST | `/api/admin/admins` | 批量创建教师账号 `{accounts:[{username,password}]}`（密码留空自动生成 `TA`+4 位数字，用户名 2-32 位中文、字母、数字、`_ . -`；用户名与密码校验均不区分大小写），返回 `{created:[{username,password}], errors:[]}` |
| DELETE | `/api/admin/admins/{username}` | 删除教师账号（不能删除自己或最后一个管理员，删除后其会话失效） |
| POST | `/api/admin/admins/reset-password` | `{username, password?}` 重置其他教师账号密码（留空自动生成 `TA`+4 位数字，密码校验不区分大小写），返回 `{username, password}`，其原有会话失效 |
| GET | `/api/admin/info` | 服务概览（地址、统计、当前考试）。Python 预热时 `python_initializing=true`，成功后 `python_ok=true`，失败原因见 `python_error` |
| GET/POST | `/api/admin/settings` | `{school, room_id, room_name?, python_path}`；`room_id` 为空且填了 `room_name` 时按名称查找或自动创建机房；机房绑定后不可修改学校与机房（返回 400） |
| POST | `/api/admin/settings/backup` | `{"path"}` |
| GET | `/api/admin/machine/options` | 本机学校机房选项（来自学生名单与机房字典）及当前设置：`{schools, rooms:[{school, room_name}], school, room_id, room_name}`；机房所属学校优先取本机设置，否则按机房学生最多的学校推断 |
| POST | `/api/admin/clear-data` | `{"confirm":"DELETE_ALL"}` 删除本机全部数据（班级/机房/学生/试卷/场次及名单/提交/成绩/运行记录/上报日志/审计日志/上传图片及其磁盘文件/数据库备份文件/全部会话与登录失败记录/管理员账号与密码/全部设置包括本机学校机房、上报配置与绑定、Python 路径），并清除管理员登录 Cookie，恢复到首次使用前的全新状态（需重新初始化管理员）；确认文本不符则返回 400 |
| POST | `/api/admin/clear-students` | `{"confirm":"CLEAR_STUDENTS"}` 清空学生名单（学生/班级/除本机当前机房外的其他机房/全部场次考生名单/学生会话及学生会话登录失败记录），保留本机机房、试卷、场次、提交成绩、上传图片、上报日志、管理员账号与本机/上报设置；确认文本不符则返回 400 |
| GET/POST | `/api/admin/classes` | 列表 / `{"name"}` 新增 |
| PUT/DELETE | `/api/admin/classes/{id}` | `{"name"}` 重命名 / 删除（有学生引用时拒绝） |
| GET/POST | `/api/admin/rooms` | 列表 / `{"name","note"}` 新增 |
| PUT/DELETE | `/api/admin/rooms/{id}` | `{"name","note"}` 重命名 / 删除（有学生引用时拒绝） |
| GET | `/api/admin/students?q=&class_id=&room_id=[&deleted=1]` | 名单列表（默认不含已删除学生；`deleted=1` 返回已删除学生） |
| POST | `/api/admin/students` | `{exam_no, school, name, class_id, room_id, status}`（更改姓名、学校、禁用或删除账号会注销该学生的会话） |
| DELETE | `/api/admin/students/{examNo}` | 删除学生（软删除：不再显示且不能登录，注销其会话，保留场次名单与历史数据，可恢复） |
| POST | `/api/admin/students/{examNo}/restore` | 恢复已删除学生 |
| GET | `/api/admin/students/center?kind=student\|teacher` | 从数据中心拉取本校名单库列表（`GET {中心}/api/rosters?school=<本机学校>[&kind=teacher]`，本机学校未设置时返回错误），返回 `[{id, school, kind, title, filename, size, updated_at, created_at}]` |
| POST | `/api/admin/students/import-center` | `{"id", "kind"?, "replace"?}`：从数据中心下载该名单（`GET {中心}/api/rosters/{id}/download`，`.csv` / `.json` / `.xlsx`）并走本机名单导入流程（`kind=teacher` 时未填班级归入「教师」；非本机学校的行跳过），返回 `{imported, errors, filename}` |
| GET | `/api/admin/students/center/candidates` | 从数据中心拉取本校学生/教师名单并解析为结构化候选：`{classes:[{name, student_count}], students:[{exam_no, school, name, class_name}], teachers:[{exam_no, school, name}]}`（需已设置本机学校；教师名单未填准考证号时按学校+姓名生成 `TA`+4 位稳定考号） |
| POST | `/api/admin/students/center/confirm` | `{"students":[...], "teachers":[...], "replace"?}`：把勾选的学生与任课老师导入为本机房本场考试考生（学生保留班级、任课老师归入「教师」班级，统一归入本机设置的机房；未填准考证号的教师按学校+姓名生成稳定考号 `TA`+4 位数字），返回 `{imported, errors}` |
| POST | `/api/admin/uploads` | multipart：`file`（png/jpg/gif/webp，≤5 MB）→ `{"url":"/files/<32hex>.<ext>"}` |
| GET | `/api/admin/exams` | 考试/试卷列表 |
| POST | `/api/admin/exams` | 新建/保存试卷 `{id?, title, duration_min, room_id, paper}` |
| GET | `/api/admin/exams/center` | 从数据中心拉取试卷库列表（`GET {中心}/api/papers`，中心地址由上报配置的 URL 推导），返回 `[{id, title, filename, size, updated_at, created_at}]`；中心不支持或不可达返回 400 |
| POST | `/api/admin/exams/import-center` | `{"id"}`：从数据中心下载该试卷（`GET {中心}/api/papers/{id}/download`，`.json` 或 `.zip`）并走本机导入流程，返回新建的试卷；找不到（404）或下载/导入失败返回 400 |
| GET/DELETE | `/api/admin/exams/{id}` | 详情 / 删除（已有提交时拒绝） |
| GET | `/api/admin/exams/{id}/submitted-exam-nos` | 该试卷已有提交记录的考号列表（跨场次），安排场次时已提交考生默认不选中 |
| POST | `/api/admin/exams/{id}/fetch-answers` | 中心卷已完成机房绑定且本机至少一场、所有场次均已结束时可用。校验试卷编号、`updated_at`、内容版本 `X-Paper-Version`、计分方式和题目结构，按场次原版答案判分，返回 `{regraded}`。若答案已就绪，再次获取也会重跑程序题。完成后须重新上报 |
| GET/POST | `/api/admin/sessions` | 考试场次列表 / 新建场次 `{exam_id, room_id, name, start_at, end_at, student_nos:[...]}`（同机房时间不可重叠，同一考生时间不可重叠；名单可为空，后续再补；空名称自动生成「第 N 场」） |
| GET/PUT/DELETE | `/api/admin/sessions/{id}` | 场次详情 / 修改 / 删除（有提交时拒绝）；场次进行中时 PUT 仅允许调整考生名单：可新增考生，不能移除已登录或已有提交/草稿记录的考生，场次名称与时间不变；已结束场次不能修改 |
| POST | `/api/admin/sessions/{id}/end` | 结束场次（自动提交有草稿的未交卷学生） |
| POST | `/api/admin/sessions/{id}/extend` | `{"minutes"}` 延时 |
| GET | `/api/admin/sessions/{id}/monitor` | 场次监考视图：`{session_id, status, start_at, end_at, login_opens_at, student_count, bound_count, online_count, submitted_count, students:[{exam_no, name, class_name, ip, bound_at, online, last_seen_at, submitted, status}], events:[{id, exam_no, name, ip, ua, result, reason, created_at}]}`（最近 200 条登录审计，`result` 为 `ok`/`reject`） |
| DELETE | `/api/admin/sessions/{id}/bindings/{examNo}` | 解除该考生在当前场次的机位绑定（同时使其当前登录下线），返回 -；解除后可从新机位重新登录 |
| GET | `/api/admin/submissions?exam_id=&session_id=&status=&q=` | 提交列表；`status` 可为 `pending`（所有未完成判分的提交）、`grading`（判分中）、`waiting_answers`（等待答案）、`judge_error`（判题异常）、`graded`、`unsubmitted`（未提交的名单学生）、`all`（全部考生，含已提交/作答中/已退出但有草稿/缺考/已禁用/已删除/已登录未作答/未登录未作答状态）；`session_id` 可按场次筛选。`unsubmitted`/`all` 汇总该考试所有场次的考生名单并返回 `session_name`，未传 `exam_id` 时返回空列表。在线状态按学生端内网心跳判定：学生页每 5 秒轮询已登录接口即刷新心跳，超过 90 秒无请求即视为离线 |
| GET | `/api/admin/submissions/{id}` | 提交详情：答案、`paper`、`scores`、`runs` |
| POST | `/api/admin/submissions/{id}/retry` | 重试指定答卷中判题异常的程序题及代码填空题。无需请求参数，使用已保存的作答，返回提交详情。无可重试题目时返回 400。 |
| GET | `/api/admin/export/submissions.csv?exam_id=` | 导出 CSV（UTF-8 BOM） |
| GET | `/api/admin/export/submissions.json?exam_id=` | 导出 JSON（`{"exam_id","records":[...]}`，与上报记录同构） |
| GET | `/api/admin/data/export` | 下载整机数据迁移包（`tzpython-data-<时间>.zip`）：含 `data.json`（班级/机房/学生/试卷/场次及考生/提交/判分/运行记录/上传记录/上报日志/审计日志 + 本机学校机房、上报配置）与 `uploads/` 题干图片，用于换机继续阅卷；注意上报配置与机房绑定含机房令牌 |
| POST | `/api/admin/data/import` | multipart：`file`（本程序导出的 `.zip`，≤300 MB）、`confirm` 固定为 `导入数据`；覆盖本机全部业务数据与学校机房/上报配置（保留管理员账号、管理员会话与 Python 路径），并重新入队待运行的程序题；返回导入条数摘要 |
| GET | `/api/admin/report/config` | 查询 `{url, token, mode, room_id, school, room_name}`；`token`/`room_id`/`school`/`room_name` 由机房绑定流程自动写入，上报地址绑定后不可修改。`url` 为空时使用默认数据中心 `https://tzpython.xuyue.cc` |
| GET | `/api/admin/report/binding` | 查询本机机房绑定状态：`{status, school, room_name, room_id, claimed_at?, message?}`，`status` 为 `unbound`（未绑定）或 `approved`（已绑定），仅读取本机记录不访问数据中心 |
| POST | `/api/admin/report/binding` | `{school, room_name, room_id?}`：向数据中心绑定机房（`POST {中心}/api/rooms/bind`，申请人自动取当前管理员姓名）。机房空闲时直接绑定成功并返回 `{status:"approved", school, room_name, room_id, ...}`；机房已被其他教师机绑定时返回 400 错误；本机已绑定后不能重新绑定 |
| GET | `/api/admin/report/directory` | 从数据中心拉取公开的学校机房目录（`GET {中心}/api/directory`），返回 `{schools, rooms:[{school, room_name}]}`，用于首次登录选择本机学校机房；中心不可达返回 400 |
| POST | `/api/admin/report/push` | 立即上报未同步记录，返回 `{count, message}` |
| GET | `/api/admin/report/logs` | 最近 50 条上报日志 |

### 试卷 `paper` 结构

```json
{
  "multiple_partial": true,
  "questions": [
    {"id": "q1", "type": "single", "stem": "<p>题干 HTML</p>", "score": 5,
     "options": [{"key": "A", "text": "..."}, {"key": "B", "text": "..."}], "answer": ["B"]},
    {"id": "q2", "type": "multiple", "stem": "...", "score": 10,
     "options": [...], "answer": ["A", "C"]},
    {"id": "q3", "type": "judge", "stem": "...", "score": 5, "answer": true},
    {"id": "q4", "type": "blank", "stem": "...", "score": 10, "code_template": "print({{1}})\\nage = {{2}}(\"18\")",
     "blanks": [{"accept": ["print", "输出"], "ignore_case": true, "trim": true}, {"accept": ["int"]}]},
    {"id": "q5", "type": "program", "stem": "...", "score": 30, "language": "python",
     "starter_code": "n = int(input())\n",
     "test_cases": [{"input": "21\n", "output": "42\n"}, {"input": "3\n", "output": "6\n"}],
     "time_limit_ms": 4000, "reference": "print(int(input())*2)"}
  ]
}
```

- `stem` 入库前做白名单清洗：仅保留排版标签；图片只允许 `src` 为 `/files/<32位hex>.(png|jpg|jpeg|gif|webp)`。
- 导入试卷支持 `.json` 或 `.zip`（仅题干 `stem` 可放图片，选项 `text` 为纯文本）。图片需为 PNG / JPG / GIF / WEBP（单张 ≤ 5 MB；zip 内图片总量 ≤ 50 MB、最多 100 张），导入时由服务端保存到本机 `uploads/` 并替换为 `/files/...` 地址，失败会自动清理已保存图片。
- **从数据中心拉取**需有效机房令牌。教师机版不含答案、参考答案、测试用例或填空运行输入。重复拉取相同版本直接返回原记录。存在场次或提交时，新版另存。考后取答案使用 `GET /api/papers/{id}/answers?version=...&updated_at=...`，查询值来自下载响应头。中心发布后，教师机核对原卷版本，写入答案、`test_cases` 和 `run_input`，再判分。
- **JSON 导入**：`stem` 的 `<img>` 可用以下写法：
  - 直接写 base64 data URI：`<img src="data:image/png;base64,iVBORw0KGgo...">`；
  - 在试卷（`paper.images` 或顶层 `images`）或题目（`q.images`）中定义名称到 data URI 的映射，题干用 `<img src="fig1">` 或 `<img src="{{image:fig1}}">` 引用（同一图片多处引用只保存一份）；
  - 直接写已上传到本机的 `/files/<32位hex>.png` 地址；外链图片会被拒绝/清洗。
- **ZIP 压缩包导入**：压缩包内包含 1 个 `.json` 试卷文件和若干图片（可放在任意子目录），题干图片直接写包内相对路径（相对 JSON 所在目录或压缩包根目录，如 `<img src="images/fig1.png">`），也可用 `images` 名称映射指向包内图片路径；路径匹配不区分大小写，文件名唯一时也支持只写文件名。压缩包必须是标准 ZIP，单包 ≤ 60 MB，JSON 文件名任意（如 `paper.json`），未引用图片不影响导入，`.json` 多于 1 个时导入报错。**不含图片的试卷**：压缩包里只放 1 个 JSON 文件即可（无需 `images/` 目录）；直接导入单独的 `.json` 文件也仍然支持。

```text
模拟测试卷（一）.zip
├── paper.json
└── images/
    ├── fig1.png
    └── fig2.jpg
```
- `multiple_partial=true` 时多选少选（无错选）得一半分，错选 0 分。
- 代码填空题（`blank`）需提供 `code_template`，用 `{{1}}`、`{{2}}` … 标识第 1、2 空；每个空序号必须恰好出现一次，且数量与 `blanks` 数量一致；学生端会在代码模板的空位直接显示输入框，答案仍按 `{"blanks":[...]}` 提交并逐空比对 `accept`。可另配 `run_input`（stdin）与 `time_limit_ms`；若学生填写内容与 `accept` 文本不一致但未拿满分，后台会将填写内容代入模板运行，并与用每空第一个可接受答案生成的参考程序比较输出，输出一致则判满分，否则仍按逐空比对给分。
- 程序题 `language` 固定 `python`，`time_limit_ms` 默认 2000，最大 10000；`test_cases` 必填（至少 1 个，最多 20 个，每个用例输入和期望输出不能同时为空，各不超过 64KB），按 OJ 方式逐个用例运行，输出比较忽略行尾空格与末尾空行，按通过用例比例给分（全部通过为满分；部分通过按比例；学生程序报错、超时、输出不一致记作该用例失败，判题环境异常暂不出分）。中心下载版在发布答案后补齐用例。运行时为内嵌 CPython 3.12.0（WASI），无宿主文件、环境变量、子进程或网络访问。单实例线性内存上限 128 MiB，stdout/stderr 各限 64 KiB，超时中止实例。

### 名单导入格式

CSV（UTF-8 带/不带 BOM 或 GBK 均可，首行可带表头）：支持按表头列名自动映射，任意顺序，可包含 `学校,班级,姓名,准考证号,机房`（英文表头也支持：`school,class_name,name,exam_no,room_id`）；至少需要准考证号、姓名。无表头时按旧顺序 `exam_no,name,class_name,room_id,password` 解析（多余的密码列会被忽略）。JSON 为对象数组，`exam_no`、`name` 必填，`school`、`class_name`、`room_id` 可选：

```json
[{"exam_no":"S001","school":"台州市第一职业技术学校","class_name":"计算机1班","name":"张三"}]
```

`school` 直接保存学生所属学校（未填时取本机学校）；本机已设置学校时，`school` 与本校不符的行会被跳过（如全市一张覆盖多所学校的教师名单，导入时只保留本校教师）；`class_name` 按名称匹配班级，不存在自动创建；`room_id` 可填机房名称或机房 ID，不存在自动创建；不填时导入后班级、机房为空，可在学生名单中再编辑补填。教师机使用本机名单中的姓名和准考证号校验学生身份。

**关于机房信息**：从数据中心拉取的名单通常**不含机房信息**，学生导入后 `room_id` 为空，不预先指定机房；学生登录与场次考生筛选均不以机房归属拦截学生（场次按机房筛选时不会排除未填写机房的学生）。学生参加哪一场考试由场次考生名单决定。

## 4. 数据上报契约（本程序 → 外部中心）

手动点击「数据中心上报 → 立即上报」（`POST /api/admin/report/push`）推送未同步的成绩。地址留空时使用默认中心。中心卷未取回答案时跳过该卷。其余待上报答卷如有未完成判分的记录，会拒绝本次上报。后台没有定时上报。重判后原提交的 `revision` 递增，需再次手动上报；成绩或判分状态变化时还会递增 `score_version` 并重置 `synced=0`（即使原记录已上报也会重新进入待上报），回执核对 `revision`、`score_version` 与 `client_uuid`。未出分时 JSON 导出的 `total_score` 为 `null`。

按场次逐批上报：每次取出尚未同步数据中的一个场次（同一试卷的不同场次分开成批，兼容旧数据无场次时以 `exam_id` 作为场次键），合成一批 POST JSON，直到没有未同步记录：

```json
{
  "room_id": "room-1",
  "school": "台州市第一职业技术学校",
  "room_name": "1号机房",
  "session_id": "s_xxxx",
  "session_name": "上午场",
  "exam_id": "e_xxxx",
  "batch_id": "uuid",
  "paper_version": "v1",
  "multiple_partial": true,
  "questions": [
    {"id": "q1", "type": "single", "stem": "纯文本题干（图片以 [图片] 占位）", "score": 5,
     "options": [{"key": "A", "text": "..."}], "answer": ["B"]},
    {"id": "q4", "type": "blank", "stem": "...", "score": 10,
     "code_template": "print({{1}})", "blanks": [{"accept": ["1"], "ignore_case": true, "trim": true}]},
    {"id": "q5", "type": "program", "stem": "...", "score": 30, "reference": "参考答案/评分要点"}
  ],
  "records": [
    {
      "client_uuid": "uuid（提交时生成的幂等键）",
      "revision": 1,
      "score_version": 2,
      "exam_no": "S001",
      "school": "台州市第一职业技术学校",
      "name": "张三",
      "class_name": "计算机1班",
      "room_id": "1号机房",
      "session_id": "s_xxxx",
      "session_name": "上午场",
      "exam_id": "e_xxxx",
      "exam_title": "第一次模拟测试",
      "submitted_at": "2026-12-30T02:00:00Z",
      "updated_at": "2026-12-30T02:05:00Z",
      "ip": "192.168.1.20",
      "ua": "Mozilla/5.0 ...",
      "answers": { "q1": {"choice":"B"}, "q5": {"code":"..."} },
      "scores": [
        {"question_id":"q1","qtype":"single","max_score":5,"score":5,"source":"objective"},
        {"question_id":"q5","qtype":"program","max_score":30,"score":25,"source":"run_partial",
         "run_status":"wrong_answer","stdout":"42\n","stderr":"","comment":"..."}
      ],
      "total_score": 55
    }
  ]
}
```

`multiple_partial` 与 `questions` 是随批次上报的试卷题目快照（仅用于数据中心提交详情展示，不参与判分）：题干转为纯文本，不含图片本体与程序题测试用例；`scoring` 为 `full_credit`/`void` 的争议题也会带上。旧版教师机不传这两个字段时仍可正常上报，中心提交详情退回显示各题得分与原始作答。

请求头：

- `Content-Type: application/json`
- `X-Room-Id: <room_id>`（优先 `report.room_id`，其次系统设置的本机房 ID，最后 `"room"`）
- **机房绑定与令牌（必须）**：上报、拉取试卷/名单与考后取答案统一使用机房绑定得到的令牌，请求携带 `Authorization: Bearer <token>`；上报批次另带 `X-Signature: hex(HMAC-SHA256(token, 原始请求体))`。中心按令牌绑定的机房（学校、机房名称、`room_id`）识别，不再支持免令牌按学校机房名称上报，也不再需要人工分发上报码。
- **绑定流程（一次性）**：中心管理台先在「学校与机房」登记学校与机房；教师机首次初始化管理员（真实姓名）后必须立即从数据中心拉取的学校/机房列表中选择并调用 `POST {中心}/api/rooms/bind`（带上学校、机房名称、`room_id`、计算机名与管理员姓名），中心机房空闲时直接绑定成功、轮换令牌并在响应中返回机房令牌，教师机保存到上报配置；绑定不能跳过，完成后不能更改上报地址或重新绑定，绑错只能在「系统设置」删除所有数据后重新初始化并绑定。机房已被其他教师机绑定时中心返回 409 拒绝，需管理员在「学校与机房」解除绑定。教师退出登录或删除所有数据时调用 `POST {中心}/api/rooms/unbind` 解除绑定；解除后原教师机令牌立即失效。
- 考后从数据中心取回答案（`POST /api/admin/exams/{id}/fetch-answers`）使用同一机房令牌，各机房只在自己场次结束后才取答案，互不影响。

响应约定：

- 教师机仅在收卷完成后推送。中心需返回 2xx、`code=0` 和匹配的 `data.batch_id`。`received` 必须等于批次数量且等于 `inserted + updated + ignored`。`duplicates` 必须存在且等于 `ignored`。
- 只有内容和版本相同的重复记录可确认同步。回执缺失或含冲突时保留待上报状态。写回 `synced=1` 前还会校验 `client_uuid`、`revision` 和 `score_version` 未变。
- 非 2xx 或网络错误：记录 `sync_error` 与失败日志，提交保持未同步，待下次手动“立即上报”重试（同一时间只允许一个上报任务，重复触发返回“正在上报中，请稍候”）。
- 中心端按 `(room_id, session_id, exam_no)` 做 upsert，`client_uuid` 用于幂等去重；`session_id` 缺省时回退为 `exam_id`。
- 失败时不会丢失本地数据；也可随时用“导出成绩 JSON/CSV”导出成绩。
- **换机判分**：考试结束后来不及判分时，可在“系统设置 → 数据迁移”下载整机数据包，到另一台电脑安装程序并完成首次设置后导入该数据包，继续判分，判分完成后按上述上报配置推送到数据中心（数据包内已包含本机学校机房、上报配置与机房绑定，导入后可直接使用）。数据包内含机房令牌，请妥善保管。

### 争议题的计分字段

试卷、学生题目和答案响应采用相同的 `scoring` 字段。省略或空字符串按正常规则判分，`full_credit` 给所有已提交记录该题满分，`void` 将该题从满分与总分中剔除。其他值拒绝保存。下载响应头 `X-Paper-Updated-At` 与答案 `updated_at` 均必填且须一致；`X-Paper-Version` 与答案 `version` 携带试卷内容哈希，必填且须一致。

上报与 JSON 导出的题目 `source` 使用相应的 `full_credit` 或 `void`。作废题 `score` 为 `null`、`max_score` 为 0，原始分值仍保存在试卷中。两类争议题都不进入后台运行队列。

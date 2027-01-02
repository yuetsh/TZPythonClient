# 台州市中职Python技能测试程序（tzpython）设计文档

> 版本：v0.3（与当前实现同步）
> 运行环境：**主要 Windows 10 x64，兼容 Windows 7 SP1 x64**（同一份 exe，统一用 Go 1.20.14 + Python 3.8 编译打包）；学生机浏览器最低 Chrome 91（Win10 上的新版 Chrome / Edge 向上兼容）
> 形态：单个 `tzpython.exe`，内嵌 Web 服务、SQLite、前端静态资源、Python 3.8 运行环境
> 相关文档：接口契约见 [api.md](api.md)，功能/使用/边界测试清单见 [平台功能与测试梳理.md](平台功能与测试梳理.md)

---

## 1. 目标与边界

### 1.1 场景

- 每个机房一台教师机（固定内网 IP），运行本程序；学生机不装客户端、不连外网，浏览器访问 `http://教师机IP:端口`
- 学生输入准考证号与登录码登录（登录码由系统生成并随名单发放，管理台可查看/重置，不提供注册），在线答题并提交
- 每场考试时长一般在一小时以内，机房内几十名考生
- 试卷、名单由数据中心（`tzpythoncenter`，独立仓库）统一维护；教师机负责拉取名单/试卷、组织场次、本地判分、把成绩上报数据中心
- 外部使用流程：数据中心上传试卷（开启「允许拉取」）与名单 → 教师机首次设置本机学校/机房 → 拉取名单并确认本机房考生 → 拉取试卷、安排场次 → 学生答题 → 场次结束 →（中心来源试卷）考后取回答案重算客观题 → 手动上报成绩 → 数据中心查询/导出/统计

### 1.2 题型与判分

| 题型 | type | 判分方式 |
|---|---|---|
| 单选 | `single` | 自动判分 |
| 多选 | `multiple` | 自动判分（全对得分；`multiple_partial=true` 时少选得一半、错选 0 分） |
| 判断 | `judge` | 自动判分 |
| 代码填空 | `blank` | 自动判分：按空逐空比对 `accept`；未拿满分时后台将学生填空代入模板运行，与参考程序输出比对，一致则满分；提交时/结束取答案后异步 `pending_run` |
| 程序题 | `program` | 仅 Python：OJ 方式逐个运行 `test_cases`，按通过用例比例给分，自动完成 `graded` |

### 1.3 非目标

- 不做自动发现教师机 IP（学生手填 IP）
- 不兼容 IE11（最低 Chrome 91）
- 不做多语言程序题（程序题仅 Python）
- 不做公网暴露/多租户；默认面向可信机房内网
- 代码判题采用隔离模式（`python -I -B`）+ OS 级资源限制（Unix rlimit/进程组、Windows Job Object）+ 超时强杀 + 输出限制 + 黑名单扫描；不提供文件系统/网络完全隔离（兼容 Win7）

### 1.4 已确认决策

1. 题干支持富文本（含图片）：HTML 存储，服务端白名单清洗后入库；图片存数据目录 `uploads/`，通过 `/files/*` 访问，不依赖外网 CDN。
2. 同一准考证号只允许一处在线：再次登录踢掉前一个会话，被踢请求返回 401/40101。
3. 每人每场只有一条提交记录、只能提交一次：提交前二次确认；提交后答案锁定。
4. 考试通过「场次」组织：一份试卷可按机房/时间/名单安排多场；同机房或同一考生时间不可重叠。
5. 试卷可来自本地新建或数据中心拉取：中心来源试卷在教师机只读、无答案，机房绑定后考后凭机房令牌从数据中心取回答案再判分。
6. 程序题使用 OJ 测试用例自动判分。
7. 上报为**手动触发**（管理台「数据中心上报 → 立即上报」），不再有后台定时自动上报。

---

## 2. 总体架构

```
                              机房内网
  学生机 (Win7/Win10)                             教师机 (Win7/Win10)
┌───────────────────────┐                    ┌────────────────────────────────────┐
│ Chrome 91+            │  HTTP :8080        │ tzpython.exe                           │
│  ┌─────────────────┐  │ ─────────────────▶ │  ┌──────────────────────────────┐  │
│  │ 学生端 SPA       │  │                    │  │ HTTP Server (net/http + chi) │  │
│  │ 登录 / 答题/提交 │  │                    │  │  /api/student/*  学生接口     │  │
│  └─────────────────┘  │                    │  │  /api/admin/*    教师管理台    │  │
└───────────────────────┘                    │  │  /files/*        题干图片      │  │
                                             │  │  /            内嵌静态资源      │  │
  教师本机浏览器                              │  └──────┬───────────────────────┘  │
┌───────────────────────┐  HTTP 127.0.0.1   │  ┌──────▼───────────────────────┐  │
│ Chrome 91+ 管理台      │ ─────────────────▶ │  │ Service 层                    │  │
└───────────────────────┘                    │  │  名单 / 试卷 / 场次 / 提交 /   │  │
                                             │  │  判分 / 导出 / 上报 / 迁移      │  │
                                             │  └──────┬───────────────┬───────┘  │
                                             │  ┌──────▼──────┐  ┌─────▼───────┐  │
                                             │  │ SQLite      │  │ Judge 队列   │  │
                                             │  │ app.db(WAL) │  │ (Python 3.8)│  │
                                             │  └─────────────┘  └─────────────┘  │
                                             └─────────┬──────────────────────────┘
                                    拉取名单/试卷/答案 │  ▲  上报成绩（手动）
                                                       ▼  │
                                          数据中心 tzpythoncenter（独立仓库）
```

### 2.1 部署形态

- 教师机只需要 `tzpython.exe` 一个文件
- 首次启动把内嵌的 Python 3.8 embeddable 压缩包解压到数据目录
- 数据目录（默认 Windows `%LOCALAPPDATA%\tzpython\`，可用 `--data-dir` 指定）：
  - `app.db`（SQLite）
  - `python38\`（解压出的 Python 运行时）
  - `logs\app.log`
  - `uploads\`（题干图片与上传记录）
  - `config.json`（可选，覆盖默认配置）
- 启动后自动打开本机管理台页面；日志与界面显示学生访问地址 `http://<教师机IP>:<端口>`
- Windows 下以 GUI 子系统构建（`-H=windowsgui`），双击不显示命令行黑框：
  - 系统托盘常驻图标，右键菜单“打开管理台 / 退出”；退出时优雅停止 HTTP 服务与后台 worker
  - 单实例：再次双击 exe 读取数据目录 `runtime_port.txt` 定位已运行端口并打开管理台后退出
  - 运行日志写入 `logs\app.log`；关键错误/重置密码用系统消息框提示
  - 另提供控制台调试版 `tzpython-console.exe`（同一份代码，保留命令行输出）

### 2.2 参数

- `--data-dir <dir>`：指定数据目录
- `--port 8080`：监听端口（被占用时自动顺延查找），监听 `0.0.0.0`
- `--no-browser`：启动后不自动打开浏览器
- `--reset-admin`：重置 `admin` 密码为 `TA+4位数字`，写入 `initial_admin_password.txt` 并退出；首次登录需强制改密
- `--version`

---

## 3. 技术选型

| 层 | 选型 | 说明 |
|---|---|---|
| 语言/编译器 | **Go 1.20.14** | Go 1.21 起不支持 Win7；`go.mod` 写 `go 1.20`，依赖锁定兼容版本 |
| 构建 | `CGO_ENABLED=0 GOOS=windows GOARCH=amd64` | 纯 Go 静态产物，Win7 无需 VC 运行库 |
| SQLite | `modernc.org/sqlite` | 纯 Go 驱动 |
| 路由 | `github.com/go-chi/chi/v5` | 方法路由 |
| 密码哈希 | `golang.org/x/crypto/bcrypt` | 统一小写后再哈希（校验不区分大小写） |
| 静态资源 | `embed.FS` | 前端构建产物打进 exe |
| Python 运行时 | Python 3.8.10 embeddable amd64 zip | 3.8 是最后一个支持 Win7 的 Python；首次启动解压 |
| 前端 | Vue 3 + Vite + TypeScript + Naive UI | `build.target: 'chrome91'`；TipTap 富文本 + CodeMirror 代码编辑器 |
| 前端形态 | 学生端 / 管理台 两个入口 | 学生端轻量；管理台包含概览/学生名单/试卷与考试/提交与成绩/数据中心上报/系统设置 |

---

## 4. 代码结构

```
tzpython/
├── go.mod                      # go 1.20
├── README.md
├── docs/
│   ├── design.md               # 本文档
│   ├── api.md                  # 接口与上报契约
│   └── 平台功能与测试梳理.md     # 功能/使用/边界测试清单
├── cmd/tzpython/               # 入口：参数解析、初始化、托盘（platform_windows.go）
├── embed.go                    # 嵌入 web/dist、migrations、python38.zip
├── internal/
│   ├── config/                 # 程序名、版本、数据目录等配置
│   ├── store/                  # 打开 SQLite、PRAGMA、迁移
│   ├── model/                  # 试卷/题目模型、富文本题干
│   ├── auth/                   # bcrypt、随机令牌、CSRF、UUID
│   ├── pyembed/                # 内嵌 Python 3.8 zip 首次解压
│   ├── judge/                  # 定位 Python、黑名单检查、隔离与受限执行（Unix rlimit/进程组、Windows Job Object）
│   ├── service/
│   │   ├── service.go          # 会话、限速、设置、审计、后台循环（运行队列 + 超时检查）
│   │   ├── admin.go / admins.go# 管理员初始化、找回、登录、改密、教师账号管理
│   │   ├── org_students.go     # 班级/机房（按学校）、学生名单与导入
│   │   ├── roster_parse.go / xlsx.go # CSV/JSON/XLSX 名单解析
│   │   ├── center_rosters.go   # 数据中心名单拉取、候选解析、确认导入
│   │   ├── exams.go            # 试卷 CRUD/校验/清洗、中心试卷更新、旧开考接口兼容
│   │   ├── paper_import.go     # JSON/ZIP 试卷导入与图片入库
│   │   ├── center_papers.go    # 数据中心试卷列表/下载/同步更新
│   │   ├── paper_answers.go    # 考后从数据中心取回答案并重算
│   │   ├── sessions.go         # 场次安排、冲突检查、延时、结束、自动结束与答案触发
│   │   ├── student_exam.go     # 学生登录、场次解析、草稿、提交
│   │   ├── student_run.go      # 学生试运行（并发限制）
│   │   ├── grading.go          # 客观题/填空判分、异常重试、总分汇总
│   │   ├── blank_run.go        # 代码填空运行判分工具
│   │   ├── worker.go           # 程序题/填空运行队列（单 worker）
│   │   ├── submissions.go      # 提交列表/详情、上报配置、上报日志
│   │   ├── report.go           # HTTP 上报（机房令牌 + HMAC）、手动推送
│   │   ├── machine.go          # 本机学校机房设置、上报目录、默认值
│   │   ├── export.go           # CSV / JSON 导出、数据库备份
│   │   ├── uploads.go          # 题干图片上传与读取
│   │   ├── transfer.go         # 整机数据迁移包导出/导入
│   │   ├── clear.go            # 清空全部数据 / 清空学生名单
│   │   └── info.go             # 服务概览（局域网地址、Python 状态等）
│   └── httpapi/                # 路由、中间件、学生/管理 handler、导入解析
├── migrations/                 # 0001–0009 SQL 迁移
├── third_party/
│   └── python-3.8.10-embed-amd64.zip
├── web/
│   ├── src/shared/             # api 封装、公共样式
│   ├── src/student/            # 学生端入口与答题页
│   ├── src/admin/              # 管理台（Overview/Students/Exams/Submissions/Report/Settings）
│   └── dist/                   # 构建产物（不纳入版本库）
└── build.sh                    # 前端构建 + 交叉编译
```

---

## 5. 数据模型

### 5.1 SQLite 配置

```sql
PRAGMA journal_mode=WAL;
PRAGMA synchronous=NORMAL;
PRAGMA foreign_keys=ON;
PRAGMA busy_timeout=5000;
```

- 写连接池 `SetMaxOpenConns(1)`，避免 `SQLITE_BUSY`
- 数据库文件必须在本地 NTFS 磁盘（不支持网络共享盘）
- 迁移：`migrations/*.sql` 内嵌，`schema_migrations` 记录版本，启动时事务内依次执行
- 时间统一用 UTC RFC3339 字符串存储

### 5.2 主要表

- `classes(id, school, name, sort_order, ...)`：班级按学校唯一
- `rooms(id, school, name, note, ...)`：机房按学校唯一
- `students(exam_no PK, school, name, class_id, room_id, login_code, password_hash, status, updated_at, deleted_at)`：
  - 学生登录使用准考证号 + `login_code`（8 位十六进制，导入/新增时生成，`password_hash` 自 0002 起清空）
  - 软删除：`deleted_at` 非空表示已删除，不物理删除，保留场次名单与历史提交
  - `status`：`active` / `disabled`
- `exams(id, title, duration_min, paper_json, status, start_at, end_at, room_id, updated_at, source, center_paper_id, answers_ready, center_updated_at, center_paper_version)`：
  - `source`：空为本地试卷，`center` 为数据中心拉取试卷（只读）
  - `center_paper_id`：对应中心试卷 ID，用于去重与同步检测
  - `answers_ready`：中心试卷是否已取回答案（0/1）
  - `center_updated_at`：拉取/同步时中心侧 `updated_at`，用于判断中心是否有更新
  - `center_paper_version`：拉取/同步时中心响应的 `X-Paper-Version`（试卷内容哈希），取答案时须与答案 `version` 一致
  - `status/start_at/end_at/room_id` 仅兼容旧单考试模型；当前考试通过 `exam_sessions` 安排
- `exam_sessions(id, exam_id, room_id, name, start_at, end_at, status, created_at, updated_at)`：场次，`status` 存储为 `scheduled` / `ended`，running 与 closing 由时间动态计算
- `exam_session_students(session_id, exam_no)`：场次考生名单
- `submissions(id, session_id, exam_id, exam_no, answers_json, status, grading_status, total_score, objective_score, program_score, revision, score_version, synced_version, client_uuid, started_at, submitted_at, ip, ua, synced, sync_error, created_at, updated_at)`：
  - 唯一键 `(session_id, exam_no)`；`status` 为 `draft` / `submitted`
  - `grading_status` 支持 `none`、`waiting_answers`（等待中心答案）、`grading`（判分中）、`judge_error`（异常）、`graded`（已完成）
  - `score_version` 在成绩/判分状态变化时递增并重置 `synced=0`；`synced_version` 记录已上报的成绩版本，改分后可再次上报
- `submission_scores(submission_id, question_id, qtype, max_score, score, status, source, comment, run_status, updated_at)`：
  - 客观题/填空最终状态为 `auto`，程序题为 `graded`。未出分状态有 `waiting_answers`、`pending_run` 和 `judge_error`。
  - `scoring=full_credit` 或 `void` 优先于题型规则，直接写入同名 `source` 和 `graded` 状态。作废题不参与总分汇总。
- `program_runs(submission_id, question_id, run_status, exit_code, stdout, stderr, duration_ms, ran_at)`：保存程序题首个失败用例或填空运行输出
- `sessions(token PK, kind, subject, exam_id, expires_at, created_at, last_seen_at)`：学生/管理员会话，唯一键 `(kind, subject)` 保证同账号单会话；`last_seen_at` 用于在线心跳
- `admins(username PK, password_hash, must_change)`：管理员/教师账号
- `uploads(id, filename, mime, size, path, created_at)`：题干图片
- `settings(key, value)`：`school`、`room_id`、`python_path`、`report_config`
- `login_attempts(key, fail_count, window_start, locked_until)`：登录失败限速
- `report_logs(id, kind, payload_id, count, status, error, created_at)`：上报日志
- `audit_logs(id, actor, action, detail, created_at)`：审计日志

### 5.3 迁移要点（0001–0012）

- 0001 初始表结构
- 0002 `students.school`
- 0003 学生登录改为姓名 + 考号，清空历史密码哈希
- 0004 场次化：新建 `exam_sessions`、`exam_session_students`；重建 `submissions` 唯一键改为 `(session_id, exam_no)`，旧数据生成默认场次
- 0005 `classes`/`rooms` 增加 `school` 并按校唯一
- 0006 `exams` 增加 `source`、`center_paper_id`、`answers_ready`
- 0007 `students.deleted_at`
- 0008 `sessions.last_seen_at`
- 0009 `exams.center_updated_at`
- 0010 `submissions.score_version`、`synced_version`
- 0011 `exams.center_paper_version`
- 0012 `students.login_code`（并为已有学生生成登录码）
- 0013 待判队列部分索引
- 0014 `students.login_code_center` 标记统一码。启动时和每分钟向中心同步本校已导入的统一码，更新码和注销旧会话在同一事务内完成。
- 0009 `exams.center_updated_at`

---

## 6. 核心流程与规则

### 6.1 初始化、账号与会话

- **首次初始化**：没有任何管理员时，仅允许教师机本机（回环或本机网卡 IP）调用 `GET/POST /api/admin/setup` 设置第一个管理员（默认 `admin`）；用户名 2–32 位字母数字 `_ . -`，密码至少 6 位，两者校验均不区分大小写。非本机返回 403/40302。
- **忘记密码**：本机 `POST /api/admin/recover` 将 `admin` 重置为新密码并自动登录（不存在则重建），不影响其他教师账号。
- **教师账号**：管理员在「系统设置 → 教师账号管理」批量添加/重置密码/删除；密码留空自动生成 `TA+4位数字` 并返回显示；不能删除自己或最后一个管理员；重置或删除后该账号原会话失效。
- **`--reset-admin`**：重置 `admin` 密码，`must_change=1`；首次登录后必须先改密，否则除 `/me`、`/password`、`/logout` 外返回 403/40901。
- **会话**：
  - 管理员 Cookie `sid_admin`（Path `/api/admin`，12 小时）；学生 Cookie `sid_student`（Path `/api/student`，8 小时）
  - 同一账号再次登录会使旧会话失效；管理员登出调用 `DeleteSession` 删除服务端会话
  - 管理端非 GET 请求需带 `X-CSRF-Token`（`/login`、`/setup`、`/recover` 除外）
  - 登录失败限速：5 次/5 分钟锁定 5 分钟（学生按考号与 IP 分别计数，管理端按账号与 IP）
  - 后台每 30 秒清理过期会话

### 6.2 本机学校与机房

- 首次进入管理台弹出「设置本机学校与机房」：从数据中心 `/api/directory` 拉取已登记学校机房供选择
- 设置项 `school`（本机学校）与 `room_id`（本机房）：首次设置/保存时 `room_name` 可按名称查找或自动创建机房并归属本机学校
- 作用：
  - 拉取数据中心名单/候选必须已设置本机学校；导入时只保留本校行
  - 上报配置未填学校/机房名称时用于补齐默认值
  - 管理台班级/机房列表按本机学校过滤与归属
  - 删除已设置为本机机房的机房会被拒绝

### 6.3 学生名单

- 字段：准考证号、学校、姓名、班级、机房、登录码、状态；登录使用准考证号 + 登录码
- 默认列表按准考证号排序；已删除学生可通过 `deleted=1` 查看并恢复
- 学生所属机房不影响登录；参加哪场考试由场次考生名单决定
- 不提供公开候选人列表接口；学生需输入准考证号与本人登录码，登录码可在管理台学生名单查看或重置
- **名单解析与导入规则**（`ParseRosterFile`，数据中心名单导入共用）：
  - 支持 CSV / JSON / XLSX（第一个工作表；数值单元格按原始文本读取）
  - CSV 支持 UTF-8（带/不带 BOM）或 GBK，可带表头自动映射（`学校/班级/姓名/准考证号/机房` 及英文列名），无表头按旧顺序 `exam_no,name,class_name,room_id,password`（密码忽略）
  - JSON 为对象数组，`exam_no`、`name` 必填，`school`、`class_name`、`room_id` 可选
  - 学校未填取本机学校；本机已设置学校时其他学校行跳过并计入 `errors`
  - 班级/机房按名称匹配，不存在自动创建；`kind=teacher` 未填班级归入「教师」班级
  - `replace=1`：先把现有学生标记软删除再导入（旧学生可恢复，不删场次名单）；同考号 upsert
- **从数据中心拉取**：
  - `GET /api/admin/students/center?kind=student|teacher` 列出中心名单（须已设置本机学校）
  - 推荐流程：`GET /api/admin/students/center/candidates` 获取学生/教师候选 → 前端按班级多选、取消请假学生、勾选任课老师并预览 → `POST /api/admin/students/center/confirm` 导入为本机房考生：
    - 学生保留班级，空班级归一为「未分班」，统一归入本机机房
    - 任课老师归入「教师」班级；教师名单未填准考证号时按 `sha1(school+"\x00"+name)` 生成稳定考号 `TA+4位数字`（与数据中心规则一致，拉取候选时即返回该考号）
    - 名单去重，至少选一人
  - 也可走 `import-center` 按名单文件整份导入（非本校行跳过）

### 6.4 试卷模型、校验与导入

- `paper` 结构：`multiple_partial` + `questions[]`，题目字段含 `id/type/stem/score/options/answer/blanks/code_template/run_input/test_cases/reference/starter_code/time_limit_ms/language` 等，详见 [api.md](api.md)
- 校验规则（`SanitizeAndValidatePaper`）：
  - 试卷至少 1 题；标题非空；时长 1–600 分钟；题号唯一非空；分值 >0；题干清洗后非空
  - 单选/多选至少 2 个选项，key/文本非空且唯一；本地试卷必须配置答案且答案在选项内（中心来源无答案版本跳过答案必填）
  - 判断必须配置布尔答案
  - 代码填空：`code_template` 必填、`blanks` 至少 1 个；`{{n}}` 数量与序号必须与 `blanks` 对应；本地试卷每空至少 1 个非空 `accept`；`run_input`、`time_limit_ms` 保留（100–10000，默认 2000）
  - 程序题：`language` 固定 `python`；`test_cases` 必填 1–20 个，每用例输入/输出不能同时为空且各 ≤64KB；`time_limit_ms` 100–10000 默认 2000
- 题干清洗白名单：保留排版标签（`p br div span strong b em i u s sub sup h1-h4 ul ol li blockquote pre code hr table thead tbody tr th td a img` 等）；`img[src]` 仅允许 `/files/<32位hex>.(png|jpg|jpeg|gif|webp)`；`a[href]` 仅 `http(s)://` 或 `/files/`；`span[style]` 仅字号 12–50px；脚本、事件属性、外链图片等全部剥离
- 导入（数据中心拉取复用本机导入流程）：
  - `.json` 或 `.zip`（≤60 MB）；zip 必须标准 ZIP、恰好含 1 个 JSON，图片可放任意子目录，未引用图片忽略
  - 图片 PNG/JPG/JPEG/GIF/WEBP，单张 ≤5 MB，zip 内总量 ≤50 MB、最多 100 张；入库到 `uploads/` 并转为 `/files/...`；失败清理已存图片
  - JSON 中图片可写 base64 data URI、名称映射（`images` / `q.images`，`<img src="fig1">` 或 `{{image:fig1}}`）、已存在 `/files/...`；外链图片被拒绝/清洗
  - zip 内引用为相对 JSON 目录或包根目录路径，不区分大小写，文件名唯一时可只写文件名
- 中心来源试卷：拉取/同步时先 `HidePaperAnswers` 移除选择/判断/填空答案、`accept` 与 `reference`，保留程序题测试用例用于 OJ 判分

### 6.5 数据中心试卷：拉取、只读、同步、取答案

- **地址推导**：上报配置 `report.url` 推导中心根地址（如 `https://tzpython.xuyue.cc/api/report` → `https://tzpython.xuyue.cc`）；未配置时使用 `DefaultReportURL`；完成机房绑定（`report.token` 非空）时请求携带 `Authorization: Bearer <token>`
- **拉取**：
  - `GET /api/admin/exams/center` 列出中心 `public=1` 试卷
  - `POST /api/admin/exams/import-center` 下载 `.json/.zip` 并走导入流程，标记 `source=center`、`center_paper_id`、`center_updated_at`、`answers_ready=0`
  - 同一中心试卷不会重复创建：再次拉取按同步规则原地更新
- **只读**：本地保存/编辑接口对 `source=center` 试卷返回“数据中心拉取的试卷不能修改”；不能用不同来源覆盖
- **同步更新**（管理台显示中心 `updated_at` 不同即「有更新」）：
  - 结构兼容判定 `papersCompatibleForSync`：题目数量与顺序、每题 ID、题型、选项数量与 key、填空空数一致；题干/选项文字/分值/测试用例/模板内容等可变化
  - 考试进行中且结构不兼容 → 拒绝；已有任何作答记录（含草稿）且结构不兼容 → 拒绝
  - 兼容时原地更新标题、时长、试卷内容，`answers_ready` 重置为 0、`center_updated_at` 更新；已有草稿保留
  - 更新后清理不再被任何试卷引用的旧题干图片
  - 考试中或已有交卷时，管理台在同步前提示影响范围。同一卷所有场次的自动成绩都需重判，程序题按新用例重新运行。学生端约每 5 秒轮询并提示更新的可见题目，已交卷仍锁定。系统未保留每名学生所见的试卷快照。
- **取回答案**：
  - 接口 `POST /api/admin/exams/{id}/fetch-answers`；自动触发：场次结束时若试卷为 `source=center`、`answers_ready=0` 且所有场次已结束，后台尝试调用一次
  - 前提：必须已完成机房绑定（中心 `/api/papers/{id}/answers` 需有效 Bearer 机房令牌）；至少安排过一个场次且所有场次均已结束
  - 验证试卷 ID 及版本。下载文件的 `X-Paper-Updated-At` 与答案响应的 `updated_at` 须存在且一致；`X-Paper-Version` 与答案 `version` 存在时也须一致。再次检查场次与本地版本，逐题校验 ID、题型、填空数量及答案完整性。程序题仅合并 `reference`。
  - 在同一事务中写回 `paper_json`、`answers_ready=1` 并重判本机已提交的答卷。首次取答案复用本版程序题结果，已取过答案时再次获取将重跑程序题。每次重判递增 `revision` 并重置上报状态，后台任务及上报回执均核对提交版本。
  - 上报门槛：中心来源试卷必须 `answers_ready=1` 才会上报
  - 注意：同步兼容更新会把 `answers_ready` 重置为 0；如果所有场次已经结束，不会自动再次取答案，需手动点击获取

### 6.6 场次与考试生命周期

- 场次 = 试卷 + 可选机房 + 时间窗口 + 考生名单；同一试卷可安排多场，按场次独立存储提交与上报
- 状态由时间动态计算 `sessionState`：
  - 存储 `ended` → ended
  - `end_at <= now` → ended
  - `start_at > now` → scheduled
  - 否则 running
- **创建**：时间必填且结束晚于开始；空名称自动生成「第 N 场」；名单可空、去重，学生必须存在、未删除、启用
  - 冲突检查：同机房时间重叠（任一机房为空时不判机房冲突）；同一考生时间重叠（提示姓名 + 考号）；只与未 `ended` 场次比较
  - 安排新场次时，已有本试卷提交记录的考号默认不选中（`GET /exams/{id}/submitted-exam-nos`）
- **修改**：
  - 已结束不能改
  - 未开始：可改机房/名称/时间/名单；开始时间须晚于当前时间；再做冲突检查
  - 进行中：仅允许调整考生名单（名称/时间/机房忽略）；可新增考生（做考生时间冲突检查）；不能移除已登录（90 秒心跳内）或有提交/草稿记录的考生；名单不能为空
- **结束**：`POST /sessions/{id}/end` 或后台每 2 秒扫描 `end_at + 30 秒宽限 <= now` 自动结束；非空草稿提交成功后写 `status=ended`，自动收卷保留原 `end_at`；把该场 `status=draft` 且 `answers_json` 非空的记录自动提交（空草稿不自动提交，显示缺考）；结束后若满足条件触发取答案
- **延时**：`POST /sessions/{id}/extend` 仅进行中，1–600 分钟；更新 `end_at` 前再次检查冲突
- **删除**：进行中不能删；有任何提交记录（含草稿）不能删；删除时同时删除场次名单
- **旧接口兼容**：`POST /api/admin/exams/{id}/start` 会按试卷默认机房与全部启用未删除学生创建一场立即开始的场次
- **判分/复习**：场次列表/详情返回考生、提交数/已提交数、剩余秒数

### 6.7 学生端

- 登录：准考证号 + 登录码（登录码 trim 后不区分大小写比对）；学生必须启用未删除；失败按考号与 IP 限速；新登录踢掉旧会话
- 场次选择优先级：进行中 > 最近下一场未开始 > 最近已结束 > 无考试
  - scheduled：显示未开始/ready，不返回题目
  - running：返回清洗后的题目正文（不含答案/accept/reference）、`remaining_seconds`、本人草稿、`paper_version`
  - ended：显示已结束，不返回题目
- 草稿与提交：
  - `PUT /api/student/answers` 整卷覆盖草稿；服务端只保留试卷内题号并按题型清洗结构；代码超过 64KB 按 UTF-8 边界截断
  - `POST /api/student/submit` 仅一次；请求体带 `answers` 时使用它，省略时用草稿；提交后拒绝再次保存/提交
  - 保存、试运行和提交都校验 `session_id`。截止后的 30 秒为 `closing`，只接受该场最终交卷。收卷完成前禁止获取答案和上报。
- 倒计时防篡改：前端以服务端 `remaining_seconds` 为基准，用 `performance.now()` 单调时钟递减（300ms tick），每 5 秒轮询 `/api/student/status` 校准时同时刷新心跳；到点前端自动提交
- 试卷版本刷新：`/api/student/status` 返回 `paper_version = sha256(title + duration + paperJSON)` 前 16 位；变化时前端重新拉取 `/api/student/exam` 更新题目，已作答内容保留
- 在线心跳：`sessions.last_seen_at` 在已登录学生请求时更新；超过 90 秒无请求视为离线；退出登录删除会话
- 试运行 `POST /api/student/run-code`：
  - 仅 running 且本人未提交；支持 `program`（传 `code`，默认 stdin 为第一个测试用例输入）与 `blank`（传 `blanks`，代入 `code_template`，默认 stdin 为 `run_input`）；代码总长 ≤100KB
  - 全局最多 8 个并发，排队等待最多 30 秒；结果 `{status, exit_code, stdout, stderr, duration_ms, reason}`；不计成绩、不写提交记录
- 成绩不实时反馈给学生

### 6.8 判分与后台任务

**后台任务**（`Service.Start` 启动 2 个 goroutine）
- `runWorker` 串行处理数据库中已提交答卷的 `pending_run` 题目。通道只用于唤醒。
- 启动、提交、重判或迁移导入后唤醒，另每 30 秒检查一次遗留任务。
- `tickLoop`：每 2 秒检查场次超时并自动结束；每 30 秒清理过期会话
- 上报**没有**后台定时任务，仅由管理台手动触发 `PushNow`

**客观题**（`GradeObjective`）：
- 单选：完全相等得满分
- 多选：空选/错选 0 分；全对满分；少选且 `multiple_partial=true` 得 `round2(score*0.5)`
- 判断：布尔相等得满分
- 代码填空文本：每空平均分配分值，逐空与 `accept` 列表比对（支持 `ignore_case`、`trim`），累计后 `round2`
- 所有分数保留 2 位小数

**代码填空运行判分**：
- 提交时若 `blankCanRunGrade`（有模板、每空都有非空 `accept`）且文本得分 < 满分 → 置 `pending_run` 入队
- worker 先计算文本兜底分 `exact`；仅当学生每空都非空且能构造参考程序（每空取第一个非空 `accept`）时，分别运行学生代入程序与参考程序（题目的 `run_input`、`time_limit_ms`）
- 学生代码运行成功且输出与参考程序一致时给满分，标记 `source=run_ok`。学生代码运行失败或输出不一致保留文本分。环境异常或参考程序运行失败标记 `judge_error`。
- 输出归一化：统一换行、去掉每行行尾空格/Tab、去掉末尾空行；不忽略行内空格/中间空行/大小写

**程序题 OJ**：
- 提交后所有程序题置 `pending_run` 入队；逐个用例运行，stdin 为用例输入，时限 `time_limit_ms`
- 输出不一致、学生代码报错、超时或命中黑名单计为该用例失败，继续测试其他用例。运行环境故障则中止本题判分。
- `program_runs` 保存首个失败用例的状态/退出码/stdout/stderr，`duration_ms` 为全部用例累计耗时
- 全部通过：满分 `source=run_ok`；部分通过：`round2(score*passed/total)` `source=run_partial`；0 通过：0 分 `source=run_fail`；均置 `status=graded`
- 解释器在资源限制生效后才读取放行信号，并在运行学生脚本前发出启动标记。未收到标记按判题环境异常处理，不计零分。
- 执行环境：临时目录写 `main.py`，以 `python -I -B` 隔离模式运行；精简环境变量；stdout/stderr 各截断 64KB；Unix 通过 `sh` 设置 CPU/内存/文件大小/打开文件数/核心转储 rlimit 并 `Setpgid`，超时杀死整个进程组；Windows 启动后挂入 Job Object（内存 512MB、最多 16 进程、KILL_ON_JOB_CLOSE），超时终止整个 Job；黑名单正则在 `internal/judge/judge.go`
- worker 完成时校验 submission 状态/version 与 score 仍为 `pending_run`，避免过期任务覆盖

**异常重试与汇总**
- 「提交与成绩」显示判分说明。修复环境后可重试异常程序题或代码填空题，使用服务器保存的试卷与作答。试卷有误时先同步中心修订版。
- `recompute` 按判题异常、等待答案、运行中、已完成的优先级汇总状态。只有所有题目已出分，才写入 `objective_score`、`program_score` 和 `total_score`，否则三者均为 NULL。成绩或判分状态变化时递增 `score_version`、重置 `synced=0` 与 `sync_error`，使改分后可以重新上报；未变化时保持原同步状态。

### 6.9 上报与数据中心对接

- 配置 `report_config`：`{url, token, mode, room_id, school, room_name}`；`mode` 固定 `after_grading`（保留兼容旧配置）
- 管理台「数据中心上报」页可配置：
  - 上报地址（默认 `https://tzpython.xuyue.cc/api/report`，本地调试可改为 `http://127.0.0.1:9000/api/report`）
  - 机房绑定：教师机在「数据中心上报」页（或首次/修改本机学校机房时自动）向中心提交绑定申请，中心管理员在「学校与机房」确认后，教师机自动取得机房令牌并写入 `report_config`（token、room_id、school、room_name），无需人工填写或分发上报码
  - 绑定接口：`POST /api/rooms/bind`（公开，提交申请，返回 claim_id/poll_token）与 `POST /api/rooms/bind/status`（轮询状态，确认后返回机房令牌）；中心管理端提供待确认列表、通过、拒绝、解除绑定（轮换令牌使原教师机失效）
  - 学校名称、机房名称、机房 ID 由绑定结果自动写入；URL 若填写须为 http/https 完整地址
- 鉴权（必须使用机房令牌）：
  - `Authorization: Bearer <token>`；上报批次另带 `X-Signature: hex(HMAC-SHA256(token, 原始请求体))`
  - 中心不再支持免令牌按学校+机房名称上报，答案接口同样校验机房令牌
  - 均带 `X-Room-Id`
- 推送范围与流程（`PushNow`）：
  - 仅 `status=submitted`、`grading_status='graded'`、`synced=0`，且（试卷非 center 或 `answers_ready=1`）的记录
  - 按 `(exam_id, session_id)` 分组，每次取一个组（`MAX(id) DESC`）拼批次 POST；校验中心回执的批次号、接收数量、写入数量和重复记录数后，按 `client_uuid`、`revision` 和 `score_version` 确认同步，循环直到没有待推送组
  - 非 2xx/网络错误：写 `sync_error` 与失败日志，提交保持未同步
  - 并发保护：`pushMu.TryLock`，重复触发返回“正在上报中，请稍候”
  - **只有手动触发**（管理台按钮或 `POST /api/admin/report/push`），不受任何 `enabled` 开关影响（字段已不存在）
- 上报记录结构见 [api.md](api.md) §4
- 成绩导出：`GET /api/admin/export/submissions.csv|json`（可按 `exam_id`、`session_id`）

### 6.10 数据迁移、清空与备份

- **数据迁移导出** `GET /api/admin/data/export`：ZIP（`tzpython-data-<时间>.zip`）包含
  - `data.json`：`classes`、`rooms`、`students`、`exams`、`exam_sessions`、`exam_session_students`、`submissions`、`submission_scores`、`program_runs`、`uploads`、`report_logs`、`audit_logs` 以及设置项 `school`、`room_id`、`report_config`、`report_binding`（注意：`report_config` 含机房令牌，需妥善保管）
  - `uploads/` 题干图片
- **数据迁移导入** `POST /api/admin/data/import`（≤300 MB，`confirm=导入数据`）：
  - 覆盖全部业务表与 `school`/`room_id`/`report_config`；保留管理员账号、管理员会话与 `python_path`
  - 导入后自动恢复数据库中待运行的任务
  - 导入后重新入队 `pending_run` 题目；处理图片替换并在成功后清理旧图；失败回滚
- **清空全部数据** `POST /api/admin/clear-data`（`confirm=DELETE_ALL`）：
  - 删除班级、机房、学生、试卷、场次及名单、提交/得分/运行、上传图片（记录 + 磁盘文件）、上报日志、学生会话与登录失败记录；重置 `school`/`room_id`；重置 `submissions`/`report_logs` 自增
  - 保留管理员账号、管理员会话、`report_config`、`python_path`、审计日志
- **清空学生名单** `POST /api/admin/clear-students`（`confirm=CLEAR_STUDENTS`）：
  - 删除学生、班级、除本机当前机房外的其他机房、全部场次考生名单、学生会话与学生登录失败记录
  - 保留本机机房（顶部学校/机房设置不丢）、试卷、场次、提交成绩、上传图片、上报日志、管理员与本机/上报配置
- **数据库备份** `POST /api/admin/settings/backup`：`VACUUM INTO` 到指定路径

### 6.11 图片上传

- 图片上传 `POST /api/admin/uploads`：png/jpg/gif/webp ≤5 MB，返回 `/files/<32hex>.<ext>`；`/files/*` 只按 `uploads` 表记录查找返回，防路径穿越

---

## 7. 安全设计

- 首次初始化/找回管理员密码仅限本机请求（回环或本机网卡 IP）
- 密码 bcrypt 哈希；管理员/教师用户名与密码校验不区分大小写；登录失败限速 5 次/5 分钟锁定 5 分钟
- Cookie 会话 + CSRF Token（管理端非 GET）；同一账号唯一会话，重登踢旧会话
- 学生登录校验准考证号 + 登录码，绑定名单；不提供公开候选人列表；管理端接口需要管理员会话
- 题干 HTML 白名单清洗；图片仅本机 `/files/...`；上传文件按表记录读取
- 代码执行：黑名单正则 + 临时目录 + `-I` 隔离模式 + 精简环境变量 + OS 资源限制（Unix rlimit/进程组，Windows Job Object）+ 超时杀进程树 + 输出截断
- 上报中心按机房令牌鉴权并校验 HMAC 签名；中心答案接口需要有效 Bearer 机房令牌，令牌由机房绑定确认后下发
- 数据迁移包含 `report_config` 中的机房令牌，文件传播时注意保管

---

## 8. 接口概览

完整接口清单与请求/响应格式见 [api.md](api.md)。路由位于 `internal/httpapi/server.go`：

- 学生端 `/api/student/*`：`students`、`login`、`logout`、`exam`、`answers`、`submit`、`status`、`run-code`
- 管理端 `/api/admin/*`：
  - 认证：`setup`、`recover`、`login`、`logout`、`me`、`password`、`admins*`
  - 基础：`info`、`settings`、`settings/backup`、`machine/options`、`clear-data`、`clear-students`
  - 名单：`classes*`、`rooms*`、`students*`、`students/center*`
  - 试卷与场次：`exams*`、`exams/center`、`exams/import-center`、`exams/{id}/fetch-answers`、`exams/{id}/submitted-exam-nos`、`sessions*`
  - 成绩与导出使用 `submissions*`、`submissions/{id}/retry`、`export/submissions.csv|json`
  - 上报与数据：`report/config`、`report/push`、`report/logs`、`report/directory`、`data/export`、`data/import`
- 静态资源：`/` 学生端、`/admin` 管理台、`/files/*` 题干图片

---

## 9. 历史兼容与已移除功能

- **AI 阅卷已移除**：原 `internal/grader`（DeepSeek 客户端）、`internal/service/ai.go`、AI 配置/测试接口、`adopt-ai` 接口与前端 AI 面板均已删除；程序题统一由 OJ 测试用例判分
- 教师机不提供人工评分接口，争议题由数据中心统一设置并在教师机同步后重判。
- 原 `/admin/ai` 前端路由重定向到 `/admin/report`（「数据中心上报」）
- 原 `teacher_name` 上报字段已从教师机配置移除；中心仍兼容接收旧版本教师机上报的 `teacher_name`

---

## 10. 构建与兼容

```bash
# 依赖：Bun（构建前端）、Go（支持 GOTOOLCHAIN 自动下载 go1.20.14）
./build.sh
```

- 前端构建目标 `chrome91`，内置少量 polyfill（`Object.hasOwn`、`Array.prototype.findLast/at` 等）
- 产物：`dist/tzpython.exe` / `dist/台州市中职Python技能测试程序.exe`（Windows amd64 托盘版）、`dist/tzpython-console.exe`（控制台版）、`dist/tzpython-local`（本机测试）
- Go 1.20.14 + `CGO_ENABLED=0`，纯 Go SQLite，不依赖 VC++ 运行库
- Win7 实机验证需真实 Windows 环境；本机开发环境为 Linux，已通过接口与业务单元测试

---

## 11. 已知边界与注意事项

1. 场次自动结束任务每 2 秒执行；`end_at` 后 30 秒内只接受原场次的最终交卷，宽限期结束后 `sessionState` 返回 ended 并拒绝提交。
2. 中心卷的客观题在取回答案前处于等待状态，整卷成绩留空。上报要求 `answers_ready=1`，未完成机房绑定无法取答案和上报。
3. 同步兼容更新会重置 `answers_ready=0`；若全部场次已结束不会自动重取，需要手动获取。
4. 程序题黑名单为正则匹配，注释/字符串中出现 `open(`、`os.`、`import os` 等也会被判失败。判题已增加 OS 级资源限制与进程树终止，但未做文件系统/网络命名空间级强隔离。
5. `clear-students` 会删除其他机房并清空全部场次考生名单，但保留场次本身与提交成绩。
6. 上报仅手动触发；`PushNow` 不受开关限制，只检查上报地址是否配置。

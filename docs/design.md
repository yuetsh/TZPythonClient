# 台州市中职Python技能测试程序（tzpython）设计文档

> 版本：v0.2（与实现同步）  
> 运行环境：**主要 Windows 10 x64，兼容 Windows 7 SP1 x64**（同一份 exe，统一用 Go 1.20.14 + Python 3.8 编译打包）；学生机浏览器最低 Chrome 91（Win10 上的新版 Chrome / Edge 向上兼容）  
> 形态：单个 `tzpython.exe`，内嵌 Web 服务、SQLite、前端静态资源、Python 3.8 运行环境

---

## 1. 需求与边界

### 1.1 场景

- 每个机房一台教师机（固定内网 IP），运行本程序
- 学生机不装客户端、不连外网，在浏览器手填 `http://教师机IP:端口` 访问
- 学生选择姓名并输入准考证号登录（账号由后台导入，不提供注册，无需密码），在线答题并提交
- 每场考试一小时以内，机房内一般几十名考生
- 多个机房的数据集中到外部中心服务器，由中心程序另行实现；本程序负责把数据**送出去**、把名单**导进来**

### 1.2 题型

| 题型 | type | 判分方式 |
|---|---|---|
| 单选 | `single` | 自动判分 |
| 多选 | `multiple` | 自动判分（全对得分；可选少选得一半、错选 0 分） |
| 判断 | `judge` | 自动判分 |
| 代码填空 | `blank` | 自动判分（在代码模板的空缺处填代码，逐空比对可接受答案列表；未拿满分时后台运行代入后的代码并与参考程序比较输出，输出一致判满分） |
| 程序题 | `program` | 仅 Python：先运行判定是否成功；失败 0 分；成功进入 AI / 人工阅卷 |

### 1.3 非目标（本期不做）

- 不实现中心服务器 / 汇总管理台 / 大模型调用（由外部中心实现，本程序只提供对接契约与 HTTP 客户端）
- 不做自动发现教师机 IP（学生手填 IP）
- 不兼容 IE11（最低 Chrome 91；Win7 上 Chrome 109 为最后一个支持版本，91 及以上均可）
- 不做多语言程序题（程序题仅 Python）
- 不做公网暴露/多租户；默认面向可信机房内网
- 不做强沙箱（Win7 无现成方案，采用超时 + 输出限制 + 黑名单扫描的受控执行）

### 1.4 已确认决策（2026-12-30）

1. **题干支持富文本（含图片）**：管理台使用富文本编辑器录入（富文本以 HTML 存储，服务端白名单清洗后入库）；图片上传到数据目录 `uploads/`，通过 `/files/*` 访问，不依赖外网 CDN。
2. **程序题 AI 阅卷在教师机完成**：教师机直接调用 DeepSeek API，API Key 由教师在管理台自行填写（默认 `base_url=https://api.deepseek.com`，模型 `deepseek-chat`）；未配置 Key、教师机无法访问 DeepSeek 或调用失败时退回人工阅卷。
3. **同一准考证号只允许一处在线**：再次登录时踢掉前一个会话，被踢会话的请求返回 401，前端提示“已在其他设备登录”。
4. **每人每场只有一条提交记录，只能提交一次**：学生提交前需二次确认；提交后答案锁定，服务端拒绝再次提交或修改草稿。
5. **教师机可编辑机房、班级等基础信息**：管理台提供“基础信息”页维护 `rooms`（机房）和 `classes`（班级）字典；导入名单最少只需准考证号、姓名，班级、机房可在导入后到学生名单补填；若名单中带了班级/机房列，则按名称自动匹配或创建；学生编辑、考试归属等从这两个字典里选。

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
└───────────────────────┘                    │  │  /            内嵌静态资源      │  │
                                             │  └──────┬───────────────────────┘  │
  教师本机浏览器                              │         │                          │
┌───────────────────────┐  HTTP 127.0.0.1   │  ┌──────▼───────────────────────┐  │
│ Chrome 91+ 管理台      │ ─────────────────▶ │  │ Service 层                    │  │
└───────────────────────┘                    │  │  名单 / 试卷 / 考试 / 提交 /   │  │
                                             │  │  阅卷 / 导出 / 上报            │  │
                                             │  └──────┬───────────────┬───────┘  │
                                             │         │               │          │
                                             │  ┌──────▼──────┐  ┌─────▼───────┐  │
                                             │  │ SQLite      │  │ Judge 队列   │  │
                                             │  │ app.db(WAL) │  │ (Python 3.8)│  │
                                             │  └─────────────┘  └─────────────┘  │
                                             └─────────┬──────────────────────────┘
                                                       │ ① 名单导入(CSV/JSON)
                                                       │ ② 上报(HTTP 推送 / 导出文件)
                                                       ▼
                                             外部中心服务器（另行实现）
```

### 2.1 部署形态

- 教师机只需要 `tzpython.exe` 一个文件
- 首次启动时，把内嵌的 Python 3.8 embeddable 压缩包解压到数据目录（约 18–20 MB）
- 数据目录：
  - Windows：`%LOCALAPPDATA%\tzpython\`
    - `app.db`（SQLite）
    - `python38\`（解压出的 Python 运行时）
    - `logs\app.log`
    - `uploads\`（预留）
    - `config.json`（可选，覆盖默认配置）
  - 也可通过 `--data-dir` 指定
- 教师机程序启动后自动打开本机管理台浏览器页面；控制台/日志显示学生访问地址 `http://<教师机IP>:<端口>`
- Windows 下以 GUI 子系统构建（`-H=windowsgui`），双击不显示命令行黑框：
  - 系统托盘常驻图标，右键菜单“打开管理台 / 退出”（左键双击打开管理台）；点“退出”优雅停止 HTTP 服务与后台 worker 后退出进程
  - 单实例：命名互斥量 `Local\tzpython_tray_single_instance`，再次双击 exe 读取数据目录 `runtime_port.txt` 定位已运行端口并打开管理台后退出
  - 运行日志写入 `logs\app.log`；关键错误/重置密码用系统消息框提示
  - 另提供控制台调试版 `tzpython-console.exe`（同一份代码，不带 `-H=windowsgui`，保留命令行输出）

### 2.2 端口

- 默认 `8080`，可通过配置修改；避开极域常用端口 7000–7006
- 端口被占用时自动顺延尝试（8080 → 8081 …），并在管理台醒目显示实际地址
- 监听 `0.0.0.0:端口`（机房内网），同时校验 Host/Origin

---

## 3. 技术选型

| 层 | 选型 | 说明 |
|---|---|---|
| 语言/编译器 | **Go 1.20.14** | Go 1.21 起不支持 Win7；`go.mod` 写 `go 1.20`，全部依赖锁定兼容 Go 1.20 的版本 |
| 构建 | `CGO_ENABLED=0 GOOS=windows GOARCH=amd64` | 纯 Go 静态产物，Win7 无需 VC 运行库 |
| SQLite | `modernc.org/sqlite` | 纯 Go 驱动，锁定声明 `go 1.20` 的版本 |
| 路由 | `github.com/go-chi/chi/v5` | Go 1.20 标准库 ServeMux 不支持方法路由 |
| 密码哈希 | `golang.org/x/crypto/bcrypt` | 锁定兼容 go1.20 的版本 |
| 静态资源 | `embed.FS` | 前端构建产物直接打进 exe |
| Python 运行时 | Python 3.8.10 embeddable amd64 zip | 3.8 是最后一个支持 Win7 的 Python；zip 嵌入 exe，首次启动解压 |
| 前端构建 | Vite 8 + Vue 3 + TypeScript + Naive UI | `build.target: 'chrome91'`、`cssTarget: 'chrome91'`；对 TipTap 依赖的较新内置 API（`Object.hasOwn`、`Array.prototype.findLast/at` 等）做轻量 polyfill；通用表单控件/弹窗提示使用 Naive UI |
| 前端形态 | 学生端 / 管理台 两个入口 | 学生端尽量轻，管理台功能完整 |

---

## 4. 代码结构

```
tzpython/
├── go.mod                      # go 1.20
├── README.md
├── docs/
│   ├── design.md               # 本文档
│   └── api.md                  # 接口清单（实现时补全）
├── cmd/tzpython/main.go            # 入口：参数解析、初始化、启动
├── embed.go                    # 嵌入 web/dist、migrations、python38.zip
├── internal/
│   ├── config/                 # 程序名、版本、数据目录等配置
│   ├── store/                  # 打开 SQLite、PRAGMA、迁移
│   ├── model/                  # 试卷/题目模型、富文本题干
│   ├── auth/                   # bcrypt、随机令牌、CSRF、UUID
│   ├── pyembed/                # 内嵌 Python 3.8 zip 首次解压
│   ├── judge/                  # 定位 Python、黑名单检查、代码执行（Windows 隐藏窗口）
│   ├── grader/                 # DeepSeek（OpenAI 兼容）AI 阅卷客户端
│   ├── service/
│   │   ├── service.go          # 会话、限速、设置、审计、后台循环
│   │   ├── admin.go            # 管理员初始化、登录、改密、重置
│   │   ├── org_students.go     # 班级/机房、名单导入
│   │   ├── exams.go            # 试卷 CRUD/校验/清洗、开考/结束/延时/超时
│   │   ├── student_exam.go     # 学生登录、草稿、提交
│   │   ├── grading.go          # 客观题判分、人工评分、采纳 AI、总分汇总
│   │   ├── worker.go           # 程序题运行队列（单 worker）
│   │   ├── ai.go               # AI 配置、AI 队列（2 worker）、连接测试
│   │   ├── submissions.go      # 提交列表/详情、上报配置与日志
│   │   ├── report.go           # HTTP 上报（HMAC 签名）、定时/手动推送
│   │   ├── export.go           # CSV / JSON 导出、数据库备份
│   │   ├── uploads.go          # 题干图片上传与读取
│   │   └── info.go             # 服务概览（局域网地址、Python 状态等）
│   └── httpapi/                # 路由、中间件、学生/管理 handler、CSV 解析
├── migrations/                 # 0001_init.sql
├── third_party/
│   └── python-3.8.10-embed-amd64.zip
├── web/
│   ├── package.json
│   ├── vite.config.ts
│   ├── src/shared/             # api 封装、公共样式、CSV 下载
│   ├── src/student/            # 学生端入口与答题页
│   ├── src/admin/              # 管理台（概览/试卷/名单/基础信息/阅卷/AI 与上报/设置）
│   └── dist/                   # 构建产物（student.html / admin.html / assets）
└── build.sh                    # 前端构建 + 交叉编译（Windows exe + 本机测试二进制）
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

- `database/sql` 写连接池 `SetMaxOpenConns(1)`，避免 `SQLITE_BUSY`
- 数据库文件必须在本地 NTFS 磁盘（不支持网络共享盘）
- 迁移：`migrations/*.sql` 内嵌，`schema_migrations` 记录版本，启动时事务内依次执行

### 5.2 表结构

```sql
-- 基础信息：班级 / 机房（管理台可增删改）
CREATE TABLE classes (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL UNIQUE,
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE rooms (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL UNIQUE,
  note       TEXT DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

-- 学生名单（中心/教师导入的快照）
CREATE TABLE students (
  exam_no       TEXT PRIMARY KEY,       -- 准考证号（登录名）
  school        TEXT NOT NULL DEFAULT '', -- 学校
  name          TEXT NOT NULL,
  class_id      TEXT NOT NULL DEFAULT '', -- 关联 classes.id，可空
  room_id       TEXT NOT NULL DEFAULT '', -- 关联 rooms.id，可空
  password_hash TEXT NOT NULL,          -- 保留字段，固定为空（学生登录改为姓名+准考证号）
  status        TEXT NOT NULL DEFAULT 'active',  -- active / disabled
  updated_at    TEXT NOT NULL
);

-- 试卷
CREATE TABLE exams (
  id            TEXT PRIMARY KEY,       -- 试卷/考试 ID
  title         TEXT NOT NULL,
  duration_min  INTEGER NOT NULL DEFAULT 60,
  paper_json    TEXT NOT NULL,          -- 题目数组 JSON，见 5.3
  status        TEXT NOT NULL DEFAULT 'draft', -- draft / ready / running / ended
  start_at      TEXT,                   -- 实际开考时间
  end_at        TEXT,                   -- 实际结束时间
  room_id       TEXT DEFAULT '',
  updated_at    TEXT NOT NULL
);

-- 考试状态/配置（全局）
CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);  -- 如 active_exam_id, multiple_partial, allow_resubmit, ...

-- 学生作答（草稿与最终提交合一，status 区分）
CREATE TABLE submissions (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  exam_id        TEXT NOT NULL,
  exam_no        TEXT NOT NULL,
  answers_json   TEXT NOT NULL DEFAULT '{}', -- 各题作答，见 5.4
  status         TEXT NOT NULL DEFAULT 'draft', -- draft / submitted
  grading_status TEXT NOT NULL DEFAULT 'none',  -- none / grading / pending_grade / graded
  total_score    REAL,
  objective_score REAL,
  program_score  REAL,
  revision       INTEGER NOT NULL DEFAULT 0, -- 提交版本号
  client_uuid    TEXT NOT NULL,          -- 首次提交生成的幂等键
  started_at     TEXT,
  submitted_at   TEXT,
  ip             TEXT,
  ua             TEXT,
  synced         INTEGER NOT NULL DEFAULT 0,
  sync_error     TEXT,
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL,
  UNIQUE(exam_id, exam_no)
);

-- 每题判分记录
CREATE TABLE submission_scores (
  submission_id INTEGER NOT NULL,
  question_id   TEXT NOT NULL,
  qtype         TEXT NOT NULL,           -- single/multiple/judge/blank/program
  max_score     REAL NOT NULL,
  score         REAL,                    -- NULL 表示尚未出分
  status        TEXT NOT NULL,           -- 见 5.5 状态机
  source        TEXT,                    -- objective / run_fail / ai / human
  comment       TEXT DEFAULT '',
  model         TEXT DEFAULT '',         -- AI 模型标识
  run_status    TEXT,                    -- program 题运行结果 success/failed/timeout/error
  updated_at    TEXT NOT NULL,
  PRIMARY KEY (submission_id, question_id)
);

-- 程序题运行结果
CREATE TABLE program_runs (
  submission_id INTEGER NOT NULL,
  question_id   TEXT NOT NULL,
  run_status    TEXT NOT NULL,           -- success / failed / timeout / error
  exit_code     INTEGER,
  stdout        TEXT DEFAULT '',
  stderr        TEXT DEFAULT '',
  duration_ms   INTEGER,
  ran_at        TEXT NOT NULL,
  PRIMARY KEY (submission_id, question_id)
);

-- 会话（同一 kind+subject 只保留一条，登录时覆盖即踢掉旧会话）
CREATE TABLE sessions (
  token      TEXT PRIMARY KEY,           -- 随机 32 字节 hex，存 Cookie
  kind       TEXT NOT NULL,              -- student / admin
  subject    TEXT NOT NULL,              -- exam_no 或 admin
  exam_id    TEXT DEFAULT '',
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(kind, subject)
);

-- 富文本图片（文件本体在数据目录 uploads/ 下）
CREATE TABLE uploads (
  id         TEXT PRIMARY KEY,           -- 随机文件名（不含扩展名）
  filename   TEXT NOT NULL,              -- 原始文件名
  mime       TEXT NOT NULL,              -- image/png, image/jpeg, image/gif, image/webp
  size       INTEGER NOT NULL,
  path       TEXT NOT NULL,              -- uploads/<id>.<ext>
  created_at TEXT NOT NULL
);

-- 登录限速
CREATE TABLE login_attempts (
  key          TEXT PRIMARY KEY,         -- exam_no 或 IP
  fail_count   INTEGER NOT NULL DEFAULT 0,
  window_start TEXT NOT NULL,
  locked_until TEXT
);

-- 管理员（仅本机）
CREATE TABLE admins (
  username      TEXT PRIMARY KEY,
  password_hash TEXT NOT NULL,
  must_change   INTEGER NOT NULL DEFAULT 1
);

-- 上报批次日志
CREATE TABLE report_logs (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  kind       TEXT NOT NULL,              -- submissions / ...
  payload_id TEXT,
  count      INTEGER NOT NULL DEFAULT 0,
  status     TEXT NOT NULL,              -- ok / failed
  error      TEXT DEFAULT '',
  created_at TEXT NOT NULL
);

-- 审计日志
CREATE TABLE audit_logs (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  actor      TEXT NOT NULL,
  action     TEXT NOT NULL,
  detail     TEXT DEFAULT '',
  created_at TEXT NOT NULL
);
```

### 5.3 题目结构（`exams.paper_json`）

```jsonc
{
  "multiple_partial": false,      // 多选：false=全对得分；true=少选得一半、错选 0 分
  "questions": [
    {
      "id": "q1",
      "type": "single",
      "stem": "<p>题干<strong>富文本 HTML</strong>，可内嵌 &lt;img src=\"/files/xxx.png\"&gt;</p>",
      "score": 2,
      "options": [
        {"key": "A", "text": "选项 A"},
        {"key": "B", "text": "选项 B"}
      ],
      "answer": ["A"]
    },
    {
      "id": "q2",
      "type": "multiple",
      "stem": "题干文本",
      "score": 3,
      "options": [ ... ],
      "answer": ["A", "C"]
    },
    {
      "id": "q3",
      "type": "judge",
      "stem": "题干文本",
      "score": 1,
      "answer": true
    },
    {
      "id": "q4",
      "type": "blank",
      "stem": "阅读下面代码，补全空缺处",
      "score": 4,
      "code_template": "result = 1 + 1\nprint({{1}})\nage = {{2}}(\"18\")",
      "blanks": [
        {"accept": ["2", "二"], "ignore_case": true, "trim": true},
        {"accept": ["int"], "ignore_case": true, "trim": true}
      ]
    },
    {
      "id": "q5",
      "type": "program",
      "stem": "题目描述……",
      "score": 20,
      "language": "python",
      "starter_code": "import sys\n",
      "test_cases": [               // 必填：OJ 测试用例（输入 stdin 与期望输出 stdout）
        {"input": "3 4\n", "output": "7"},
        {"input": "10 20\n", "output": "30"}
      ],
      "time_limit_ms": 2000,
      "reference": "参考答案/评分要点（供 AI/人工阅卷参考）"
    }
  ]
}
```

### 5.4 学生作答结构（`submissions.answers_json`）

```json
{
  "q1": {"choice": "A"},
  "q2": {"choices": ["A", "C"]},
  "q3": {"bool": true},
  "q4": {"blanks": ["2", "4"]},
  "q5": {"code": "print(1+1)\n"}
}
```

### 5.5 判分状态机（`submission_scores.status`）

```
客观题（single/multiple/judge/blank）:
  submitted ──▶ auto（直接出分，source=objective）

程序题（program）:
  submitted ──▶ pending_run（进入运行队列）
        │
        ├─ 运行失败/超时/被拦截/环境错误 ──▶ graded（score=0, source=run_fail）──▶ 完成
        │
        └─ 运行成功 ──▶ graded（score=满分, source=run_ok）──▶ 完成
```

规则：
- 运行失败（`graded`，`score=0`，`source=run_fail`）直接 0 分
- 运行成功（`graded`，`score=满分`，`source=run_ok`）直接给满分，不再进入 AI/人工阅卷
- 总分只统计已出最终分的题目（客观题 `auto`、程序题 `graded`）；`pending_run` 的分数不计入 `total_score`，`grading_status` 保持 `grading`
- `grading_status`（整份提交）：`none`（未提交）/ `grading`（有程序题在运行中）/ `pending_grade`（有题目尚未出最终分）/ `graded`（全部出最终分）
- 教师改分任何时候都允许，记录 `source=human`、`status=graded`

---

## 6. 核心流程

### 6.1 首次启动

1. 创建数据目录、初始化日志
2. 打开 SQLite，执行迁移
3. 解压内嵌 Python（若数据目录下不存在或版本标记不符）
4. 若 `admins` 为空，不生成固定/随机初始密码：启动后由前端显示“首次使用｜设置管理员账号”页面（`GET/POST /api/admin/setup`），**仅允许教师机本机请求**（回环地址或本机网卡地址）设置第一个管理员账号和密码并自动登录；局域网其他设备只能看到“请在教师机本机完成初始化”的提示
5. 选择端口、启动 HTTP 服务并自动打开管理台
6. 找回密码（不需要命令行）：管理台登录页“忘记密码？”→ `POST /api/admin/recover`，**仅教师机本机请求**可把 `admin` 重置为教师输入的新密码并自动登录（`admin` 不存在时重建），其他教师账号不受影响；命令行 `--reset-admin` 保留兜底（仅重置 `admin` 为随机密码，写入 `initial_admin_password.txt`，登录后强制改密）
6. 自动打开管理台页面；控制台显示学生访问地址

### 6.2 名单管理

- 管理台导入 CSV：支持按表头映射 `学校,班级,姓名,准考证号,机房`（英文 `school,class_name,name,exam_no,room_id`）；无表头按 `exam_no,name,class_name,room_id,password` 解析（密码列忽略）
  - `school` 保存学生所属学校（上报时随记录上报）
  - `class_name` 按名称匹配 `classes`，不存在则自动创建
  - `room_id` 列可填机房名称或机房 ID，按 `rooms` 匹配，不存在则自动创建
  - 学生登录改为姓名 + 准考证号校验，不再设置/重置学生密码；历史 `password_hash` 已清空
- 支持导入 JSON（字段同上，数组）
- 导入策略：按 `exam_no` upsert；可勾选“清空后导入”
- 管理台“基础信息”页可直接新增/重命名/删除班级与机房（被学生引用时禁止删除），学生列表可逐个编辑学校、姓名、班级、机房、状态
- 教师机完全离线可用；名单来自中心时，由中心导出文件后人工导入
- 教师账号：`admins` 表支持多个教师/管理员账号（初始仅 `admin`）；管理台“系统设置 → 教师账号管理”可批量添加（密码留空自动生成 `TA`+4 位数字，用户名与密码校验均不区分大小写）、重置密码、删除；每个教师账号独立会话，同一账号重复登录踢掉旧会话；`--reset-admin` 仅重置 `admin` 账号，不影响其他教师账号

### 6.3 学生登录

```
POST /api/student/login  {name, exam_no}
```
1. 校验限速（同准考证号/IP 连续失败 5 次锁定 5 分钟）
2. 查 `students`：不存在 / `disabled` / 姓名与准考证号不一致 → 失败
3. （已取消密码校验）
5. 生成随机会话，写 `sessions` + `Set-Cookie: sid=...; HttpOnly; SameSite=Lax; Path=/`
6. 返回当前考试状态

**重复登录**：`sessions` 对 `(kind, subject)` 唯一。新登录成功时在同一事务里替换该准考证号的旧 token，旧会话立即失效；被踢端后续请求返回 401（`code=40101`），前端清本地状态并提示“你的账号已在其他设备登录”。

### 6.4 考试生命周期

```
draft ──(试卷校验通过)──▶ ready ──(教师点“开考”)──▶ running ──(到时/教师点“结束”)──▶ ended
```

- 开考：记录 `start_at`，`end_at = start_at + duration_min`
- 学生端在 `running` 才能进入答题页；倒计时以**教师机时间**为准
- 到 `end_at` 后服务端拒绝提交（可配置 30 秒宽限，用于自动提交网络延迟）
- 前端到点自动提交当前草稿
- 结束后：未提交的草稿可按配置自动转为已提交（默认开启，避免学生忘点提交）

### 6.5 作答与草稿

- 学生端选择题/代码填空题改动后 **防抖 1–2 秒** 自动保存草稿：`PUT /api/student/answers`
- 程序题代码编辑框同样自动保存草稿
- 刷新页面/换设备重新登录：服务端恢复草稿作答
- 最终提交：`POST /api/student/submit` → `status=submitted`，客观题立即判分，程序题入运行队列
- **唯一提交（只能提交一次）**：每人每场只有一条记录（`UNIQUE(exam_id, exam_no)`）。学生点击“提交试卷”后前端先弹出二次确认框；提交成功后 `status=submitted`，服务端拒绝后续的 `PUT /answers` 与 `POST /submit`（返回“试卷已提交，不能修改答案 / 不能重复提交”），前端锁定作答区并隐藏提交按钮
  - 客观题立即判分，程序题入运行队列
  - 到点自动提交当前草稿（仅针对尚未提交的草稿，不覆盖已提交记录）

### 6.6 程序题执行（`internal/judge`）

- Python 来源优先级：
  1. 配置项 `python_path`
  2. 数据目录下的 `python38\python.exe`（内嵌解压）
  3. 系统 PATH 中的 `python`
- 执行流程：
  1. 从 `submissions.answers_json` 取代码，按题目的 `test_cases` 逐个用例、用 `time_limit_ms` 运行
  2. 创建临时目录 `%TEMP%\tzpython-run-<id>`，写入 `main.py`
  3. `exec.CommandContext(ctx, python, "main.py")`，`cmd.Dir` 为临时目录，stdin = 用例 `input`，环境变量精简
  4. 超时（默认 2000ms，最大 10000ms）→ `run_status=timeout`
  5. 进程退出码 0 且 stdout 与用例 `output` 一致（忽略行尾空格与末尾空行）→ 该用例通过；否则失败
  6. 按通过用例比例给分，全部通过为满分；记录首个失败用例输出，写入 `program_runs` 并更新 `submission_scores`
- 运行前静态检查（基础黑名单）：拒绝包含 `os.system`、`subprocess`、`socket`、`shutil.rmtree`、`ctypes`、`winreg` 等明显危险调用；拒绝后记为 `run_status=error`，0 分
- 队列：单 worker 串行执行（避免考试期间多题同时跑抢占 CPU），队列长度和并发数可配置；服务器关闭时等待当前任务结束
- 成绩不实时反馈给学生

### 6.7 阅卷

- 管理台阅卷页：
  - 筛选：考试 / 全部、待阅卷（含 AI 调用中）、已完成、未提交 / 关键词搜索；列表每 5 秒自动刷新
  - 展示学生答案、代码、`stdout`、`stderr`、退出码、耗时、运行状态、参考答案
  - 程序题输入分数 + 评语；点击“采纳 AI 建议”直接写入 AI 分数；详情打开时每 2 秒轮询运行/AI 状态
  - 按题批阅（所有学生的同一题）列为后续扩展
- AI 阅卷（教师机直连 DeepSeek，可选配置）：
  - 管理台“AI 阅卷”设置页：`ai.enabled`、`ai.api_key`（教师自行填写 DeepSeek Key）、`ai.base_url`（默认 `https://api.deepseek.com`，可改为代理/兼容网关）、`ai.model`（默认 `deepseek-chat`）、`ai.timeout_ms`（默认 30000）、`ai.max_concurrency`（默认 2）、`ai_auto_apply`（默认 false，AI 分数需教师确认）
  - 运行成功的程序题进入 `pending_grade` 后，若开启 AI，则入 AI 队列，由 `internal/grader` 直接请求 DeepSeek（OpenAI 兼容 `/chat/completions`，`response_format: {"type":"json_object"}`），请求/响应细节见 8.4
  - 解析返回 JSON `{score, comment}`，`score` clamp 到 `[0, max_score]`，写入 `submission_scores`：`status=ai_suggested`、`source=ai`、`model` 记录模型名；`ai.auto_apply=false` 时该分数不计入总分，`grading_status` 保持 `pending_grade`，等教师确认后生效
  - 未填 Key、网络不可达、401/限流/超时、返回无法解析 → 保持 `pending_grade` 转人工，不影响考试，管理台显示失败原因
  - 管理台提供“保存并测试连接”按钮，可验证 Key 与网络
  - API Key 仅保存在本地数据库（界面只显示掩码），不写日志、不随导出/上报外泄

---

## 7. HTTP 接口概览

统一 JSON 响应：`{"code":0,"message":"ok","data":{...}}`，错误时 `code != 0` + 中文 `message`。

### 7.1 学生端

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/student/login` | 登录（同账号再次登录会踢掉旧会话，旧会话请求返回 401/40101） |
| POST | `/api/student/logout` | 退出 |
| GET | `/api/student/exam` | 获取考试状态、剩余时间、题目（开考后才返回题目正文与本人草稿） |
| PUT | `/api/student/answers` | 保存草稿（整卷覆盖，保留试卷中存在的题号） |
| POST | `/api/student/submit` | 最终提交（仅允许一次）；请求体 `answers` 省略时使用已保存草稿 |
| GET | `/api/student/status` | 查询考试状态与提交状态（是否已提交、版本号） |

### 7.2 管理端（需管理员会话 + CSRF Token）

所有管理端写请求需带 `X-CSRF-Token` 请求头；`--reset-admin` 重置的密码登录后必须先修改密码（否则返回 403 / 40901）。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/admin/setup` | 公开：返回 `{needs_setup, local, default_username}` |
| POST | `/api/admin/setup` | 公开但**仅限本机**：首次初始化管理员 `{username, password}`（仅在无任何管理员时允许），成功后直接下发会话 Cookie |
| POST | `/api/admin/recover` | 公开但**仅限本机**：忘记密码时把 `admin` 重置为 `{password}` 并自动登录（不影响其他教师账号） |
| POST | `/api/admin/login` / `logout` | 管理员登录 / 退出 |
| GET | `/api/admin/me` | 当前管理员信息（含 CSRF Token、程序名） |
| POST | `/api/admin/password` | 修改密码 |
| GET/POST | `/api/admin/admins` | 教师账号列表 / 批量创建（`accounts:[{username,password}]`） |
| DELETE | `/api/admin/admins/{username}` | 删除教师账号（不能删自己或最后一个管理员） |
| POST | `/api/admin/admins/reset-password` | 重置教师账号密码 |
| GET | `/api/admin/info` | 服务概览（访问地址、Python 状态、待阅卷数、当前考试） |
| GET/POST | `/api/admin/settings` | 读取 / 保存本机学校、本机房、Python 路径（`room_id` 为空时可传 `room_name` 自动查找/创建机房） |
| GET | `/api/admin/machine/options` | 本机可选学校机房（学生名单 + 机房字典）及当前设置 |
| POST | `/api/admin/settings/backup` | 立即备份数据库（`VACUUM INTO`） |
| GET/POST | `/api/admin/classes` | 班级列表 / 新增班级 |
| PUT/DELETE | `/api/admin/classes/{id}` | 重命名 / 删除班级（有学生引用时拒绝） |
| GET/POST | `/api/admin/rooms` | 机房列表 / 新增机房 |
| PUT/DELETE | `/api/admin/rooms/{id}` | 重命名 / 删除机房（有学生引用时拒绝） |
| GET | `/api/admin/students` | 名单查询（`q`、`class_id`、`room_id` 过滤） |
| POST | `/api/admin/students` | 单个新增/修改学生 |
| DELETE | `/api/admin/students/{examNo}` | 删除学生 |
| POST | `/api/admin/students/import` | CSV/JSON 导入名单（multipart：`file`，`kind=student|teacher`，`replace=1` 先清空；教师名单未填班级归入「教师」；本机已设置学校时只导入本校行） |
| GET | `/api/admin/students/center?kind=student|teacher` | 从数据中心拉取名单库列表（`GET {中心}/api/rosters?school=<本机学校>[&kind=...]`；本机学校未设置时报错） |
| POST | `/api/admin/students/import-center` | 从数据中心下载指定学生/教师名单并导入（`{id, kind?, replace?}`；非本机学校的行跳过） |
| GET | `/api/admin/students/center/candidates` | 从数据中心拉取本校学生/教师名单并解析为班级、学生、任课老师候选 |
| POST | `/api/admin/students/center/confirm` | 把勾选的学生（可排除请假学生）与任课老师确认为本机房本场考试考生（`{students, teachers, replace?}`） |
| POST | `/api/admin/uploads` | 上传题干图片（multipart，≤5 MB，png/jpg/gif/webp），返回 `/files/<32hex>.<ext>` |
| GET | `/api/admin/exams` | 试卷/考试列表 |
| POST | `/api/admin/exams` | 新建或保存试卷（仅 draft/ready 可编辑） |
| POST | `/api/admin/exams/import` | 导入试卷文件（multipart：`.json` 或 `.zip`，zip 含 1 个 JSON 与图片；≤60 MB） |
| GET | `/api/admin/exams/center` | 从数据中心拉取试卷库列表（`GET {中心}/api/papers`） |
| POST | `/api/admin/exams/import-center` | 从数据中心下载指定试卷并导入（`{id}`） |
| GET/DELETE | `/api/admin/exams/{id}` | 详情 / 删除（已有提交时拒绝） |
| POST | `/api/admin/exams/{id}/start` | 开考（同一时间只允许一场进行中） |
| POST | `/api/admin/exams/{id}/end` | 结束考试（自动提交未交卷但有草稿的学生） |
| POST | `/api/admin/exams/{id}/extend` | 延时（追加分钟数） |
| GET | `/api/admin/submissions` | 提交列表（`exam_id`、`status=pending/graded/unsubmitted`、`q`） |
| GET | `/api/admin/submissions/{id}` | 提交详情（答案、运行结果、得分、AI 信息） |
| POST | `/api/admin/submissions/{id}/grade` | 人工评分（单题：`question_id`、`score`、`comment`） |
| POST | `/api/admin/submissions/{id}/adopt-ai` | 采纳 AI 建议（`question_id`） |
| GET | `/api/admin/export/submissions.csv` / `.json` | 导出提交 CSV（带 BOM）/ JSON（`exam_id` 可选） |
| GET | `/api/admin/data/export` | 下载整机数据迁移包 ZIP（全部业务数据 + 题干图片 + 学校机房/AI/上报配置） |
| POST | `/api/admin/data/import` | 导入整机数据迁移包覆盖本机业务数据（保留管理员账号与 Python 路径；导入后重新入队待运行题目） |
| GET/POST | `/api/admin/ai/config` | 读取（Key 掩码）/ 保存 DeepSeek AI 配置（`clear_key` 可清除 Key） |
| POST | `/api/admin/ai/test` | 测试 DeepSeek Key 连通性（`GET /models`） |
| POST | `/api/admin/clear-data` | 危险操作：删除所有班级/机房/学生/试卷/提交/成绩/上传图片/上报日志（需 `confirm=DELETE_ALL`），保留管理员账号与配置 |
| POST | `/api/admin/clear-students` | 危险操作：清空学生名单、班级、机房、学生会话（需 `confirm=CLEAR_STUDENTS`），保留试卷、提交成绩、上传图片、上报日志、管理员与配置 |
| GET/POST | `/api/admin/report/config` | 读取 / 保存上报配置（`enabled`、`url`、`token`、`mode`、`room_id`、`school`、`room_name`、`teacher_name`；无 `token` 时后三项必填，未填时自动从本机学校/学生名单/本机房设置/当前登录账号带出） |
| GET | `/api/admin/report/directory` | 联网时拉取数据中心公开学校机房目录（`GET {中心}/api/directory`），供首次登录选择本机学校机房；失败返回 400，前端降级为本地数据 + 手动输入 |
| POST | `/api/admin/report/push` | 手动触发上报 |
| GET | `/api/admin/report/logs` | 最近 50 条上报日志 |

### 7.3 中间件

- 日志、panic 恢复、请求体大小限制（JSON 10 MB，图片 5 MB，导入文件 10 MB）
- 会话校验；管理接口校验 CSRF（`X-CSRF-Token` + Cookie 双提交）
- `Origin`/`Host` 校验，防跨站与 DNS rebinding
- 登录接口限速

---

## 8. 对外对接契约（本程序 ↔ 外部中心）

本程序只负责两端：**名单导入** 和 **数据上报**；中心程序由外部实现。

### 8.1 名单导入（文件）

CSV 表头（UTF-8，可带 BOM）：

```csv
exam_no,name,class_name,room_id,password
20260001,张三,一班,room-01,
20260002,李四,一班,room-01,Ab12cd34
```

JSON 为同名字段对象数组。

### 8.2 HTTP 上报（可选，配置后启用）

```
POST {report.url}
Authorization: Bearer <report.token>   （仅令牌方式需要）
X-Room-Id: <room_id>
Content-Type: application/json

{
  "room_id": "room-01",
  "school": "台州市第一职业技术学校",
  "room_name": "1号机房",
  "teacher_name": "张老师",
  "exam_id": "2026-final-01",
  "batch_id": "uuid",
  "records": [
    {
      "client_uuid": "首次提交生成的 UUID（幂等键）",
      "revision": 1,
      "exam_no": "20260001",
      "name": "张三",
      "room_id": "room-01",
      "exam_id": "2026-final-01",
      "submitted_at": "2026-12-30T09:45:03+08:00",
      "updated_at": "2026-12-30T09:52:10+08:00",
      "ip": "192.168.1.23",
      "ua": "Chrome/109...",
      "answers": { "...": "见 5.4" },
      "scores": [
        {"question_id":"q1","qtype":"single","max_score":2,"score":2,"source":"objective"},
        {"question_id":"q5","qtype":"program","max_score":20,"score":16,"source":"ai",
         "run_status":"success","stdout":"...","stderr":""}
      ],
      "total_score": 18
    }
  ]
}
```

约定：
- 返回 2xx 视为整批成功，本程序把对应提交标记 `synced=1`
- 失败保留 `synced=0`，按指数退避重试（1m/5m/15m/30m，最多可配置）
- 同一版本重试时 `client_uuid`、`revision` 不变，中心可按 `client_uuid` 或 `(room_id, exam_id, exam_no)` 去重
- **唯一提交语义**：每人每场只对应中心的一条记录，中心以 `(room_id, exam_id, exam_no)` 为键 **upsert**（按 `revision`/`updated_at` 幂等去重）
- 免上报码：`report.token` 留空时以批次中的 `school` + `room_name` 识别机房、`teacher_name` 记录上报教师，中心首次见到该学校机房时自动登记；三项均不能为空
- 可选签名：`X-Signature: hex(HMAC-SHA256(token, rawBody))`（仅令牌方式；`tzpythoncenter` 无令牌时不再强制要求 `report.token`）
- 上报时机：固定为**考试结束且阅卷完成**后上报（`mode=after_grading`）

### 8.3 文件导出（摆渡/兜底）

- 管理台可导出 `submissions-<room>-<exam>.json`（内容同 8.2 的 `records` 数组）和 CSV
- 用于完全隔离机房通过 U 盘/共享目录交给中心

### 8.4 AI 阅卷（教师机直连 DeepSeek，不走外部中心）

教师在管理台“AI 阅卷”设置中填写自己的 DeepSeek API Key 后生效；教师机直接访问 `ai.base_url`（默认 `https://api.deepseek.com`），要求教师机能访问外网（或配置可访问的代理/兼容网关 base_url）。

请求（OpenAI 兼容 Chat Completions）：

```
POST {ai.base_url}/chat/completions
Authorization: Bearer <教师填写的 DeepSeek API Key>
Content-Type: application/json

{
  "model": "deepseek-chat",
  "messages": [
    {
      "role": "system",
      "content": "你是阅卷老师，请根据题目要求与评分要点为学生 Python 代码打分。只输出 JSON：{\"score\": 数字, \"comment\": \"简短评语\"}。score 范围 0 到题目满分。"
    },
    {
      "role": "user",
      "content": "【题目】(题干纯文本)\n【满分】20\n【评分要点/参考答案】...\n【程序输入 stdin】...\n【学生代码】\n```python\n...\n```\n【运行输出 stdout】\n...\n【运行错误 stderr】\n..."
    }
  ],
  "response_format": {"type": "json_object"},
  "temperature": 0.2
}
```

- 题干以纯文本形式送入（服务端剥离 HTML 标签）；图片题在提示词中注明“[题干含图片，仅文本参与评分]”，并在管理台提示教师 AI 可能无法识别图片内容
- 解析 `choices[0].message.content` 为 JSON，取 `score`（clamp 到 `[0, max_score]`）、`comment`；解析失败按调用失败处理
- 失败（未配置 Key / 401 / 429 / 超时 / 网络错误 / 返回非法 JSON）→ 该题保持 `pending_grade` 转人工，记录失败原因供管理台查看
- 并发控制：`ai.max_concurrency` 限制同时请求数；同一题的重复重试有上限（默认 2 次）

---

## 9. 安全设计

- 教师机仅监听机房内网；管理台接口需要管理员登录；首次初始化管理员账号仅允许本机回环/本机网卡地址请求，防止局域网内他人抢先设置；`--reset-admin` 重置后的初始密码强制修改
- 学生登录采用姓名 + 准考证号校验，不保存/校验密码哈希；历史哈希已清空
- 会话 Cookie：`HttpOnly`、`SameSite=Lax`、`Path=/`；随机 256-bit token 存 SQLite，可服务端吊销；过期自动清理
- 登录失败限速：按准考证号+IP，5 次/5 分钟锁定
- 管理接口 CSRF 双提交；所有写操作校验 `Origin`
- 代码执行：超时 + stdin 固定 + stdout/stderr 截断 + 临时目录隔离 + 危险 API 黑名单扫描；老师机本身为可信环境
- 上传/导入大小限制；富文本题干入库前做白名单清洗（仅保留排版标签、`img[src^="/files/"]`、链接等，剥离 script/style/事件属性/外链图片）；`/files/*` 只按 `uploads` 表记录返回，禁止路径穿越
- DeepSeek API Key 仅存本地数据库，接口返回掩码，不写日志，不进入导出/上报数据
- 审计日志：登录、开考/结束/延时、导入名单、改密、重置密码、改分、AI 配置修改、上报

---

## 10. 兼容性说明（Win10 为主 + 兼容 Win7，Chrome 91 起步）

目标：**一份 exe 同时覆盖 Win10 和 Win7**，不区分版本构建。Win10 是主流环境，Win7 是存量机房兜底，因此所有选型都按 Win7 的能力下限来定。

### 10.1 Windows 10 / Windows 7

- 必须用 **Go 1.20.14** 编译（Win10 上跑 Go 1.20 产物没有问题，Win7 只有 1.20 及以前支持）；依赖库锁定 `go 1.20` 版本
- 纯 Go 无 CGO：不需要 VC++ 运行库、不需要安装 Python
- 内嵌 Python 3.8.10 embeddable（Win7 最后支持的大版本），首次启动解压到数据目录
- 防火墙：首次运行允许入站，或在部署文档给出 `netsh advfirewall` 放行命令
- 日志与数据库放 `%LOCALAPPDATA%\tzpython\`，避免 Program Files 权限问题
- 不使用需要较新 Windows API 的特性；不做 Windows 服务（直接运行 exe，窗口最小化即可）

### 10.2 Chrome 91 前端

- Vite 构建目标显式设为 `chrome91`（最低基线；Win10 上的 Chrome 91+ / Edge 均为其超集，无需另做构建）
- 入口文件最先加载 `src/shared/polyfills.ts`，补齐 TipTap 等依赖使用的 `Object.hasOwn`、`Array.prototype.findLast/findLastIndex/at`、`String.prototype.at`、`toSorted/toReversed/toSpliced/with`、`structuredClone`（Chrome 91 缺失），避免旧版 Chrome 点击富文本编辑器时报错
- 可用：ES2020、fetch、AbortController、EventSource、CSS Grid/Flex/变量（`structuredClone`、`crypto.randomUUID` 等由 polyfill 或降级处理兜底）
- 禁用：CSS nesting、`color-mix()`、View Transitions、popover API、subgrid、`Promise.withResolvers` 等 Chrome 91 不支持且未兜底的特性
- 程序题编辑器：CodeMirror 6（Python 语法高亮、Tab 缩进、暗色主题；不引 Monaco，兼顾功能与老机器性能）
- 富文本题干：管理台使用 TipTap（Vue 3 + ProseMirror，加粗/斜体/下划线/标题/段落/列表/撤销重做/插图），不引 CDN；学生端用 `v-html` 渲染服务端清洗后的 HTML；图片走本机 `/files/*`
- 学生端与管理台均为 Vue 3 + Vite；通用控件（输入框、下拉、单选/复选、上传、弹窗、消息提示）使用 Naive UI，布局与页面样式保持轻量；TipTap 与 CodeMirror 编辑器组件按需异步加载，不进入首屏包

---

## 11. 构建与部署

```bash
# 1. 准备内嵌 Python（一次性）
curl -o third_party/python-3.8.10-embed-amd64.zip \
  https://www.python.org/ftp/python/3.8.10/python-3.8.10-embed-amd64.zip

# 2. 前端构建（需要 Node 18+，仅构建期使用）
cd web && npm ci && npm run build && cd ..

# 3. 交叉编译教师机 exe（Go 1.20.14；托盘版无控制台窗口）
GOTOOLCHAIN=go1.20.14 GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/tzpython.exe ./cmd/tzpython

# 可选：控制台调试版
GOTOOLCHAIN=go1.20.14 GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -ldflags "-s -w" -o dist/tzpython-console.exe ./cmd/tzpython
```

- 产物：`dist/tzpython.exe` 及 `dist/台州市中职Python技能测试程序.exe`（约 19 MB，内嵌前端 + Python zip）
- 部署：拷贝到教师机任意目录双击运行；数据自动写到 `%LOCALAPPDATA%\tzpython\`
- 备份：管理台一键 `VACUUM INTO` 到指定路径
- 升级：替换 exe 即可，数据库迁移在启动时自动执行

---

## 12. 里程碑

| 阶段 | 内容 | 验收 |
|---|---|---|
| M1 骨架 | 配置、SQLite、迁移、静态资源嵌入、启动/端口/自动打开浏览器 | exe 在 Win7/Win10 可启动，打开管理台 |
| M2 名单与登录 | 导入 CSV/JSON、管理员登录、学生登录（姓名+准考证号）/会话/限速 | 学生登录成功 |
| M3 试卷与考试 | 试卷 CRUD（富文本题干 + 图片上传）、开考/结束/延时、学生答题页、草稿自动保存、倒计时、唯一提交（二次确认）、客观题判分 | 完整走通一场考试并导出 CSV |
| M4 程序题 | 内嵌 Python 解压、代码编辑器、异步运行队列、运行失败 0 分、人工阅卷 | 程序题跑通运行+人工评分 |
| M5 DeepSeek 与上报 | 教师机直连 DeepSeek AI 阅卷（Key 配置/测试/确认采纳/失败转人工）、HTTP 推送队列、重试、导出 JSON/CSV | 填 Key 后 AI 返回分数可采纳；外部 mock 服务收到数据 |
| M6 完善 | 阅卷页体验、导出、日志、备份、README 部署手册、Win7 实机验证 | Win7 实机完成一场模拟考试 |

> 进度：M1–M5 已实现，本机 Linux 端到端测试通过；Win7 实机验证待在真实 Windows 环境完成。

# 台州市中职Python技能测试程序

单文件 Go + SQLite 的机房考试服务端（教师机端），学生在自己机器的浏览器里访问，无需安装任何客户端。Windows 下双击运行无命令行黑框，常驻系统托盘后台运行。

- 完整设计文档：[docs/design.md](docs/design.md)
- 接口与上报契约：[docs/api.md](docs/api.md)
- 目标运行环境：主要 Windows 10 x64，兼容 Windows 7 SP1 x64（同一份 exe）
- 学生机浏览器最低 Chrome 91（Win10 上的新版 Chrome / Edge 同样兼容）
- 构建工具链：Go 1.20.14（最后一个支持 Win7 的 Go 版本），`CGO_ENABLED=0`

## 功能概览

- 教师机单 exe：内嵌 Web 服务、SQLite、前端页面、Python 3.8.10 运行环境（首次启动解压到数据目录）；Windows 托盘后台运行，右键托盘图标可“打开管理台 / 退出”
- 题型：单选、多选、判断、代码填空、程序题（仅 Python）
- 程序题：先运行判成功/失败（失败 0 分），成功后进入 AI（DeepSeek，教师机直连、教师自填 API Key）/人工阅卷
- 题目富文本（含图片上传），服务端白名单清洗
- 学生：选择姓名 + 输入准考证号登录；同时只允许一个会话（重复登录踢掉旧会话）；草稿自动保存；提交前需学生二次确认；每人每场只能提交一次，提交后答案锁定不可修改
- 管理台：机房/班级维护、名单导入（CSV/JSON，自动建班级/机房）、从数据中心拉取名单（按本机学校只拉取本校名单：先多选班级，再勾选本机房参加考试的学生并取消请假学生，选择本机房参加考试的任课老师，确认后作为本场考试考生归入本机房；无外网时可直接上传本地名单，教师名单未填班级归入「教师」）、从数据中心拉取试卷（试卷由数据中心统一创建维护）、开考/结束/延时、提交与阅卷、CSV/JSON 导出、上报配置与手动推送、数据库备份、教师账号批量添加/重置密码/删除（每个教师账号独立会话）
- 换机阅卷：支持在“系统设置 → 数据迁移”导出全部数据（ZIP，含学生/试卷/提交/图片以及 AI 与上报配置），到另一台电脑安装程序后导入继续阅卷，阅卷完成后再上报数据中心
- 上报外部中心：HTTP POST JSON + HMAC 签名，或导出文件摆渡；中心程序另行实现

## 测试数据

`examples/` 目录提供一套可直接导入的测试数据（说明见 [examples/README.md](examples/README.md)）：

- `examples/test-paper-images.zip`：带图 24 题 100 分模拟卷（单选 10 + 多选 4 + 判断 4 + 代码填空 3 + 程序题 3），压缩包内含 `paper.json` 与 7 张题干图片（流程图、代码截图、输入输出对应关系表），在“试卷与考试 → 导入试卷”导入
- `examples/test-paper-no-images.zip`：无图 37 题 100 分模拟卷（单选 15 + 多选 5 + 判断 10 + 代码填空 4 + 程序题 3），压缩包内仅含 `paper.json`，同样在“试卷与考试 → 导入试卷”导入
- `examples/学生名单/<学校>-学生名单.xlsx`：14 所学校各自的学生名单共 14 个文件（每校 6 个班、每班 40~50 人，共 3790 名学生），含学校/班级/姓名/准考证号
- `examples/台州市中等职业学校Python程序设计基础调研考-教师名单.xlsx`：28 名教师测试数据，覆盖全部 14 所学校（含学校/姓名）
- `examples/台州市中等职业学校Python程序设计基础调研考-考试安排(1).xlsx`：97 个机房考试安排测试数据，覆盖全部 14 所学校（每校 6~8 个机房，含学校/机房名称/考试时间/监考教师/教师机操作系统版本/学生机浏览器版本）
- `examples/schools.md`：台州市 14 所中职学校名单
- 名单与考试安排统一使用 Excel 模板维护；当前教师机名单导入仍解析 CSV/JSON，Excel 需另存为 CSV 后导入

## 快速开始

1. 将 `dist/台州市中职Python技能测试程序.exe`（与 `dist/tzpython.exe` 相同）拷贝到教师机任意目录，双击运行。程序没有命令行黑框，任务栏右下角出现托盘图标；再次双击 exe 会直接打开已运行程序的管理台，不会重复启动。
2. 首次启动会自动打开管理台 `http://127.0.0.1:8080/admin`，页面显示“首次使用｜设置管理员账号”：设置用户名（默认 `admin`）和密码（至少 6 位，不区分大小写），完成后自动进入管理台。该初始化只能在教师机本机完成，局域网内其他设备无法抢先设置。
   - 首次进入管理台会弹出“设置本机学校与机房”：检测到联网时自动拉取数据中心已登记的学校机房，同时列出本机已有数据，也可直接手动输入；离线时仅显示本地数据 + 手动输入。设置可在“系统设置”中修改。
   - 托盘图标右键菜单：“打开管理台”“退出”；点“退出”会停止服务并结束程序（关闭浏览器不影响后台服务）。日志在数据目录 `logs\app.log`。
3. 之后打开管理台用刚设置的账号登录；其他教师账号由管理员在“系统设置 → 教师账号管理”中添加。
4. 忘记管理员密码：在教师机本机打开管理台，点击登录页的“忘记密码？”，直接设置新密码并登录（仅教师机本机可操作）；命令行 `tzpython.exe --reset-admin` 仍保留作为兜底。
4. 在“基础信息”维护机房/班级，在“学生名单”导入名单，在“试卷与考试”从数据中心拉取试卷并开考。
5. 学生机浏览器访问控制台打印的 `http://教师机IP:8080`，选择姓名并输入准考证号登录答题。

常用参数：

```
tzpython.exe --data-dir D:\examdata   # 指定数据目录（默认 %LOCALAPPDATA%\tzpython）
tzpython.exe --port 8080              # 监听端口（被占用时自动顺延查找）
tzpython.exe --no-browser             # 启动后不自动打开浏览器
tzpython.exe --reset-admin            # 重置 admin 密码并退出（生成 TA+4位数字新密码，弹窗提示并写入 initial_admin_password.txt，登录后需改密；其他教师账号不受影响）
tzpython.exe --version

# 如需在命令行查看日志/调参，可使用控制台调试版 tzpython-console.exe（参数相同，同样带托盘图标）
```

## 构建

```bash
# 依赖：Bun（仅构建前端）、Go（支持 GOTOOLCHAIN 自动下载 go1.20.14）
./build.sh
```

产物：

- `dist/tzpython.exe` 与 `dist/台州市中职Python技能测试程序.exe`：Windows amd64 托盘版（无控制台窗口），单文件约 21 MB
- `dist/tzpython-console.exe`：Windows amd64 控制台调试版（保留命令行输出），约 21 MB
- `dist/tzpython-local`：当前平台二进制，用于本机测试

## 目录结构

```
cmd/tzpython/            程序入口（platform_windows.go 托盘实现与隐藏窗口、单实例，tray.ico 托盘图标）
embed.go             内嵌前端构建产物、数据库迁移、Python 3.8 zip
internal/            配置、存储、题型模型、认证、判题、AI 客户端、业务服务、HTTP 接口
migrations/          SQLite 表结构
third_party/         python-3.8.10-embed-amd64.zip
web/                 Vue 3 + Vite + Naive UI 前端（src/student、src/admin、src/shared）
docs/                design.md、api.md
build.sh             一键构建脚本
```

## 兼容性说明

- Go 1.20.14 + `CGO_ENABLED=0`，纯 Go SQLite（modernc.org/sqlite），不依赖 VC++ 运行库
- 前端构建目标为 `chrome91`，并内置少量 polyfill（`Object.hasOwn`、`Array.prototype.findLast/at` 等，供 TipTap 富文本编辑器使用）；Win7 上 Chrome 91 及以上均可使用
- Win7 实机验证需在真实 Windows 环境完成；本机开发环境为 Linux，已通过完整的接口端到端测试

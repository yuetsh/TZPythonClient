package service

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 整机数据迁移包格式：一个 ZIP，内含 data.json（各业务表 + 少量本机设置）和 uploads/ 图片文件。
// 用于“机房考试结束后来不及阅卷 → 导出全部数据 → 另一台电脑安装程序并导入 → 阅卷后上报数据中心”。
const (
	transferFormat        = "tzpython-data"
	transferFormatVersion = 1
	transferDataFile      = "data.json"
)

// 导出/导入的表，顺序即插入顺序（删除时按相反顺序）。
var transferTableOrder = []string{
	"classes",
	"rooms",
	"students",
	"exams",
	"exam_sessions",
	"exam_session_students",
	"submissions",
	"submission_scores",
	"program_runs",
	"uploads",
	"report_logs",
	"audit_logs",
}

// 迁移的设置项：学校机房身份 + AI 配置（含 Key）+ 上报配置（含地址/令牌）。
// 不迁移 python_path（与具体电脑相关）、管理员账号与登录会话。
var transferSettingKeys = []string{settingSchool, settingRoomID, settingAI, settingReport}

type transferTable struct {
	Columns []string            `json:"columns"`
	Rows    [][]json.RawMessage `json:"rows"`
}

type transferPackage struct {
	Format        string                   `json:"format"`
	FormatVersion int                      `json:"format_version"`
	AppVersion    string                   `json:"app_version"`
	ExportedAt    string                   `json:"exported_at"`
	Settings      map[string]string        `json:"settings"`
	Tables        map[string]transferTable `json:"tables"`
}

// TransferImportResult 导入结果摘要。
type TransferImportResult struct {
	AppVersion  string `json:"app_version"`
	ExportedAt  string `json:"exported_at"`
	Classes     int    `json:"classes"`
	Rooms       int    `json:"rooms"`
	Students    int    `json:"students"`
	Exams       int    `json:"exams"`
	Sessions    int    `json:"sessions"`
	Submissions int    `json:"submissions"`
	Scores      int    `json:"scores"`
	Runs        int    `json:"runs"`
	Uploads     int    `json:"uploads"`
	ReportLogs  int    `json:"report_logs"`
	Settings    int    `json:"settings"`
}

func dbCellToJSON(v any) any {
	switch x := v.(type) {
	case []byte:
		return string(x)
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	default:
		return x
	}
}

func decodeJSONCell(raw json.RawMessage) (any, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil, nil
	}
	switch s[0] {
	case '"':
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return v, nil
	case 't', 'f':
		var v bool
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		if v {
			return int64(1), nil
		}
		return int64(0), nil
	case '{', '[':
		return nil, errors.New("字段值类型不支持")
	}
	if strings.ContainsAny(s, ".eE") {
		var f float64
		if err := json.Unmarshal(raw, &f); err != nil {
			return nil, err
		}
		return f, nil
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return nil, err
	}
	return n, nil
}

func dumpTransferTable(tx *sql.Tx, table string) (transferTable, error) {
	rows, err := tx.Query(`SELECT * FROM ` + table)
	if err != nil {
		return transferTable{}, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return transferTable{}, err
	}
	tt := transferTable{Columns: cols, Rows: [][]json.RawMessage{}}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return transferTable{}, err
		}
		row := make([]json.RawMessage, len(cols))
		for i, v := range vals {
			b, err := json.Marshal(dbCellToJSON(v))
			if err != nil {
				return transferTable{}, err
			}
			row[i] = json.RawMessage(b)
		}
		tt.Rows = append(tt.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return transferTable{}, err
	}
	return tt, nil
}

// ExportAllData 打包导出全部业务数据、题干图片与关键配置，返回 ZIP 内容与建议文件名。
func (s *Service) ExportAllData() ([]byte, string, error) {
	// 只读事务保证各表导出处于同一快照；SQLite 单连接下同时阻塞写入。
	tx, err := s.db.Begin()
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()

	pkg := transferPackage{
		Format:        transferFormat,
		FormatVersion: transferFormatVersion,
		AppVersion:    s.version,
		ExportedAt:    nowStr(),
		Settings:      map[string]string{},
		Tables:        map[string]transferTable{},
	}
	for _, t := range transferTableOrder {
		tt, err := dumpTransferTable(tx, t)
		if err != nil {
			return nil, "", fmt.Errorf("读取 %s 失败: %w", t, err)
		}
		pkg.Tables[t] = tt
	}
	for _, key := range transferSettingKeys {
		var v string
		if err := tx.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v); err == nil {
			pkg.Settings[key] = v
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, "", err
		}
	}

	// 仅打包磁盘上确实存在的图片；同步剔除缺失文件的 uploads 记录，保证包内自洽。
	uploadFiles := map[string][]byte{}
	if ut, ok := pkg.Tables["uploads"]; ok {
		pathIdx := -1
		for i, c := range ut.Columns {
			if c == "path" {
				pathIdx = i
				break
			}
		}
		if pathIdx >= 0 {
			kept := make([][]json.RawMessage, 0, len(ut.Rows))
			for _, row := range ut.Rows {
				var rel string
				if err := json.Unmarshal(row[pathIdx], &rel); err != nil {
					continue
				}
				rel = strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "/")
				if !strings.HasPrefix(rel, "uploads/") {
					continue
				}
				name := strings.TrimPrefix(rel, "uploads/")
				if !uploadNameRe.MatchString(name) {
					continue
				}
				data, rerr := os.ReadFile(filepath.Join(s.dataDir, "uploads", name))
				if rerr != nil {
					if os.IsNotExist(rerr) {
						continue
					}
					return nil, "", rerr
				}
				uploadFiles[name] = data
				kept = append(kept, row)
			}
			ut.Rows = kept
			pkg.Tables["uploads"] = ut
		}
	}

	jsonBytes, err := json.MarshalIndent(pkg, "", "  ")
	if err != nil {
		return nil, "", err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fw, err := zw.Create(transferDataFile)
	if err != nil {
		return nil, "", err
	}
	if _, err := fw.Write(jsonBytes); err != nil {
		return nil, "", err
	}
	names := make([]string, 0, len(uploadFiles))
	for name := range uploadFiles {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fw, err := zw.Create("uploads/" + name)
		if err != nil {
			return nil, "", err
		}
		if _, err := fw.Write(uploadFiles[name]); err != nil {
			return nil, "", err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	filename := "tzpython-data-" + time.Now().Format("20060102-150405") + ".zip"
	return buf.Bytes(), filename, nil
}

type sqlQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func targetTableColumns(q sqlQuerier, table string) ([]string, error) {
	rows, err := q.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols = append(cols, name)
	}
	return cols, rows.Err()
}

// ImportAllData 导入整机数据迁移包：覆盖本机全部业务数据与 AI/上报/学校机房配置，
// 保留本机管理员账号、管理员会话与 Python 路径。导入后自动重新入队待运行的程序题。
func (s *Service) ImportAllData(zipData []byte, actor string) (TransferImportResult, error) {
	if len(zipData) == 0 {
		return TransferImportResult{}, errors.New("数据包为空")
	}
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return TransferImportResult{}, errors.New("不是有效的 ZIP 数据包")
	}

	var pkgJSON []byte
	uploadFiles := map[string][]byte{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.ReplaceAll(f.Name, "\\", "/")
		name = strings.TrimPrefix(name, "./")
		if name == transferDataFile {
			if f.UncompressedSize64 > 200<<20 {
				return TransferImportResult{}, errors.New("数据包内容过大")
			}
			rc, err := f.Open()
			if err != nil {
				return TransferImportResult{}, err
			}
			pkgJSON, err = io.ReadAll(io.LimitReader(rc, 200<<20+1))
			rc.Close()
			if err != nil {
				return TransferImportResult{}, err
			}
			continue
		}
		clean := path.Clean(name)
		if clean != name || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
			return TransferImportResult{}, errors.New("数据包包含非法文件路径")
		}
		if strings.HasPrefix(clean, "uploads/") {
			imgName := strings.TrimPrefix(clean, "uploads/")
			if !uploadNameRe.MatchString(imgName) {
				return TransferImportResult{}, fmt.Errorf("数据包含非法图片文件名: %s", f.Name)
			}
			if f.UncompressedSize64 > maxUploadSize {
				return TransferImportResult{}, fmt.Errorf("数据包图片超过 5 MB: %s", imgName)
			}
			rc, err := f.Open()
			if err != nil {
				return TransferImportResult{}, err
			}
			data, err := io.ReadAll(io.LimitReader(rc, maxUploadSize+1))
			rc.Close()
			if err != nil {
				return TransferImportResult{}, err
			}
			if len(data) > maxUploadSize {
				return TransferImportResult{}, fmt.Errorf("数据包图片超过 5 MB: %s", imgName)
			}
			uploadFiles[imgName] = data
		}
	}
	if len(pkgJSON) == 0 {
		return TransferImportResult{}, errors.New("数据包缺少 data.json，不是本程序导出的数据包")
	}
	var pkg transferPackage
	if err := json.Unmarshal(pkgJSON, &pkg); err != nil {
		return TransferImportResult{}, errors.New("数据包内容解析失败")
	}
	if pkg.Format != transferFormat {
		return TransferImportResult{}, errors.New("数据包格式不正确")
	}
	if pkg.FormatVersion != transferFormatVersion {
		return TransferImportResult{}, fmt.Errorf("数据包版本（%d）与当前程序不兼容", pkg.FormatVersion)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// 校验数据包与当前表结构兼容，并解码所有值（先校验、后破坏性写入）。
	type decodedTable struct {
		name string
		cols []string
		rows [][]any
	}
	decoded := make([]decodedTable, 0, len(transferTableOrder))
	for _, t := range transferTableOrder {
		tt, ok := pkg.Tables[t]
		if !ok {
			return TransferImportResult{}, fmt.Errorf("数据包缺少数据表：%s", t)
		}
		targetCols, err := targetTableColumns(s.db, t)
		if err != nil {
			return TransferImportResult{}, err
		}
		allowed := map[string]bool{}
		for _, c := range targetCols {
			allowed[c] = true
		}
		if len(tt.Columns) == 0 {
			return TransferImportResult{}, fmt.Errorf("数据包表 %s 缺少列定义", t)
		}
		for _, c := range tt.Columns {
			if !allowed[c] {
				return TransferImportResult{}, fmt.Errorf("数据包字段 %s.%s 不被当前程序支持，请升级程序版本", t, c)
			}
		}
		rows := make([][]any, 0, len(tt.Rows))
		for ri, rawRow := range tt.Rows {
			if len(rawRow) != len(tt.Columns) {
				return TransferImportResult{}, fmt.Errorf("数据包表 %s 第 %d 行列数不匹配", t, ri+1)
			}
			row := make([]any, len(rawRow))
			for ci, raw := range rawRow {
				v, derr := decodeJSONCell(raw)
				if derr != nil {
					return TransferImportResult{}, fmt.Errorf("数据包表 %s 第 %d 行 %s 列数据无效", t, ri+1, tt.Columns[ci])
				}
				row[ci] = v
			}
			rows = append(rows, row)
		}
		decoded = append(decoded, decodedTable{name: t, cols: tt.Columns, rows: rows})
	}

	// uploads 表中的每条记录都必须在压缩包里有对应图片文件。
	for _, dt := range decoded {
		if dt.name != "uploads" {
			continue
		}
		idx := -1
		for i, c := range dt.cols {
			if c == "path" {
				idx = i
				break
			}
		}
		if idx < 0 {
			return TransferImportResult{}, errors.New("数据包 uploads 表缺少 path 列")
		}
		for _, row := range dt.rows {
			rel, _ := row[idx].(string)
			name := strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "/")
			if !strings.HasPrefix(name, "uploads/") || !uploadNameRe.MatchString(strings.TrimPrefix(name, "uploads/")) {
				return TransferImportResult{}, fmt.Errorf("数据包包含非法图片记录：%s", rel)
			}
			imgName := strings.TrimPrefix(name, "uploads/")
			if _, ok := uploadFiles[imgName]; !ok {
				return TransferImportResult{}, fmt.Errorf("数据包缺少图片文件：%s", imgName)
			}
		}
	}

	// 记录导入前本机图片文件，成功后删除被替换掉的旧文件。
	var oldUploadFiles []string
	if urows, err := s.db.Query(`SELECT path FROM uploads`); err == nil {
		for urows.Next() {
			var p string
			if urows.Scan(&p) == nil && strings.HasPrefix(p, "uploads/") {
				oldUploadFiles = append(oldUploadFiles, strings.TrimPrefix(p, "uploads/"))
			}
		}
		urows.Close()
	}

	tx, err := s.db.Begin()
	if err != nil {
		return TransferImportResult{}, err
	}
	defer tx.Rollback()

	// 清空业务数据（保留 admins、管理员会话、python_path 等本机数据）。
	for i := len(transferTableOrder) - 1; i >= 0; i-- {
		if _, err := tx.Exec(`DELETE FROM ` + transferTableOrder[i]); err != nil {
			return TransferImportResult{}, err
		}
	}
	if _, err := tx.Exec(`DELETE FROM sqlite_sequence WHERE name IN ('submissions','report_logs','audit_logs')`); err != nil {
		return TransferImportResult{}, err
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE kind='student'`); err != nil {
		return TransferImportResult{}, err
	}
	if _, err := tx.Exec(`DELETE FROM login_attempts`); err != nil {
		return TransferImportResult{}, err
	}

	res := TransferImportResult{AppVersion: pkg.AppVersion, ExportedAt: pkg.ExportedAt}
	for _, dt := range decoded {
		if len(dt.rows) == 0 {
			continue
		}
		placeholders := make([]string, len(dt.cols))
		for i := range placeholders {
			placeholders[i] = "?"
		}
		stmt := `INSERT INTO ` + dt.name + ` (` + strings.Join(dt.cols, ",") + `) VALUES (` + strings.Join(placeholders, ",") + `)`
		for _, row := range dt.rows {
			if _, err := tx.Exec(stmt, row...); err != nil {
				return TransferImportResult{}, fmt.Errorf("写入 %s 失败: %w", dt.name, err)
			}
		}
		switch dt.name {
		case "classes":
			res.Classes = len(dt.rows)
		case "rooms":
			res.Rooms = len(dt.rows)
		case "students":
			res.Students = len(dt.rows)
		case "exams":
			res.Exams = len(dt.rows)
		case "exam_sessions":
			res.Sessions = len(dt.rows)
		case "submissions":
			res.Submissions = len(dt.rows)
		case "submission_scores":
			res.Scores = len(dt.rows)
		case "program_runs":
			res.Runs = len(dt.rows)
		case "uploads":
			res.Uploads = len(dt.rows)
		case "report_logs":
			res.ReportLogs = len(dt.rows)
		}
	}

	// 覆盖学校机房 / AI / 上报配置（不存在则清空，保持与源数据一致）。
	ph := make([]string, len(transferSettingKeys))
	arr := make([]any, len(transferSettingKeys))
	for i, k := range transferSettingKeys {
		ph[i] = "?"
		arr[i] = k
	}
	if _, err := tx.Exec(`DELETE FROM settings WHERE key IN (`+strings.Join(ph, ",")+`)`, arr...); err != nil {
		return TransferImportResult{}, err
	}
	for _, key := range transferSettingKeys {
		if v, ok := pkg.Settings[key]; ok {
			if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES(?, ?)`, key, v); err != nil {
				return TransferImportResult{}, err
			}
			res.Settings++
		}
	}

	// 导入时残留的 AI 处理中状态改为待人工阅卷，避免卡住。
	aiPendingRows, err := tx.Query(`SELECT DISTINCT submission_id FROM submission_scores WHERE status='ai_pending'`)
	if err != nil {
		return TransferImportResult{}, err
	}
	var aiPendingSubs []int64
	for aiPendingRows.Next() {
		var id int64
		if aiPendingRows.Scan(&id) == nil {
			aiPendingSubs = append(aiPendingSubs, id)
		}
	}
	aiPendingRows.Close()
	if len(aiPendingSubs) > 0 {
		if _, err := tx.Exec(`UPDATE submission_scores SET status='pending_grade' WHERE status='ai_pending'`); err != nil {
			return TransferImportResult{}, err
		}
	}

	// 记录待运行的程序题，导入后重新入队执行。
	type pendingRun struct {
		subID int64
		rev   int
		qid   string
	}
	var pendingRuns []pendingRun
	prRows, err := tx.Query(`SELECT s.id, s.revision, sc.question_id FROM submission_scores sc
		JOIN submissions s ON s.id = sc.submission_id
		WHERE sc.status='pending_run' AND s.status='submitted'`)
	if err != nil {
		return TransferImportResult{}, err
	}
	for prRows.Next() {
		var p pendingRun
		if prRows.Scan(&p.subID, &p.rev, &p.qid) == nil {
			pendingRuns = append(pendingRuns, p)
		}
	}
	prRows.Close()

	// 写入图片文件后再提交事务。
	uploadDir := filepath.Join(s.dataDir, "uploads")
	if err := os.MkdirAll(uploadDir, 0o755); err != nil {
		return TransferImportResult{}, err
	}
	for name, data := range uploadFiles {
		if err := os.WriteFile(filepath.Join(uploadDir, name), data, 0o644); err != nil {
			return TransferImportResult{}, fmt.Errorf("写入图片 %s 失败: %w", name, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return TransferImportResult{}, err
	}

	// 清理被替换掉的旧图片文件。
	for _, name := range oldUploadFiles {
		if _, ok := uploadFiles[name]; !ok {
			_ = os.Remove(filepath.Join(uploadDir, name))
		}
	}

	// 重新计算受影响提交的阅卷状态并重新入队待运行题目。
	for _, id := range aiPendingSubs {
		if _, _, paper, perr := s.loadSubmissionPaperLocked(id); perr == nil {
			s.recomputeLocked(id, paper)
		}
	}
	for _, p := range pendingRuns {
		s.enqueueRun(runJob{SubmissionID: p.subID, QuestionID: p.qid, Revision: p.rev})
	}

	s.Audit(actor, "data_import", fmt.Sprintf("exported_at=%s students=%d exams=%d submissions=%d uploads=%d",
		pkg.ExportedAt, res.Students, res.Exams, res.Submissions, res.Uploads))
	return res, nil
}

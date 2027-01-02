package service

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExportImportAllData(t *testing.T) {
	src, srcDir := newImportTestService(t)
	now := nowStr()

	img, err := base64.StdEncoding.DecodeString(tinyPNGBase64)
	if err != nil {
		t.Fatal(err)
	}
	uploadURL, err := src.SaveUpload("fig1.png", img)
	if err != nil {
		t.Fatal(err)
	}
	imgName := strings.TrimPrefix(uploadURL, "/files/")

	if err := src.UpdateGeneralSettings("r1", "测试学校", "/src/python"); err != nil {
		t.Fatal(err)
	}
	if err := src.SaveReportConfig(ReportConfig{
		URL: "https://center.example/api/report", School: "测试学校", RoomName: "1号机房",
	}, "admin"); err != nil {
		t.Fatal(err)
	}

	paper := `{"questions":[{"id":"q1","type":"judge","stem":"<p>1+1=2</p>","score":5,"answer":true},{"id":"q2","type":"program","stem":"<p>code</p>","score":10,"language":"python","test_cases":[{"input":"","output":"1"}]}]}`
	stmts := []string{
		`INSERT INTO classes(id,school,name,created_at,updated_at) VALUES('c1','测试学校','一班','` + now + `','` + now + `')`,
		`INSERT INTO rooms(id,school,name,created_at,updated_at) VALUES('r1','测试学校','1号机房','` + now + `','` + now + `')`,
		`INSERT INTO students(exam_no,name,class_id,room_id,password_hash,status,updated_at,school) VALUES('S001','张三','c1','r1','','active','` + now + `','测试学校')`,
		`INSERT INTO exams(id,title,duration_min,paper_json,status,room_id,updated_at) VALUES('e1','迁移测试卷',30,'` + strings.ReplaceAll(paper, `'`, `''`) + `','ended','r1','` + now + `')`,
		`INSERT INTO exam_sessions(id,exam_id,room_id,name,start_at,end_at,status,created_at,updated_at) VALUES('ss1','e1','r1','第一场','` + now + `','` + now + `','ended','` + now + `','` + now + `')`,
		`INSERT INTO exam_session_students(session_id,exam_no) VALUES('ss1','S001')`,
		`INSERT INTO submissions(id,session_id,exam_id,exam_no,answers_json,status,grading_status,total_score,objective_score,program_score,revision,client_uuid,submitted_at,synced,created_at,updated_at) VALUES(1,'ss1','e1','S001','{"q1":{"bool":true},"q2":{"code":"print(1)"}}','submitted','grading',NULL,NULL,NULL,1,'uuid-1','` + now + `',0,'` + now + `','` + now + `')`,
		`INSERT INTO submission_scores(submission_id,question_id,qtype,max_score,score,status,source,updated_at) VALUES(1,'q1','judge',5,5,'auto','objective','` + now + `')`,
		`INSERT INTO submission_scores(submission_id,question_id,qtype,max_score,score,status,source,updated_at) VALUES(1,'q2','program',10,NULL,'pending_run','','` + now + `')`,
		`INSERT INTO report_logs(kind,payload_id,count,status,created_at) VALUES('submissions','batch-1',1,'ok','` + now + `')`,
		`INSERT INTO sessions(token,kind,subject,expires_at,created_at) VALUES('stu-token','student','S001','2999-01-01T00:00:00Z','` + now + `')`,
	}
	for _, q := range stmts {
		if _, err := src.db.Exec(q); err != nil {
			t.Fatalf("setup %q: %v", q, err)
		}
	}

	pkg, filename, err := src.ExportAllData()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(filename, "tzpython-data-") || !strings.HasSuffix(filename, ".zip") {
		t.Fatalf("filename = %q", filename)
	}
	zr, err := zip.NewReader(bytes.NewReader(pkg), int64(len(pkg)))
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]bool{}
	for _, f := range zr.File {
		entries[f.Name] = true
	}
	if !entries["data.json"] || !entries["uploads/"+imgName] {
		t.Fatalf("zip entries = %v", entries)
	}

	// 目标机器：已有管理员、管理员会话、Python 路径、旧业务数据与旧图片
	dst, dstDir := newImportTestService(t)
	if _, err := dst.db.Exec(`INSERT INTO admins(username,password_hash,must_change) VALUES('admin','keep-hash',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.db.Exec(`INSERT INTO sessions(token,kind,subject,expires_at,created_at) VALUES('admin-token','admin','admin','2999-01-01T00:00:00Z','` + now + `')`); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.db.Exec(`INSERT INTO sessions(token,kind,subject,expires_at,created_at) VALUES('old-stu-token','student','S999','2999-01-01T00:00:00Z','` + now + `')`); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.db.Exec(`INSERT INTO students(exam_no,name,password_hash,updated_at) VALUES('S999','旧学生','','` + now + `')`); err != nil {
		t.Fatal(err)
	}
	if err := dst.UpdateGeneralSettings("old-room", "旧学校", "/dst/python"); err != nil {
		t.Fatal(err)
	}
	oldUploadURL, err := dst.SaveUpload("old.png", img)
	if err != nil {
		t.Fatal(err)
	}
	oldImgName := strings.TrimPrefix(oldUploadURL, "/files/")

	res, err := dst.ImportAllData(pkg, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if res.Students != 1 || res.Exams != 1 || res.Sessions != 1 || res.Submissions != 1 || res.Scores != 2 || res.Uploads != 1 || res.ReportLogs != 1 {
		t.Fatalf("import result = %+v", res)
	}

	checkCount := func(table string, want int) {
		t.Helper()
		var n int
		if err := dst.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != want {
			t.Fatalf("%s count = %d err=%v, want %d", table, n, err, want)
		}
	}
	checkCount("students", 1)
	checkCount("exams", 1)
	checkCount("exam_sessions", 1)
	checkCount("exam_session_students", 1)
	checkCount("submissions", 1)
	checkCount("submission_scores", 2)
	checkCount("uploads", 1)
	checkCount("report_logs", 1)
	var oldStudent int
	_ = dst.db.QueryRow(`SELECT COUNT(*) FROM students WHERE exam_no='S999'`).Scan(&oldStudent)
	if oldStudent != 0 {
		t.Fatal("target old student should be replaced")
	}

	// 图片文件：新文件存在，旧文件被清理
	newPath := filepath.Join(dstDir, "uploads", imgName)
	if data, err := os.ReadFile(newPath); err != nil || len(data) != len(img) {
		t.Fatalf("imported upload missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "uploads", oldImgName)); !os.IsNotExist(err) {
		t.Fatalf("old upload should be removed, stat err=%v", err)
	}
	if srcDir == dstDir {
		t.Fatal("test services should use different data dirs")
	}

	// 设置：学校机房、上报配置随包迁移；Python 路径与管理员保留
	gs := dst.GetGeneralSettings()
	if gs.School != "测试学校" || gs.RoomID != "r1" || gs.PythonPath != "/dst/python" {
		t.Fatalf("general settings = %+v", gs)
	}
	rc := dst.GetReportConfig()
	if rc.URL != "https://center.example/api/report" || rc.School != "测试学校" || rc.RoomName != "1号机房" {
		t.Fatalf("report config = %+v", rc)
	}
	var adminHash string
	if err := dst.db.QueryRow(`SELECT password_hash FROM admins WHERE username='admin'`).Scan(&adminHash); err != nil || adminHash != "keep-hash" {
		t.Fatalf("admin account should be preserved: %q err=%v", adminHash, err)
	}
	var adminSess int
	_ = dst.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE kind='admin'`).Scan(&adminSess)
	if adminSess != 1 {
		t.Fatalf("admin sessions should be preserved: %d", adminSess)
	}
	var stuSess int
	_ = dst.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE kind='student'`).Scan(&stuSess)
	if stuSess != 0 {
		t.Fatalf("student sessions should be cleared: %d", stuSess)
	}

	// 迁移后新开一场进行中的考试，验证学生可以登录
	nowT := time.Now().UTC()
	if _, err := dst.CreateExamSession(SessionInput{
		ExamID: "e1", RoomID: "r1", Name: "迁移后开考",
		StartAt: fmtTime(nowT.Add(-time.Minute)), EndAt: fmtTime(nowT.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin"); err != nil {
		t.Fatalf("create session after transfer: %v", err)
	}
	if _, _, err := dst.StudentLogin("S001", "张三", "ip"); err != nil {
		t.Fatalf("cannot log in after transfer: %v", err)
	}

	// 待运行的程序题重新入队，便于换机后继续运行判分
	jobs, err := dst.pendingRuns(-1)
	if err != nil || len(jobs) != 1 || len(dst.runWake) != gradingWorkerCount {
		t.Fatalf("pending jobs = %v err=%v", jobs, err)
	}
	job := jobs[0]
	if job.SubmissionID != 1 || job.QuestionID != "q2" || job.Revision != 1 {
		t.Fatalf("pending run job = %+v", job)
	}

	// 往返一致：目标机再次导出可正常解析
	pkg2, _, err := dst.ExportAllData()
	if err != nil {
		t.Fatal(err)
	}
	zr2, err := zip.NewReader(bytes.NewReader(pkg2), int64(len(pkg2)))
	if err != nil {
		t.Fatal(err)
	}
	var pkgObj transferPackage
	for _, f := range zr2.File {
		if f.Name == "data.json" {
			rc2, _ := f.Open()
			dec := json.NewDecoder(rc2)
			if err := dec.Decode(&pkgObj); err != nil {
				t.Fatal(err)
			}
			rc2.Close()
		}
	}
	if pkgObj.Format != transferFormat || pkgObj.Tables["students"].Rows == nil {
		t.Fatalf("roundtrip package invalid: %+v", pkgObj)
	}
	for _, col := range pkgObj.Tables["students"].Columns {
		if col == "login_code" || col == "login_code_center" {
			t.Errorf("obsolete student credential in transfer: %s", col)
		}
	}
}

func TestImportAllDataRejectsInvalidPackages(t *testing.T) {
	svc, _ := newImportTestService(t)

	if _, err := svc.ImportAllData([]byte("not a zip"), "admin"); err == nil {
		t.Fatal("expected error for non-zip data")
	}
	if _, err := svc.ImportAllData(makeZip(t, map[string][]byte{"other.txt": []byte("x")}), "admin"); err == nil || !strings.Contains(err.Error(), "data.json") {
		t.Fatalf("missing data.json error = %v", err)
	}
	if _, err := svc.ImportAllData(makeZip(t, map[string][]byte{
		"data.json": []byte(`{"format":"other","format_version":1}`),
	}), "admin"); err == nil || !strings.Contains(err.Error(), "格式") {
		t.Fatalf("bad format error = %v", err)
	}
	if _, err := svc.ImportAllData(makeZip(t, map[string][]byte{
		"data.json": []byte(`{"format":"tzpython-data","format_version":999}`),
	}), "admin"); err == nil || !strings.Contains(err.Error(), "版本") {
		t.Fatalf("bad version error = %v", err)
	}

	// 缺少图片文件的 uploads 记录应被拒绝
	tables := map[string]transferTable{}
	for _, tbl := range transferTableOrder {
		tables[tbl] = transferTable{Columns: []string{}, Rows: [][]json.RawMessage{}}
	}
	tables["uploads"] = transferTable{
		Columns: []string{"id", "filename", "mime", "size", "path", "created_at"},
		Rows: [][]json.RawMessage{{
			json.RawMessage(`"u1"`), json.RawMessage(`"a.png"`), json.RawMessage(`"image/png"`),
			json.RawMessage(`1`), json.RawMessage(`"uploads/0123456789abcdef0123456789abcdef.png"`),
			json.RawMessage(`"2026-01-01T00:00:00Z"`),
		}},
	}
	// 其余表需带真实列定义，这里只校验走到 uploads 校验前不因缺表报错；缺列的表会在字段校验阶段被拒。
	// 为保持这个用例聚焦缺图错误，直接构造包含真实列的最小列定义。
	fillTransferColumns(t, svc, tables)
	pkgBytes, _ := json.Marshal(transferPackage{
		Format: transferFormat, FormatVersion: transferFormatVersion,
		Settings: map[string]string{}, Tables: tables,
	})
	if _, err := svc.ImportAllData(makeZip(t, map[string][]byte{"data.json": pkgBytes}), "admin"); err == nil || !strings.Contains(err.Error(), "缺少图片") {
		t.Fatalf("missing image error = %v", err)
	}
}

// fillTransferColumns 用当前库的真实列定义填充空表的 Columns 字段。
func fillTransferColumns(t *testing.T, svc *Service, tables map[string]transferTable) {
	t.Helper()
	for _, tbl := range transferTableOrder {
		tt := tables[tbl]
		if len(tt.Columns) > 0 {
			continue
		}
		cols, err := targetTableColumns(svc.db, tbl)
		if err != nil {
			t.Fatal(err)
		}
		tt.Columns = cols
		tables[tbl] = tt
	}
}

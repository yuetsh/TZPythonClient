package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"tzpython/internal/auth"
	"tzpython/internal/service"
)

// ---------- 登录 / 账号 ----------

func (s *Server) adminLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	token, mustChange, err := s.svc.AdminLogin(in.Username, in.Password, clientIP(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	setCookie(w, adminCookie, token, "/api/admin", 12*3600)
	ok(w, map[string]any{"must_change": mustChange, "csrf_token": auth.CSRFForToken(token)})
}

func (s *Server) adminLogout(w http.ResponseWriter, r *http.Request) {
	s.svc.DeleteExamSession("admin", tokenOf(r))
	clearCookie(w, adminCookie, "/api/admin")
	ok(w, nil)
}

func (s *Server) adminMe(w http.ResponseWriter, r *http.Request) {
	subject := subjectOf(r)
	mustChange, exists := s.svc.GetAdmin(subject)
	if !exists {
		fail(w, http.StatusUnauthorized, 40100, "账号不存在")
		return
	}
	ok(w, map[string]any{
		"username":    subject,
		"must_change": mustChange,
		"csrf_token":  auth.CSRFForToken(tokenOf(r)),
		"app_name":    s.appName,
	})
}

func (s *Server) adminChangePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if err := s.svc.ChangeAdminPassword(subjectOf(r), in.OldPassword, in.NewPassword); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, nil)
}

// ---------- 概览 / 设置 ----------

func (s *Server) adminInfo(w http.ResponseWriter, r *http.Request) {
	ok(w, s.svc.Info(s.appName))
}

func (s *Server) adminGetSettings(w http.ResponseWriter, r *http.Request) {
	ok(w, s.svc.GetGeneralSettings())
}

func (s *Server) adminSaveSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		School     string `json:"school"`
		RoomID     string `json:"room_id"`
		RoomName   string `json:"room_name"`
		PythonPath string `json:"python_path"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	school := strings.TrimSpace(in.School)
	if school == "" {
		fail(w, http.StatusBadRequest, 40001, "请填写学校名称")
		return
	}
	roomID := strings.TrimSpace(in.RoomID)
	roomName := strings.TrimSpace(in.RoomName)
	if roomID == "" && roomName == "" {
		fail(w, http.StatusBadRequest, 40001, "请填写机房名称")
		return
	}
	if roomID == "" {
		id, err := s.svc.ResolveRoom(roomName, school)
		if err != nil {
			fail(w, http.StatusBadRequest, 40001, "保存本机房失败："+err.Error())
			return
		}
		roomID = id
	}
	if err := s.svc.UpdateGeneralSettings(roomID, school, in.PythonPath); err != nil {
		s.internalError(w, err)
		return
	}
	s.svc.RefreshPython()
	s.svc.Audit(subjectOf(r), "settings_save", "school="+school+" room_id="+roomID)
	ok(w, s.svc.GetGeneralSettings())
}

func (s *Server) adminBackup(w http.ResponseWriter, r *http.Request) {
	path, err := s.svc.Backup()
	if err != nil {
		fail(w, http.StatusInternalServerError, 50000, "备份失败："+err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "backup", path)
	ok(w, map[string]string{"path": path})
}

func (s *Server) adminClearStudents(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if in.Confirm != "CLEAR_STUDENTS" {
		fail(w, http.StatusBadRequest, 40001, "确认文本不正确")
		return
	}
	res, err := s.svc.ClearStudentData()
	if err != nil {
		fail(w, http.StatusInternalServerError, 50000, "清空失败："+err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "clear_student_data", "CLEAR_STUDENTS")
	ok(w, res)
}

func (s *Server) adminClearData(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if in.Confirm != "DELETE_ALL" {
		fail(w, http.StatusBadRequest, 40001, "确认文本不正确")
		return
	}
	res, err := s.svc.ClearAllData()
	if err != nil {
		fail(w, http.StatusInternalServerError, 50000, "删除失败："+err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "clear_all_data", "DELETE_ALL")
	ok(w, res)
}

// ---------- 班级 / 机房 ----------

func (s *Server) adminListClasses(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListClasses(r.URL.Query().Get("school"))
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminCreateClass(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	it, err := s.svc.CreateClass(in.Name)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "class_create", it.Name)
	ok(w, it)
}

func (s *Server) adminRenameClass(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if err := s.svc.RenameClass(chi.URLParam(r, "id"), in.Name); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, nil)
}

func (s *Server) adminDeleteClass(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteClass(chi.URLParam(r, "id")); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, nil)
}

func (s *Server) adminListRooms(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListRooms(r.URL.Query().Get("school"))
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminCreateRoom(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Note string `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	it, err := s.svc.CreateRoom(in.Name, in.Note)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "room_create", it.Name)
	ok(w, it)
}

func (s *Server) adminRenameRoom(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Note string `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if err := s.svc.RenameRoom(chi.URLParam(r, "id"), in.Name, in.Note); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, nil)
}

func (s *Server) adminDeleteRoom(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteRoom(chi.URLParam(r, "id")); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, nil)
}

// ---------- 学生名单 ----------

func (s *Server) adminListStudents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var (
		list []service.Student
		err  error
	)
	if q.Get("deleted") == "1" {
		list, err = s.svc.ListDeletedStudents(q.Get("q"), q.Get("school"), q.Get("class_id"), q.Get("room_id"))
	} else {
		list, err = s.svc.ListStudents(q.Get("q"), q.Get("school"), q.Get("class_id"), q.Get("room_id"))
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminSaveStudent(w http.ResponseWriter, r *http.Request) {
	var in service.StudentInput
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if err := s.svc.SaveStudent(in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "student_save", in.ExamNo)
	ok(w, nil)
}

func (s *Server) adminDeleteStudent(w http.ResponseWriter, r *http.Request) {
	examNo := chi.URLParam(r, "examNo")
	if err := s.svc.DeleteStudent(examNo); err != nil {
		fail(w, http.StatusBadRequest, 40001, "删除失败："+err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "student_delete", examNo)
	ok(w, nil)
}

func (s *Server) adminRestoreStudent(w http.ResponseWriter, r *http.Request) {
	examNo := chi.URLParam(r, "examNo")
	if err := s.svc.RestoreStudent(examNo); err != nil {
		fail(w, http.StatusBadRequest, 40001, "恢复失败："+err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "student_restore", examNo)
	ok(w, nil)
}

func (s *Server) adminImportStudents(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
	if err := r.ParseMultipartForm(12 << 20); err != nil {
		fail(w, http.StatusBadRequest, 40001, "上传内容过大或格式错误")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "请选择要导入的文件")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 10<<20+1))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "读取文件失败")
		return
	}
	if len(data) > 10<<20 {
		fail(w, http.StatusBadRequest, 40001, "文件不能超过 10 MB")
		return
	}
	replace := r.FormValue("replace") == "1" || r.FormValue("replace") == "true"
	kind, err := service.NormalizeRosterKind(r.FormValue("kind"))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	var rows []service.ImportRow
	rows, err = parseStudentFile(hdr.Filename, data)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	imported, rowErrs, err := importRosterRows(s.svc, rows, replace, kind)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "导入失败："+err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "students_import", "count="+strconv.Itoa(imported)+" kind="+kind)
	ok(w, map[string]any{"imported": imported, "errors": rowErrs})
}

// importRosterRows 按名单类型选择导入方式：教师名单未填班级时归入「教师」班级。
func importRosterRows(svc *service.Service, rows []service.ImportRow, replace bool, kind string) (int, []string, error) {
	if kind == service.RosterKindTeacher {
		return svc.ImportTeacherStudents(rows, replace)
	}
	return svc.ImportStudents(rows, replace)
}

func (s *Server) adminCenterRosters(w http.ResponseWriter, r *http.Request) {
	kind, err := service.NormalizeRosterKind(r.URL.Query().Get("kind"))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	list, err := s.svc.PullCenterRosters(kind)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, list)
}

func (s *Server) adminImportCenterRoster(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID      string `json:"id"`
		Kind    string `json:"kind"`
		Replace bool   `json:"replace"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	kind, err := service.NormalizeRosterKind(in.Kind)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	filename, data, err := s.svc.DownloadCenterRoster(in.ID)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	rows, err := parseStudentFile(filename, data)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	imported, rowErrs, err := importRosterRows(s.svc, rows, in.Replace, kind)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "导入失败："+err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "students_import_center", "count="+strconv.Itoa(imported)+" kind="+kind)
	ok(w, map[string]any{"imported": imported, "errors": rowErrs, "filename": filename})
}

func (s *Server) adminCenterCandidates(w http.ResponseWriter, r *http.Request) {
	cands, err := s.svc.PullCenterCandidates()
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, cands)
}

func (s *Server) adminCenterConfirmSelection(w http.ResponseWriter, r *http.Request) {
	var in service.CenterSelection
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	imported, rowErrs, err := s.svc.ConfirmCenterSelection(in)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "students_import_center", "count="+strconv.Itoa(imported)+" kind=selection")
	ok(w, map[string]any{"imported": imported, "errors": rowErrs})
}

func (s *Server) adminUpload(w http.ResponseWriter, r *http.Request) {
	const maxImg = 5 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxImg+1<<20)
	if err := r.ParseMultipartForm(maxImg + 1<<20); err != nil {
		fail(w, http.StatusBadRequest, 40001, "图片过大（最大 5 MB）或格式错误")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "请选择图片文件")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxImg+1))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "读取图片失败")
		return
	}
	if len(data) > maxImg {
		fail(w, http.StatusBadRequest, 40001, "图片不能超过 5 MB")
		return
	}
	url, err := s.svc.SaveUpload(hdr.Filename, data)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, map[string]string{"url": url})
}

// ---------- 试卷 / 考试 ----------

func (s *Server) adminListExams(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListExams()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminGetExam(w http.ResponseWriter, r *http.Request) {
	e, err := s.svc.GetExam(chi.URLParam(r, "id"))
	if err != nil {
		fail(w, http.StatusNotFound, 40401, "试卷不存在")
		return
	}
	ok(w, e)
}

func (s *Server) adminSaveExam(w http.ResponseWriter, r *http.Request) {
	var in service.ExamInput
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	e, err := s.svc.SaveExam(in, subjectOf(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, e)
}

func (s *Server) adminImportExam(w http.ResponseWriter, r *http.Request) {
	const maxSize = 60 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxSize+2<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		fail(w, http.StatusBadRequest, 40001, "试卷文件过大（最大 60 MB）或格式错误")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "请选择要导入的试卷文件")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "读取文件失败")
		return
	}
	if len(data) > maxSize {
		fail(w, http.StatusBadRequest, 40001, "试卷文件不能超过 60 MB")
		return
	}
	e, err := s.svc.ImportExamFile(hdr.Filename, data, subjectOf(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, e)
}

func (s *Server) adminCenterPapers(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.PullCenterPapers()
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, list)
}

func (s *Server) adminImportCenterPaper(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	e, err := s.svc.ImportCenterPaper(in.ID, subjectOf(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, e)
}

func (s *Server) adminFetchExamAnswers(w http.ResponseWriter, r *http.Request) {
	n, err := s.svc.FetchCenterAnswers(chi.URLParam(r, "id"), subjectOf(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, map[string]any{"regraded": n})
}

func (s *Server) adminDeleteExam(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteExam(chi.URLParam(r, "id"), subjectOf(r)); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, nil)
}

func (s *Server) adminExamSubmittedExamNos(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ExamSubmittedExamNos(chi.URLParam(r, "id"))
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminListSessions(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListExamSessions()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminGetSession(w http.ResponseWriter, r *http.Request) {
	e, err := s.svc.GetExamSession(chi.URLParam(r, "id"))
	if err != nil {
		fail(w, http.StatusNotFound, 40401, "场次不存在")
		return
	}
	ok(w, e)
}

func (s *Server) adminCreateSession(w http.ResponseWriter, r *http.Request) {
	var in service.SessionInput
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	e, err := s.svc.CreateExamSession(in, subjectOf(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, e)
}

func (s *Server) adminUpdateSession(w http.ResponseWriter, r *http.Request) {
	var in service.SessionInput
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	e, err := s.svc.UpdateExamSession(chi.URLParam(r, "id"), in, subjectOf(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, e)
}

func (s *Server) adminDeleteSession(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteExamSession(chi.URLParam(r, "id"), subjectOf(r)); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, nil)
}

func (s *Server) adminEndSession(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.EndExamSession(chi.URLParam(r, "id"), subjectOf(r), false); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, nil)
}

func (s *Server) adminExtendSession(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Minutes int `json:"minutes"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	e, err := s.svc.ExtendExamSession(chi.URLParam(r, "id"), in.Minutes, subjectOf(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, e)
}

// ---------- 提交 / 阅卷 ----------

func (s *Server) adminListSubmissions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.svc.ListSubmissions(q.Get("exam_id"), q.Get("session_id"), q.Get("status"), q.Get("q"))
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func parseID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}

func (s *Server) adminGetSubmission(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(chi.URLParam(r, "id"))
	if !valid {
		fail(w, http.StatusBadRequest, 40001, "无效的提交 ID")
		return
	}
	d, err := s.svc.GetSubmissionDetail(id)
	if err != nil {
		fail(w, http.StatusNotFound, 40401, "提交记录不存在")
		return
	}
	ok(w, d)
}

func (s *Server) adminManualGrade(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(chi.URLParam(r, "id"))
	if !valid {
		fail(w, http.StatusBadRequest, 40001, "无效的提交 ID")
		return
	}
	var in service.GradeInput
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if err := s.svc.ManualGrade(id, in, subjectOf(r)); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	d, derr := s.svc.GetSubmissionDetail(id)
	if derr != nil {
		s.internalError(w, derr)
		return
	}
	ok(w, d)
}

func (s *Server) adminAdoptAI(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(chi.URLParam(r, "id"))
	if !valid {
		fail(w, http.StatusBadRequest, 40001, "无效的提交 ID")
		return
	}
	var in struct {
		QuestionID string `json:"question_id"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if err := s.svc.AdoptAI(id, in.QuestionID, subjectOf(r)); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	d, derr := s.svc.GetSubmissionDetail(id)
	if derr != nil {
		s.internalError(w, derr)
		return
	}
	ok(w, d)
}

// ---------- 导出 ----------

func (s *Server) adminExportCSV(w http.ResponseWriter, r *http.Request) {
	data, err := s.svc.ExportCSV(r.URL.Query().Get("exam_id"))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="submissions.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) adminExportJSON(w http.ResponseWriter, r *http.Request) {
	data, err := s.svc.ExportJSON(r.URL.Query().Get("exam_id"))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="submissions.json"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// ---------- AI 配置 ----------

func (s *Server) adminGetAIConfig(w http.ResponseWriter, r *http.Request) {
	ok(w, s.svc.GetAIConfigView())
}

func (s *Server) adminSaveAIConfig(w http.ResponseWriter, r *http.Request) {
	var in service.AIInput
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if err := s.svc.SaveAIConfig(in, subjectOf(r)); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, s.svc.GetAIConfigView())
}

func (s *Server) adminTestAI(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := s.svc.TestAI(ctx); err != nil {
		fail(w, http.StatusBadRequest, 40001, "连接测试失败："+err.Error())
		return
	}
	ok(w, map[string]string{"message": "连接成功"})
}

// ---------- 上报配置 ----------

func (s *Server) adminGetReportConfig(w http.ResponseWriter, r *http.Request) {
	c := s.svc.GetReportConfig()
	s.svc.FillReportDefaults(&c)
	ok(w, c)
}

func (s *Server) adminSaveReportConfig(w http.ResponseWriter, r *http.Request) {
	var in service.ReportConfig
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if err := s.svc.SaveReportConfig(in, subjectOf(r)); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, s.svc.GetReportConfig())
}

func (s *Server) adminNetworkStatus(w http.ResponseWriter, r *http.Request) {
	ok(w, s.svc.CheckNetwork())
}

func (s *Server) adminMachineOptions(w http.ResponseWriter, r *http.Request) {
	ok(w, s.svc.LocalMachineOptions())
}

func (s *Server) adminReportDirectory(w http.ResponseWriter, r *http.Request) {
	d, err := s.svc.PullReportDirectory()
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, d)
}

func (s *Server) adminReportPush(w http.ResponseWriter, r *http.Request) {
	n, err := s.svc.PushNow()
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, map[string]any{"count": n, "message": "已上报 " + strconv.Itoa(n) + " 条"})
}

func (s *Server) adminReportLogs(w http.ResponseWriter, r *http.Request) {
	ok(w, s.svc.ReportLogs(50))
}

var _ = json.Marshal

// ---------- 教师 / 管理员账号 ----------

func (s *Server) adminListAdmins(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListAdmins()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminCreateAdmins(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Accounts []service.AdminAccountInput `json:"accounts"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	created, errs, err := s.svc.CreateAdmins(in.Accounts, subjectOf(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, map[string]any{"created": created, "errors": errs})
}

func (s *Server) adminDeleteAdmin(w http.ResponseWriter, r *http.Request) {
	username := chi.URLParam(r, "username")
	if err := s.svc.DeleteAdmin(subjectOf(r), username); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, nil)
}

func (s *Server) adminResetAdminPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	pw, err := s.svc.ResetAdminAccountPassword(subjectOf(r), in.Username, in.Password)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, map[string]string{"username": in.Username, "password": pw})
}

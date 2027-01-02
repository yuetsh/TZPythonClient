package httpapi

import (
	"net/http"
	"strconv"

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
	s.svc.DeleteSession("admin", tokenOf(r))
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
	// 删除所有数据前先解除数据中心机房绑定，避免中心残留已绑定记录
	_ = s.svc.ReleaseRoomBinding(subjectOf(r))
	res, err := s.svc.ClearAllData()
	if err != nil {
		fail(w, http.StatusInternalServerError, 50000, "删除失败："+err.Error())
		return
	}
	clearCookie(w, adminCookie, "/api/admin")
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

// ---------- 提交 / 成绩 ----------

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

func (s *Server) adminRetryGrading(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(chi.URLParam(r, "id"))
	if !valid {
		fail(w, http.StatusBadRequest, 40001, "无效的提交 ID")
		return
	}
	if err := s.svc.RetryGrading(id, subjectOf(r)); err != nil {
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

// ---------- 上报配置 ----------

func (s *Server) adminGetReportConfig(w http.ResponseWriter, r *http.Request) {
	c := s.svc.GetReportConfig()
	s.svc.FillReportDefaults(&c)
	ok(w, c)
}

func (s *Server) adminGetReportBinding(w http.ResponseWriter, r *http.Request) {
	st, err := s.svc.RoomBindingStatus(subjectOf(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, st)
}

func (s *Server) adminStartReportBinding(w http.ResponseWriter, r *http.Request) {
	var in struct {
		School   string `json:"school"`
		RoomName string `json:"room_name"`
		RoomID   string `json:"room_id"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	st, err := s.svc.StartRoomBinding(in.School, in.RoomName, in.RoomID, subjectOf(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, st)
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

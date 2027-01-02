package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"tzpython/internal/service"
)

func (s *Server) studentLoginOptions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	options, err := s.svc.StudentLoginOptions()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, options)
}

func (s *Server) studentLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExamNo string `json:"exam_no"`
		Name   string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	token, name, err := s.svc.StudentLoginWithUA(in.ExamNo, in.Name, clientIP(r), r.UserAgent())
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	setCookie(w, studentCookie, token, "/api/student", 8*3600)
	ok(w, map[string]any{"name": name})
}

func (s *Server) studentLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(studentCookie); err == nil {
		s.svc.DeleteSession("student", c.Value)
	}
	clearCookie(w, studentCookie, "/api/student")
	ok(w, nil)
}

func (s *Server) studentGetExam(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.StudentGetExamForSession(subjectOf(r), examSessionIDOf(r))
	if errors.Is(err, service.ErrStudentSessionInvalid) {
		fail(w, http.StatusUnauthorized, 40101, err.Error())
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, res)
}

func (s *Server) studentSaveAnswers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SessionID string                     `json:"session_id"`
		DraftSeq  int64                      `json:"draft_seq"`
		Answers   map[string]json.RawMessage `json:"answers"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if in.Answers == nil {
		in.Answers = map[string]json.RawMessage{}
	}
	if in.SessionID != "" && in.SessionID != examSessionIDOf(r) {
		fail(w, http.StatusUnauthorized, 40101, "当前登录场次已变化，请重新登录")
		return
	}
	if err := s.svc.SaveDraftSequence(subjectOf(r), in.SessionID, in.Answers, in.DraftSeq); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, nil)
}

func (s *Server) studentSubmit(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClosingOnly bool                       `json:"closing_only"`
		SessionID   string                     `json:"session_id"`
		Answers     map[string]json.RawMessage `json:"answers"`
	}
	if err := readJSONOptional(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	var rev int
	var at string
	var err error
	if in.SessionID != "" && in.SessionID != examSessionIDOf(r) {
		fail(w, http.StatusUnauthorized, 40101, "当前登录场次已变化，请重新登录")
		return
	}
	if in.ClosingOnly {
		if in.Answers != nil {
			fail(w, http.StatusBadRequest, 40001, "自动收卷不能附带作答")
			return
		}
		rev, at, err = s.svc.ConfirmClosingDraft(subjectOf(r), in.SessionID, clientIP(r), r.UserAgent())
	} else {
		rev, at, err = s.svc.StudentSubmit(subjectOf(r), in.SessionID, in.Answers, clientIP(r), r.UserAgent())
	}
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, map[string]any{"revision": rev, "submitted_at": at})
}

func (s *Server) studentStatus(w http.ResponseWriter, r *http.Request) {
	st, err := s.svc.StudentStatusForSession(subjectOf(r), examSessionIDOf(r))
	if errors.Is(err, service.ErrStudentSessionInvalid) {
		fail(w, http.StatusUnauthorized, 40101, err.Error())
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, st)
}

var _ = service.StudentStatus{}

func (s *Server) studentRunCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SessionID  string   `json:"session_id"`
		QuestionID string   `json:"question_id"`
		Code       string   `json:"code"`
		Blanks     []string `json:"blanks"`
		Input      string   `json:"input"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if in.SessionID != "" && in.SessionID != examSessionIDOf(r) {
		fail(w, http.StatusUnauthorized, 40101, "当前登录场次已变化，请重新登录")
		return
	}
	res, err := s.svc.RunStudentCode(subjectOf(r), in.SessionID, in.QuestionID, in.Code, in.Blanks, in.Input)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, res)
}

func (s *Server) studentRunStatus(w http.ResponseWriter, r *http.Request) {
	ok(w, s.svc.StudentRunStatus(subjectOf(r)))
}

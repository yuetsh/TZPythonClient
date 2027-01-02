package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) adminGetSessionMonitor(w http.ResponseWriter, r *http.Request) {
	m, err := s.svc.GetSessionMonitor(chi.URLParam(r, "id"))
	if err != nil {
		fail(w, http.StatusNotFound, 40401, "场次不存在")
		return
	}
	ok(w, m)
}

func (s *Server) adminUnbindSessionStudent(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.UnbindStudentSession(chi.URLParam(r, "id"), chi.URLParam(r, "examNo"), subjectOf(r)); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ok(w, nil)
}

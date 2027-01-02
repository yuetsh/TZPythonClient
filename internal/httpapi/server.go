package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"tzpython/internal/auth"
	"tzpython/internal/service"
)

const (
	studentCookie = "sid_student"
	adminCookie   = "sid_admin"
)

type ctxKey string

const (
	ctxSubject     ctxKey = "subject"
	ctxToken       ctxKey = "token"
	ctxExamSession ctxKey = "exam_session"
)

type Server struct {
	svc     *service.Service
	appName string
	webFS   fs.FS
	handler http.Handler
}

func New(svc *service.Service, appName string, webFS fs.FS) *Server {
	s := &Server{svc: svc, appName: appName, webFS: webFS}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) routes() {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.GetHead)
	r.Use(s.originCheck)

	r.Route("/api/student", func(r chi.Router) {
		r.Get("/students", s.studentLoginOptions)
		r.Post("/login", s.studentLogin)
		r.Post("/logout", s.studentLogout)
		r.Group(func(r chi.Router) {
			r.Use(s.requireStudent)
			r.Get("/exam", s.studentGetExam)
			r.Put("/answers", s.studentSaveAnswers)
			r.Post("/submit", s.studentSubmit)
			r.Post("/run-code", s.studentRunCode)
			r.Get("/status", s.studentStatus)
		})
	})

	r.Route("/api/admin", func(r chi.Router) {
		r.Get("/setup", s.adminSetupStatus)
		r.Post("/setup", s.adminSetup)
		r.Post("/recover", s.adminRecover)
		r.Post("/login", s.adminLogin)
		r.Group(func(r chi.Router) {
			r.Use(s.requireAdmin)
			r.Post("/logout", s.adminLogout)
			r.Get("/me", s.adminMe)
			r.Post("/password", s.adminChangePassword)
			r.Get("/admins", s.adminListAdmins)
			r.Post("/admins", s.adminCreateAdmins)
			r.Delete("/admins/{username}", s.adminDeleteAdmin)
			r.Post("/admins/reset-password", s.adminResetAdminPassword)
			r.Get("/info", s.adminInfo)
			r.Get("/settings", s.adminGetSettings)
			r.Post("/settings", s.adminSaveSettings)
			r.Post("/settings/backup", s.adminBackup)
			r.Get("/machine/options", s.adminMachineOptions)
			r.Post("/clear-data", s.adminClearData)
			r.Post("/clear-students", s.adminClearStudents)

			r.Get("/classes", s.adminListClasses)
			r.Post("/classes", s.adminCreateClass)
			r.Put("/classes/{id}", s.adminRenameClass)
			r.Delete("/classes/{id}", s.adminDeleteClass)
			r.Get("/rooms", s.adminListRooms)
			r.Post("/rooms", s.adminCreateRoom)
			r.Put("/rooms/{id}", s.adminRenameRoom)
			r.Delete("/rooms/{id}", s.adminDeleteRoom)

			r.Get("/students", s.adminListStudents)
			r.Post("/students", s.adminSaveStudent)
			r.Delete("/students/{examNo}", s.adminDeleteStudent)
			r.Post("/students/{examNo}/restore", s.adminRestoreStudent)
			r.Get("/students/center", s.adminCenterRosters)
			r.Post("/students/import-center", s.adminImportCenterRoster)
			r.Get("/students/center/candidates", s.adminCenterCandidates)
			r.Post("/students/center/confirm", s.adminCenterConfirmSelection)

			r.Post("/uploads", s.adminUpload)

			r.Get("/exams", s.adminListExams)
			r.Post("/exams", s.adminSaveExam)
			r.Get("/exams/center", s.adminCenterPapers)
			r.Post("/exams/import-center", s.adminImportCenterPaper)
			r.Post("/exams/{id}/fetch-answers", s.adminFetchExamAnswers)
			r.Get("/exams/{id}/submitted-exam-nos", s.adminExamSubmittedExamNos)
			r.Get("/exams/{id}", s.adminGetExam)
			r.Delete("/exams/{id}", s.adminDeleteExam)
			r.Get("/sessions", s.adminListSessions)
			r.Post("/sessions", s.adminCreateSession)
			r.Get("/sessions/{id}", s.adminGetSession)
			r.Put("/sessions/{id}", s.adminUpdateSession)
			r.Delete("/sessions/{id}", s.adminDeleteSession)
			r.Post("/sessions/{id}/end", s.adminEndSession)
			r.Post("/sessions/{id}/extend", s.adminExtendSession)
			r.Get("/sessions/{id}/monitor", s.adminGetSessionMonitor)
			r.Delete("/sessions/{id}/bindings/{examNo}", s.adminUnbindSessionStudent)

			r.Get("/submissions", s.adminListSubmissions)
			r.Get("/submissions/{id}", s.adminGetSubmission)
			r.Post("/submissions/{id}/retry", s.adminRetryGrading)

			r.Get("/export/submissions.csv", s.adminExportCSV)
			r.Get("/export/submissions.json", s.adminExportJSON)
			r.Get("/data/export", s.adminExportData)
			r.Post("/data/import", s.adminImportData)

			r.Get("/report/config", s.adminGetReportConfig)
			r.Get("/report/binding", s.adminGetReportBinding)
			r.Post("/report/binding", s.adminStartReportBinding)
			r.Get("/report/directory", s.adminReportDirectory)
			r.Post("/report/push", s.adminReportPush)
			r.Get("/report/logs", s.adminReportLogs)
		})
	})

	r.Get("/files/{name}", s.serveUpload)
	if s.webFS != nil {
		r.Handle("/assets/*", http.StripPrefix("/", http.FileServer(http.FS(s.webFS))))
		r.Get("/", s.serveHTML("student.html"))
		r.Get("/admin", s.serveHTML("admin.html"))
		r.Get("/admin/*", s.serveHTML("admin.html"))
		r.Get("/favicon.ico", s.serveFavicon)
	}
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			fail(w, http.StatusNotFound, 40400, "接口不存在")
			return
		}
		if s.webFS != nil {
			s.serveHTML("student.html")(w, r)
			return
		}
		http.NotFound(w, r)
	})

	s.handler = r
}

// ---------- 响应助手 ----------

type apiResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func writeJSON(w http.ResponseWriter, status, code int, msg string, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(apiResp{Code: code, Message: msg, Data: data})
}

func ok(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, 0, "ok", data)
}

func fail(w http.ResponseWriter, status, code int, msg string) {
	writeJSON(w, status, code, msg, nil)
}

func (s *Server) internalError(w http.ResponseWriter, err error) {
	s.svc.LogError("http handler error: %v", err)
	fail(w, http.StatusInternalServerError, 50000, "服务器内部错误")
}

// ---------- 请求助手 ----------

func readJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 10<<20))
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("请求体为空")
		}
		return errors.New("请求数据格式错误")
	}
	return nil
}

func readJSONOptional(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 10<<20))
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return errors.New("请求数据格式错误")
	}
	return nil
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func setCookie(w http.ResponseWriter, name, value, path string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearCookie(w http.ResponseWriter, name, path string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: path, MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// ---------- 中间件 ----------

// originCheck 对所有写请求校验 Origin，防跨站请求。
func (s *Server) originCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			host := strings.TrimPrefix(strings.TrimPrefix(origin, "http://"), "https://")
			if host != r.Host {
				fail(w, http.StatusForbidden, 40300, "跨站请求被拒绝")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireStudent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(studentCookie)
		if err != nil || c.Value == "" {
			fail(w, http.StatusUnauthorized, 40100, "请先登录")
			return
		}
		subject, examSessionID, valid := s.svc.GetSession("student", c.Value)
		if !valid {
			fail(w, http.StatusUnauthorized, 40101, "你的账号已在其他设备登录，请重新登录")
			return
		}
		if err := s.svc.ValidateStudentSession(subject, examSessionID, clientIP(r)); err != nil {
			s.svc.DeleteSession("student", c.Value)
			fail(w, http.StatusUnauthorized, 40101, err.Error())
			return
		}
		// 内网心跳：学生页轮询状态时顺带刷新最近活跃时间
		s.svc.TouchSession("student", c.Value)
		ctx := context.WithValue(r.Context(), ctxSubject, subject)
		ctx = context.WithValue(ctx, ctxToken, c.Value)
		ctx = context.WithValue(ctx, ctxExamSession, examSessionID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(adminCookie)
		if err != nil || c.Value == "" {
			fail(w, http.StatusUnauthorized, 40100, "请先登录")
			return
		}
		subject, _, valid := s.svc.GetSession("admin", c.Value)
		if !valid {
			fail(w, http.StatusUnauthorized, 40101, "登录已过期或账号已在其他设备登录，请重新登录")
			return
		}
		// CSRF 双提交：写请求必须带 X-CSRF-Token，其值由会话 token 派生
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if r.Header.Get("X-CSRF-Token") != auth.CSRFForToken(c.Value) {
				fail(w, http.StatusForbidden, 40301, "CSRF 校验失败，请刷新页面重试")
				return
			}
		}
		mustChange, exists := s.svc.GetAdmin(subject)
		if !exists {
			fail(w, http.StatusUnauthorized, 40100, "账号不存在")
			return
		}
		if mustChange {
			p := r.URL.Path
			if p != "/api/admin/me" && p != "/api/admin/password" && p != "/api/admin/logout" {
				fail(w, http.StatusForbidden, 40901, "请先修改初始密码")
				return
			}
		}
		ctx := context.WithValue(r.Context(), ctxSubject, subject)
		ctx = context.WithValue(ctx, ctxToken, c.Value)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func subjectOf(r *http.Request) string {
	v, _ := r.Context().Value(ctxSubject).(string)
	return v
}

func tokenOf(r *http.Request) string {
	v, _ := r.Context().Value(ctxToken).(string)
	return v
}

func examSessionIDOf(r *http.Request) string {
	v, _ := r.Context().Value(ctxExamSession).(string)
	return v
}

// ---------- 静态资源 ----------

func (s *Server) serveHTML(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := fs.ReadFile(s.webFS, name)
		if err != nil {
			http.Error(w, "页面资源缺失，请先构建前端", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(data)
	}
}

func (s *Server) serveFavicon(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(s.webFS, "favicon.ico")
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "image/x-icon")
	_, _ = w.Write(data)
}

func (s *Server) serveUpload(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	path, okPath := s.svc.UploadFilePath(name)
	if !okPath {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, path)
}

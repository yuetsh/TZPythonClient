package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"tzpython/internal/grader"
	"tzpython/internal/model"
)

type aiJob struct {
	SubmissionID int64
	QuestionID   string
	Revision     int
}

func (s *Service) enqueueAI(j aiJob) {
	select {
	case s.aiCh <- j:
	default:
		s.logf("AI 队列已满，跳过 sub=%d q=%s（将保持待人工阅卷）", j.SubmissionID, j.QuestionID)
	}
}

func (s *Service) aiWorker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.stopCh:
			return
		case job := <-s.aiCh:
			s.processAI(job)
		}
	}
}

func (s *Service) processAI(job aiJob) {
	cfg := s.getAIConfig()
	if !cfg.Enabled || strings.TrimSpace(cfg.APIKey) == "" {
		return
	}
	s.mu.Lock()
	var rev int
	var subStatus string
	if err := s.db.QueryRow(`SELECT revision, status FROM submissions WHERE id=?`, job.SubmissionID).Scan(&rev, &subStatus); err != nil || subStatus != "submitted" || rev != job.Revision {
		s.mu.Unlock()
		return
	}
	var st string
	if err := s.db.QueryRow(`SELECT status FROM submission_scores WHERE submission_id=? AND question_id=?`, job.SubmissionID, job.QuestionID).Scan(&st); err != nil || st != "pending_grade" {
		s.mu.Unlock()
		return
	}
	var paperJSON, answersJSON string
	if err := s.db.QueryRow(`SELECT e.paper_json, s.answers_json FROM submissions s JOIN exams e ON e.id=s.exam_id WHERE s.id=?`, job.SubmissionID).
		Scan(&paperJSON, &answersJSON); err != nil {
		s.mu.Unlock()
		return
	}
	paper, perr := model.ParsePaper(paperJSON)
	if perr != nil {
		s.mu.Unlock()
		return
	}
	q := s.findQuestion(paper, job.QuestionID)
	if q == nil || q.Type != "program" {
		s.mu.Unlock()
		return
	}
	var ans studentAnswerProgram
	var all map[string]json.RawMessage
	if json.Unmarshal([]byte(answersJSON), &all) == nil {
		_ = json.Unmarshal(all[q.ID], &ans)
	}
	var stdout, stderr string
	_ = s.db.QueryRow(`SELECT COALESCE(stdout,''), COALESCE(stderr,'') FROM program_runs WHERE submission_id=? AND question_id=?`, job.SubmissionID, job.QuestionID).Scan(&stdout, &stderr)
	_, _ = s.db.Exec(`UPDATE submission_scores SET status='ai_pending', ai_error='', updated_at=? WHERE submission_id=? AND question_id=?`, nowStr(), job.SubmissionID, job.QuestionID)
	s.recomputeLocked(job.SubmissionID, paper)
	s.mu.Unlock()

	req := grader.Request{
		Stem:      StripHTML(q.Stem),
		Reference: q.Reference,
		RunInput:  q.RunInput,
		Code:      ans.Code,
		Stdout:    stdout,
		Stderr:    stderr,
		MaxScore:  q.Score,
		HasImage:  strings.Contains(q.Stem, "<img"),
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.Normalized().TimeoutMS+5000)*time.Millisecond)
	res, gerr := grader.Grade(ctx, cfg, req)
	cancel()

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.QueryRow(`SELECT revision, status FROM submissions WHERE id=?`, job.SubmissionID).Scan(&rev, &subStatus); err != nil || subStatus != "submitted" || rev != job.Revision {
		return
	}
	if err := s.db.QueryRow(`SELECT status FROM submission_scores WHERE submission_id=? AND question_id=?`, job.SubmissionID, job.QuestionID).Scan(&st); err != nil || st != "ai_pending" {
		return
	}
	now := nowStr()
	if gerr != nil {
		msg := gerr.Error()
		if len(msg) > 500 {
			msg = msg[:500]
		}
		_, _ = s.db.Exec(`UPDATE submission_scores SET status='pending_grade', ai_error=?, updated_at=? WHERE submission_id=? AND question_id=?`,
			msg, now, job.SubmissionID, job.QuestionID)
		s.recomputeLocked(job.SubmissionID, paper)
		s.Audit("ai", "ai_grade_failed", fmt.Sprintf("sub=%d q=%s err=%s", job.SubmissionID, job.QuestionID, msg))
		return
	}
	newStatus := "ai_suggested"
	if cfg.AutoApply {
		newStatus = "graded"
	}
	_, _ = s.db.Exec(`UPDATE submission_scores SET score=?, status=?, source='ai', comment=?, model=?, ai_error='', updated_at=?
		WHERE submission_id=? AND question_id=?`, res.Score, newStatus, res.Comment, res.Model, now, job.SubmissionID, job.QuestionID)
	s.recomputeLocked(job.SubmissionID, paper)
	s.Audit("ai", "ai_grade", fmt.Sprintf("sub=%d q=%s score=%g model=%s", job.SubmissionID, job.QuestionID, res.Score, res.Model))
}

// ---------- AI 配置 ----------

func (s *Service) getAIConfig() grader.Config {
	var c grader.Config
	if !s.getJSON(settingAI, &c) {
		c = grader.Config{}
	}
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if c.BaseURL == "" {
		c.BaseURL = grader.DefaultBaseURL
	}
	c.Model = strings.TrimSpace(c.Model)
	if c.Model == "" {
		c.Model = grader.DefaultModel
	}
	if c.TimeoutMS <= 0 {
		c.TimeoutMS = 30000
	}
	if c.MaxConcurrency <= 0 {
		c.MaxConcurrency = 2
	}
	return c
}

type AIConfigView struct {
	Enabled        bool   `json:"enabled"`
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	TimeoutMS      int    `json:"timeout_ms"`
	MaxConcurrency int    `json:"max_concurrency"`
	AutoApply      bool   `json:"auto_apply"`
	HasKey         bool   `json:"has_key"`
	APIKeyMasked   string `json:"api_key_masked"`
}

type AIInput struct {
	Enabled        bool   `json:"enabled"`
	APIKey         string `json:"api_key"` // 为空表示保持原 Key 不变
	ClearKey       bool   `json:"clear_key"`
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	TimeoutMS      int    `json:"timeout_ms"`
	MaxConcurrency int    `json:"max_concurrency"`
	AutoApply      bool   `json:"auto_apply"`
}

func maskKey(k string) string {
	if k == "" {
		return ""
	}
	if len(k) <= 8 {
		return "********"
	}
	return k[:4] + "********" + k[len(k)-4:]
}

func (s *Service) GetAIConfigView() AIConfigView {
	c := s.getAIConfig()
	view := AIConfigView{
		Enabled:        c.Enabled,
		BaseURL:        c.BaseURL,
		Model:          c.Model,
		TimeoutMS:      c.TimeoutMS,
		MaxConcurrency: c.MaxConcurrency,
		AutoApply:      c.AutoApply,
		HasKey:         c.APIKey != "",
	}
	if c.APIKey != "" {
		view.APIKeyMasked = maskKey(c.APIKey)
	}
	return view
}

func (s *Service) SaveAIConfig(in AIInput, actor string) error {
	cur := s.getAIConfig()
	cfg := grader.Config{
		Enabled:        in.Enabled,
		APIKey:         cur.APIKey,
		BaseURL:        strings.TrimSpace(in.BaseURL),
		Model:          strings.TrimSpace(in.Model),
		TimeoutMS:      in.TimeoutMS,
		MaxConcurrency: in.MaxConcurrency,
		AutoApply:      in.AutoApply,
	}
	if in.ClearKey {
		cfg.APIKey = ""
	} else if strings.TrimSpace(in.APIKey) != "" {
		cfg.APIKey = strings.TrimSpace(in.APIKey)
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = grader.DefaultBaseURL
	}
	if cfg.Model == "" {
		cfg.Model = grader.DefaultModel
	}
	if cfg.TimeoutMS < 3000 {
		cfg.TimeoutMS = 30000
	}
	if cfg.TimeoutMS > 120000 {
		cfg.TimeoutMS = 120000
	}
	if cfg.MaxConcurrency < 1 {
		cfg.MaxConcurrency = 2
	}
	if cfg.MaxConcurrency > 8 {
		cfg.MaxConcurrency = 8
	}
	if err := s.setJSON(settingAI, cfg); err != nil {
		return err
	}
	s.Audit(actor, "ai_config_save", fmt.Sprintf("enabled=%v model=%s", cfg.Enabled, cfg.Model))
	return nil
}

func (s *Service) TestAI(ctx context.Context) error {
	cfg := s.getAIConfig()
	return grader.Test(ctx, cfg)
}

package service

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tzpython/internal/model"
)

func (s *Service) resolveExportExamID(examID string) (string, error) {
	if examID != "" {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM exams WHERE id=?`, examID).Scan(&n); err != nil || n == 0 {
			return "", errNotFound
		}
		return examID, nil
	}
	if cur := s.CurrentExam(); cur != nil {
		return cur.ID, nil
	}
	var id string
	if err := s.db.QueryRow(`SELECT exam_id FROM submissions ORDER BY id DESC LIMIT 1`).Scan(&id); err == nil {
		return id, nil
	}
	return "", errors.New("暂无可导出的考试")
}

// ExportJSON 导出某场考试全部已提交记录（格式同 8.2 上报 records 数组）。
func (s *Service) ExportJSON(examID string) ([]byte, error) {
	id, err := s.resolveExportExamID(examID)
	if err != nil {
		return nil, err
	}
	cfg := s.GetReportConfig()
	records, _, err := s.buildReportRecords(id, "", cfg, false)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(records, "", "  ")
}

func formatAnswer(q model.Question, raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	switch q.Type {
	case "single":
		var a studentAnswerChoice
		if json.Unmarshal(raw, &a) == nil {
			return a.Choice
		}
	case "multiple":
		var a studentAnswerChoices
		if json.Unmarshal(raw, &a) == nil {
			return strings.Join(a.Choices, "")
		}
	case "judge":
		var a studentAnswerBool
		if json.Unmarshal(raw, &a) == nil && a.Bool != nil {
			if *a.Bool {
				return "对"
			}
			return "错"
		}
	case "blank":
		var a studentAnswerBlanks
		if json.Unmarshal(raw, &a) == nil {
			return strings.Join(a.Blanks, " | ")
		}
	case "program":
		var a studentAnswerProgram
		if json.Unmarshal(raw, &a) == nil {
			return a.Code
		}
	}
	return ""
}

// ExportCSV 导出成绩 CSV（UTF-8 BOM，Excel 可直接打开）。
func (s *Service) ExportCSV(examID string) ([]byte, error) {
	id, err := s.resolveExportExamID(examID)
	if err != nil {
		return nil, err
	}
	exam, err := s.loadExam(id)
	if err != nil {
		return nil, err
	}
	type row struct {
		id                                                                  int64
		examNo, school, name, className, roomName, sessionName, submittedAt string
		gradingStatus                                                       string
		answers                                                             string
		revision                                                            int
		total, obj, prog                                                    *float64
		synced                                                              int
	}
	rows, err := s.db.Query(`SELECT s.id, s.exam_no, COALESCE(st.school,''), COALESCE(st.name,''), COALESCE(c.name,''), COALESCE(r.name,''),
		COALESCE(es.name,''), COALESCE(s.submitted_at,''), s.grading_status, s.answers_json, s.revision, s.total_score, s.objective_score, s.program_score, s.synced
		FROM submissions s
		LEFT JOIN exam_sessions es ON es.id=s.session_id
		LEFT JOIN students st ON st.exam_no=s.exam_no
		LEFT JOIN classes c ON c.id=st.class_id
		LEFT JOIN rooms r ON r.id=st.room_id
		WHERE s.exam_id=? AND s.status='submitted' ORDER BY s.exam_no`, id)
	if err != nil {
		return nil, err
	}
	var list []row
	for rows.Next() {
		var r row
		var total, obj, prog sql.NullFloat64
		if err := rows.Scan(&r.id, &r.examNo, &r.school, &r.name, &r.className, &r.roomName, &r.sessionName, &r.submittedAt, &r.gradingStatus,
			&r.answers, &r.revision, &total, &obj, &prog, &r.synced); err != nil {
			rows.Close()
			return nil, err
		}
		r.total, r.obj, r.prog = nullFloat(total), nullFloat(obj), nullFloat(prog)
		list = append(list, r)
	}
	rows.Close()

	var buf bytes.Buffer
	buf.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&buf)
	header := []string{"学校", "班级", "姓名", "准考证号", "机房", "场次", "提交时间", "版本", "总分", "客观题得分", "程序题得分", "判分状态", "上报状态"}
	if exam.Paper != nil {
		for _, q := range exam.Paper.Questions {
			header = append(header, q.ID+"_得分", q.ID+"_作答")
		}
	}
	_ = w.Write(header)
	fmtScore := func(p *float64) string {
		if p == nil {
			return ""
		}
		return fmt.Sprintf("%g", *p)
	}
	for _, r := range list {
		synced := "未上报"
		if r.synced == 1 {
			synced = "已上报"
		}
		rec := []string{r.school, r.className, r.name, r.examNo, r.roomName, r.sessionName, r.submittedAt, fmt.Sprintf("%d", r.revision),
			fmtScore(r.total), fmtScore(r.obj), fmtScore(r.prog), r.gradingStatus, synced}
		scoreMap := map[string]ScoreRow{}
		for _, sc := range s.loadScores(r.id) {
			scoreMap[sc.QuestionID] = sc
		}
		answers := map[string]json.RawMessage{}
		_ = json.Unmarshal([]byte(r.answers), &answers)
		if exam.Paper != nil {
			for _, q := range exam.Paper.Questions {
				var sp *float64
				if sc, ok := scoreMap[q.ID]; ok {
					sp = sc.Score
				}
				value := fmtScore(sp)
				if q.Scoring == "void" {
					value = "作废"
				}
				rec = append(rec, value, formatAnswer(q, answers[q.ID]))
			}
		}
		_ = w.Write(rec)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Backup 使用 VACUUM INTO 备份数据库到数据目录。
func (s *Service) Backup() (string, error) {
	name := "backup-" + time.Now().Format("20060102-150405") + ".db"
	path := filepath.Join(s.dataDir, name)
	esc := strings.ReplaceAll(path, "'", "''")
	if _, err := s.db.Exec(`VACUUM INTO '` + esc + `'`); err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	return path, nil
}

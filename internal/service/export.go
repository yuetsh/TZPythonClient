package service

import (
	"bytes"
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

// ExportCSV 按管理台当前筛选条件导出，未提交的考生只展示身份和状态。
func (s *Service) ExportCSV(examID, sessionID, status, q string) ([]byte, error) {
	if (status == "all" || status == "unsubmitted") && examID == "" && sessionID == "" {
		return nil, errors.New("请先选择考试或场次")
	}
	list, err := s.listSubmissions(examID, sessionID, status, q, true)
	if err != nil {
		return nil, err
	}

	// 跨考试导出按题号合并表头，每份试卷仍使用自己的题型解析答案。
	exams := map[string]*Exam{}
	columns := map[string]int{}
	header := []string{"学校", "班级", "姓名", "准考证号", "机房", "场次", "提交时间", "版本", "总分", "客观题得分", "程序题得分", "判分状态", "上报状态", "考试", "考生状态"}
	baseColumns := len(header)
	for _, row := range list {
		if exams[row.ExamID] != nil {
			continue
		}
		exam, err := s.loadExam(row.ExamID)
		if err != nil {
			return nil, err
		}
		exams[row.ExamID] = exam
		for _, question := range exam.Paper.Questions {
			id := question.ID
			if _, ok := columns[id]; !ok {
				columns[id] = len(header)
				header = append(header, id+"_得分", id+"_作答")
			}
		}
	}
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	if err := w.Write(csvTextRow(header)); err != nil {
		return nil, err
	}
	labels := map[string]string{"submitted": "已提交", "draft": "作答中", "draft_offline": "已退出（有草稿）", "absent": "缺考", "disabled": "已禁用", "deleted": "已删除", "online": "已登录未作答", "unsubmitted": "未登录未作答"}
	for _, r := range list {
		exam := exams[r.ExamID]
		rec := make([]string, len(header))
		copy(rec, []string{r.school, r.ClassName, r.Name, r.ExamNo, r.RoomName, r.SessionName})
		rec[baseColumns-2], rec[baseColumns-1] = exam.Title, labels[r.Status]
		if r.Status == "submitted" {
			synced := "未上报"
			if r.Synced {
				synced = "已上报"
			}
			copy(rec[6:], []string{r.SubmittedAt, fmt.Sprint(r.Revision), csvScore(r.TotalScore), csvScore(r.ObjectiveScore), csvScore(r.ProgramScore), r.GradingStatus, synced})
			answers := map[string]json.RawMessage{}
			if err := json.Unmarshal([]byte(r.answersJSON), &answers); err != nil {
				return nil, err
			}
			scores := map[string]*float64{}
			for _, sc := range s.loadScores(r.ID) {
				scores[sc.QuestionID] = sc.Score
			}
			for _, question := range exam.Paper.Questions {
				col := columns[question.ID]
				rec[col] = csvScore(scores[question.ID])
				rec[col+1] = formatAnswer(question, answers[question.ID])
			}
		}
		if err := w.Write(csvTextRow(rec)); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func csvScore(score *float64) string {
	if score == nil {
		return ""
	}
	return fmt.Sprintf("%g", *score)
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

// csvTextRow 避免表格软件把姓名、题号或作答等文本解释为公式。只处理导出副本。
func csvTextRow(row []string) []string {
	for i, v := range row {
		text := strings.TrimSpace(v)
		if len(text) > 0 && strings.ContainsAny(text[:1], "=+-@") {
			row[i] = "'" + v
		}
	}
	return row
}

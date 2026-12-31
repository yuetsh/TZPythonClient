package service

import (
	"encoding/json"
	"testing"

	"tzpython/internal/model"
)

func TestGradeObjectiveUsesQuestionScoreFromData(t *testing.T) {
	// 分值完全来自题目数据，与题型默认值无关
	q := model.Question{Type: "single", Score: 3.5, Answer: json.RawMessage(`["A"]`)}
	if got := GradeObjective(q, json.RawMessage(`{"choice":"A"}`), true); got != 3.5 {
		t.Fatalf("single score should be 3.5 from data, got %v", got)
	}
	if got := GradeObjective(q, json.RawMessage(`{"choice":"B"}`), true); got != 0 {
		t.Fatalf("wrong single answer should be 0, got %v", got)
	}

	qm := model.Question{Type: "multiple", Score: 7, Answer: json.RawMessage(`["A","C"]`)}
	if got := GradeObjective(qm, json.RawMessage(`{"choices":["A"]}`), true); got != 3.5 {
		t.Fatalf("partial multiple should be half of question score 7, got %v", got)
	}
	if got := GradeObjective(qm, json.RawMessage(`{"choices":["A","C"]}`), true); got != 7 {
		t.Fatalf("full multiple should be question score 7, got %v", got)
	}

	qb := model.Question{Type: "blank", Score: 11, Blanks: []model.BlankSpec{{Accept: []string{"1"}}, {Accept: []string{"2"}}}}
	if got := GradeObjective(qb, json.RawMessage(`{"blanks":["1","2"]}`), true); got != 11 {
		t.Fatalf("both blanks should total question score 11, got %v", got)
	}
	if got := GradeObjective(qb, json.RawMessage(`{"blanks":["1","x"]}`), true); got != 5.5 {
		t.Fatalf("one of two blanks should be 5.5, got %v", got)
	}
}

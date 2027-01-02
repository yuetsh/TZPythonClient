package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPythonStatusDuringStartup(t *testing.T) {
	s, _ := newSessionTestService(t)
	check := func(initializing, ready bool, reason string) {
		t.Helper()
		raw, err := json.Marshal(s.Info("test"))
		if err != nil {
			t.Fatal(err)
		}
		var info struct {
			Initializing bool   `json:"python_initializing"`
			OK           bool   `json:"python_ok"`
			Error        string `json:"python_error"`
		}
		if err := json.Unmarshal(raw, &info); err != nil {
			t.Fatal(err)
		}
		if info.Initializing != initializing || info.OK != ready || info.Error != reason {
			t.Errorf("unexpected Python status: %+v", info)
		}
	}
	check(true, false, "")
	s.SetPython("", errors.New("init failed"))
	check(false, false, "init failed")
	s.SetPython("CPython", nil)
	check(false, true, "")
}

func TestStartHandlesTrialAndPendingGrading(t *testing.T) {
	seed := newRunTestService(t)
	id := seed.CurrentSession().ID
	if _, _, err := seed.StudentSubmit("S001", id, map[string]json.RawMessage{"q1": json.RawMessage(`{"code":"print(7)"}`)}, "", ""); err != nil {
		t.Fatal(err)
	}
	// 模拟带有待判题目的服务重启，不预先调用 RefreshPython。
	s := New(seed.db, seed.dataDir, "test", nil)
	s.Start()
	defer s.Stop()
	deadline := time.Now().Add(30 * time.Second)
	for {
		var status string
		if err := s.db.QueryRow("SELECT status FROM submission_scores WHERE question_id='q1'").Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status == "graded" {
			break
		}
		if status != "pending_run" || time.Now().After(deadline) {
			t.Fatalf("pending grade on restart: %s", status)
		}
		time.Sleep(10 * time.Millisecond)
	}
	trial := newRunTestService(t)
	s2 := New(trial.db, trial.dataDir, "test", nil)
	s2.Start()
	defer s2.Stop()
	res, err := s2.RunStudentCode("S001", trial.CurrentSession().ID, "q1", "print(7)", nil, "")
	if err != nil || res.Status != "success" || strings.TrimSpace(res.Stdout) != "7" {
		t.Fatalf("trial at startup: %+v %v", res, err)
	}
}

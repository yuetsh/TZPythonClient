package service

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCSVTextRow(t *testing.T) {
	got := csvTextRow([]string{"00123", "张三", "=1+1", " +1", "-1", "\t@name", "print(1)", ""})
	for i, want := range []string{"00123", "张三", "'=1+1", "' +1", "'-1", "'\t@name", "print(1)", ""} {
		if got[i] != want {
			t.Errorf("cell %d = %q, want %q", i, got[i], want)
		}
	}
}

func TestExportCSVFilters(t *testing.T) {
	svc, room := newSessionTestService(t)
	exam := newTestExam(t, svc, "期中")
	other := newTestExam(t, svc, "期末")
	now := time.Now().UTC()
	session := func(id, name, r string, nos ...string) string {
		t.Helper()
		ss, err := svc.CreateExamSession(SessionInput{ExamID: id, RoomID: room(r), Name: name, StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(time.Hour)), StudentExamNos: nos}, "admin")
		if err != nil {
			t.Fatal(err)
		}
		return ss.ID
	}
	a := session(exam.ID, "第一场", "303", "S001", "S002")
	b := session(other.ID, "第二场", "304", "S003")
	answer := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}
	for no, id := range map[string]string{"S001": a, "S003": b} {
		if _, _, err := svc.StudentSubmit(no, id, answer, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.SaveDraftSequence("S002", a, answer, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.db.Exec("UPDATE submissions SET grading_status='waiting_answers' WHERE exam_no='S003'"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ exam, session, status, q, nos string }{
		{"", "", "", "", "S001,S003"},
		{exam.ID, a, "graded", " 张 ", "S001"},
		{exam.ID, b, "", "", ""},
		{"", b, "pending", "003", "S003"},
		{"", a, "pending", "", ""},
		{"", "", "waiting_answers", "", "S003"},
		{exam.ID, "", "all", "", "S001,S002"},
		{"", a, "unsubmitted", "李四", "S002"},
		{exam.ID, "", "all", "王五", ""},
	} {
		t.Run(tc.status+tc.q, func(t *testing.T) {
			data, err := svc.ExportCSV(tc.exam, tc.session, tc.status, tc.q)
			if err != nil {
				t.Fatal(err)
			}
			rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			cols := map[string]int{}
			for i, name := range rows[0] {
				cols[name] = i
			}
			var got []string
			for _, row := range rows[1:] {
				no := row[cols["准考证号"]]
				got = append(got, no)
				if no == "S002" {
					if row[cols["考生状态"]] == "" || row[cols["总分"]] != "" || row[cols["q1_作答"]] != "" || row[cols["上报状态"]] != "" {
						t.Fatalf("draft: %v", row)
					}
				} else if row[cols["q1_作答"]] != "对" || row[cols["考试"]] == "" {
					t.Fatalf("submission: %v", row)
				}
			}
			if strings.Join(got, ",") != tc.nos {
				t.Fatalf("got %v, want %s", got, tc.nos)
			}
		})
	}
}

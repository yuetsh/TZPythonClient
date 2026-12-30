package service

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestCheckNetwork(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	svc := New(db, dir, "test", nil)
	if err := svc.SaveAIConfig(AIInput{Enabled: true, APIKey: "k", BaseURL: srv.URL}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveReportConfig(ReportConfig{Enabled: true, URL: srv.URL + "/api/report", School: "s", RoomName: "r", TeacherName: "t"}, "admin"); err != nil {
		t.Fatal(err)
	}
	st := svc.CheckNetwork()
	if !st.Online || len(st.Targets) != 2 {
		t.Fatalf("status = %+v", st)
	}
	for _, tg := range st.Targets {
		if !tg.OK {
			t.Fatalf("target not ok: %+v", tg)
		}
	}

	// 不可达地址
	srv.Close()
	st = svc.CheckNetwork()
	if st.Online {
		t.Fatalf("expected offline: %+v", st)
	}
}

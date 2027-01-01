package service

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func newAdminTestService(t *testing.T) (*Service, func(string, ...any) error) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	svc := New(db, dir, "test", nil)
	return svc, func(q string, args ...any) error {
		_, err := db.Exec(q, args...)
		return err
	}
}

func TestAdminUsernameAndPasswordCaseInsensitive(t *testing.T) {
	svc, exec := newAdminTestService(t)
	if err := exec(`INSERT INTO admins(username,password_hash,must_change) VALUES(?,?,0)`, "Admin", "x"); err != nil {
		t.Fatal(err)
	}
	created, errs, err := svc.CreateAdmins([]AdminAccountInput{{Username: "Teacher01"}}, "admin")
	if err != nil || len(errs) != 0 || len(created) != 1 {
		t.Fatalf("create: created=%v errs=%v err=%v", created, errs, err)
	}
	if !regexp.MustCompile(`^TA[0-9]{4}$`).MatchString(created[0].Password) {
		t.Fatalf("generated password %q is not TA+4 digits", created[0].Password)
	}
	_, errs, _ = svc.CreateAdmins([]AdminAccountInput{{Username: "teacher01"}}, "admin")
	if len(errs) != 1 || !strings.Contains(errs[0], "已存在") {
		t.Fatalf("duplicate username differing in case should be rejected, errs=%v", errs)
	}
	if _, _, err := svc.AdminLogin("TEACHER01", strings.ToLower(created[0].Password), "127.0.0.1"); err != nil {
		t.Fatalf("case-insensitive login should succeed: %v", err)
	}
	if _, err := svc.ResetAdminAccountPassword("admin", "teacher01", "NewPass1"); err != nil {
		t.Fatalf("case-insensitive reset should succeed: %v", err)
	}
	if _, _, err := svc.AdminLogin("teacher01", "newpass1", "127.0.0.1"); err != nil {
		t.Fatalf("new password should be case-insensitive: %v", err)
	}
	if err := svc.DeleteAdmin("admin", "TEACHER01"); err != nil {
		t.Fatalf("case-insensitive delete should succeed: %v", err)
	}
}

package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tzpython/internal/auth"
)

const DefaultAdminUser = "admin"

// NeedsSetup 是否尚未创建任何管理员账号（需要在教师机本机完成首次初始化）。
func (s *Service) NeedsSetup() (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM admins`).Scan(&n); err != nil {
		return false, err
	}
	return n == 0, nil
}

// SetupAdmin 首次初始化管理员账号（仅在没有任何管理员时允许），成功后直接创建登录会话并返回 token。
func (s *Service) SetupAdmin(username, password string) (token string, err error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return "", errors.New("请填写用户名（建议填写真实姓名）")
	}
	if !adminUsernameRe.MatchString(username) {
		return "", errors.New("用户名需为 2-32 位中文、字母、数字、下划线、点或短横线")
	}
	if len(password) < 6 {
		return "", errors.New("密码至少 6 位")
	}
	if len(password) > 128 {
		return "", errors.New("密码过长")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	var n int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM admins`).Scan(&n); err != nil {
		s.mu.Unlock()
		return "", err
	}
	if n > 0 {
		s.mu.Unlock()
		return "", errors.New("管理员账号已初始化，请直接登录")
	}
	_, err = s.db.Exec(`INSERT INTO admins(username, password_hash, must_change) VALUES(?,?,0)`, username, hash)
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	_ = os.Remove(filepath.Join(s.dataDir, "initial_admin_password.txt"))
	s.Audit(username, "admin_setup", "")
	token, err = s.CreateSession("admin", username, "", 12*time.Hour)
	if err != nil {
		return "", err
	}
	return token, nil
}

// RecoverAdmin 本机找回管理员密码：把首个管理员账号（首次初始化创建的主账号）重置为指定密码，
// 踢掉其旧会话，返回账号名与新的登录 token。其他教师账号不受影响。
func (s *Service) RecoverAdmin(password string) (username, token string, err error) {
	if len(password) < 6 {
		return "", "", errors.New("密码至少 6 位")
	}
	if len(password) > 128 {
		return "", "", errors.New("密码过长")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return "", "", err
	}
	s.mu.Lock()
	var dbUser string
	qerr := s.db.QueryRow(`SELECT username FROM admins ORDER BY rowid LIMIT 1`).Scan(&dbUser)
	if qerr != nil {
		s.mu.Unlock()
		return "", "", errors.New("尚未初始化管理员账号，请先完成首次设置")
	}
	_, err = s.db.Exec(`UPDATE admins SET password_hash=?, must_change=0 WHERE username=?`, hash, dbUser)
	if err == nil {
		_, _ = s.db.Exec(`DELETE FROM sessions WHERE kind='admin' AND subject=? COLLATE NOCASE`, dbUser)
	}
	s.mu.Unlock()
	if err != nil {
		return "", "", err
	}
	_ = os.Remove(filepath.Join(s.dataDir, "initial_admin_password.txt"))
	s.Audit(dbUser, "admin_recover_local", "")
	token, err = s.CreateSession("admin", dbUser, "", 12*time.Hour)
	if err != nil {
		return "", "", err
	}
	return dbUser, token, nil
}

func (s *Service) AdminLogin(username, password, ip string) (token string, mustChange bool, err error) {
	username = strings.TrimSpace(username)
	key := "au:" + strings.ToLower(username)
	if s.isLocked(key) {
		return "", false, errors.New("尝试次数过多，请 5 分钟后再试")
	}
	var dbUser, hash string
	var must int
	err = s.db.QueryRow(`SELECT username, password_hash, must_change FROM admins WHERE username=? COLLATE NOCASE`, username).Scan(&dbUser, &hash, &must)
	if err != nil || !auth.CheckPassword(hash, password) {
		s.recordFail(key)
		return "", false, errors.New("用户名或密码错误")
	}
	s.clearFails(key)
	token, err = s.CreateSession("admin", dbUser, "", 12*time.Hour)
	if err != nil {
		return "", false, err
	}
	s.Audit(dbUser, "admin_login", "ip="+ip)
	return token, must == 1, nil
}

func (s *Service) GetAdmin(username string) (mustChange bool, ok bool) {
	var must int
	if err := s.db.QueryRow(`SELECT must_change FROM admins WHERE username=? COLLATE NOCASE`, username).Scan(&must); err != nil {
		return false, false
	}
	return must == 1, true
}

func (s *Service) ChangeAdminPassword(username, oldPw, newPw string) error {
	if len(newPw) < 6 {
		return errors.New("新密码至少 6 位")
	}
	var dbUser, hash string
	if err := s.db.QueryRow(`SELECT username, password_hash FROM admins WHERE username=? COLLATE NOCASE`, username).Scan(&dbUser, &hash); err != nil {
		return errNotFound
	}
	if !auth.CheckPassword(hash, oldPw) {
		return errors.New("原密码错误")
	}
	nh, err := auth.HashPassword(newPw)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE admins SET password_hash=?, must_change=0 WHERE username=?`, nh, dbUser); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(s.dataDir, "initial_admin_password.txt"))
	s.Audit(dbUser, "admin_change_password", "")
	return nil
}

// ResetAdminPassword 重置首个管理员账号（首次初始化创建的主账号）的密码并返回账号名与新的随机密码
// （忘记密码时由教师机命令行触发）。其他教师账号不受影响。
func (s *Service) ResetAdminPassword() (username, password string, err error) {
	var dbUser string
	if err := s.db.QueryRow(`SELECT username FROM admins ORDER BY rowid LIMIT 1`).Scan(&dbUser); err != nil {
		return "", "", errors.New("尚未初始化管理员账号，请打开管理台完成首次设置")
	}
	pw := auth.RandomTeacherPassword()
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return "", "", err
	}
	if _, err := s.db.Exec(`UPDATE admins SET password_hash=?, must_change=1 WHERE username=?`, hash, dbUser); err != nil {
		return "", "", err
	}
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE kind='admin' AND subject=? COLLATE NOCASE`, dbUser)
	return dbUser, pw, nil
}

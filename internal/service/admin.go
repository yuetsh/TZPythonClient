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
		username = DefaultAdminUser
	}
	if !adminUsernameRe.MatchString(username) {
		return "", errors.New("用户名需为 2-32 位字母、数字、下划线、点或短横线")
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

// RecoverAdmin 本机找回管理员密码：把默认管理员 admin 重置为指定密码（不存在则重建），
// 踢掉 admin 的旧会话，返回新的登录 token。其他教师账号不受影响。
func (s *Service) RecoverAdmin(password string) (token string, err error) {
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
	var dbUser string
	qerr := s.db.QueryRow(`SELECT username FROM admins WHERE username=? COLLATE NOCASE LIMIT 1`, DefaultAdminUser).Scan(&dbUser)
	if qerr == nil {
		_, err = s.db.Exec(`UPDATE admins SET password_hash=?, must_change=0 WHERE username=?`, hash, dbUser)
	} else {
		dbUser = DefaultAdminUser
		_, err = s.db.Exec(`INSERT INTO admins(username, password_hash, must_change) VALUES(?,?,0)`, DefaultAdminUser, hash)
	}
	if err == nil {
		_, _ = s.db.Exec(`DELETE FROM sessions WHERE kind='admin' AND subject=? COLLATE NOCASE`, dbUser)
	}
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	_ = os.Remove(filepath.Join(s.dataDir, "initial_admin_password.txt"))
	s.Audit(dbUser, "admin_recover_local", "")
	token, err = s.CreateSession("admin", dbUser, "", 12*time.Hour)
	if err != nil {
		return "", err
	}
	return token, nil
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

// ResetAdminPassword 重置默认管理员 admin 的密码并返回新的随机密码（忘记密码时由教师机命令行触发）。
// 其他教师账号不受影响。
func (s *Service) ResetAdminPassword() (string, error) {
	pw := auth.RandomTeacherPassword()
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return "", err
	}
	_, _ = s.db.Exec(`DELETE FROM admins WHERE username=? COLLATE NOCASE`, DefaultAdminUser)
	if _, err := s.db.Exec(`INSERT INTO admins(username, password_hash, must_change) VALUES(?,?,1)`, DefaultAdminUser, hash); err != nil {
		return "", err
	}
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE kind='admin' AND subject=? COLLATE NOCASE`, DefaultAdminUser)
	return pw, nil
}

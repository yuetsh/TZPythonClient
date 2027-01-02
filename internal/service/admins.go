package service

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"tzpython/internal/auth"
)

var adminUsernameRe = regexp.MustCompile(`^[\p{Han}A-Za-z0-9_.-]{2,32}$`)

// AdminInfo 教师/管理员账号信息（列表用，不含密码）。
type AdminInfo struct {
	Username   string `json:"username"`
	MustChange bool   `json:"must_change"`
}

// AdminAccountInput 批量添加教师账号的输入项。
type AdminAccountInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// AdminCredential 新建/重置后返回的账号与明文密码（仅本次响应可见）。
type AdminCredential struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// ListAdmins 列出全部教师/管理员账号。
func (s *Service) ListAdmins() ([]AdminInfo, error) {
	rows, err := s.db.Query(`SELECT username, must_change FROM admins ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AdminInfo, 0)
	for rows.Next() {
		var u string
		var must int
		if err := rows.Scan(&u, &must); err != nil {
			return nil, err
		}
		out = append(out, AdminInfo{Username: u, MustChange: must == 1})
	}
	return out, rows.Err()
}

// CreateAdmins 批量创建教师账号（密码留空自动生成）。逐条校验，返回成功列表与错误列表。
func (s *Service) CreateAdmins(accounts []AdminAccountInput, actor string) (created []AdminCredential, errs []string, err error) {
	if len(accounts) == 0 {
		return nil, nil, errors.New("没有可添加的账号")
	}
	if len(accounts) > 500 {
		return nil, nil, errors.New("单次最多添加 500 个账号")
	}
	created = make([]AdminCredential, 0, len(accounts))
	names := make([]string, 0, len(accounts))
	for i, a := range accounts {
		u := strings.TrimSpace(a.Username)
		pw := strings.TrimSpace(a.Password)
		if !adminUsernameRe.MatchString(u) {
			errs = append(errs, fmt.Sprintf("第 %d 行：用户名需为 2-32 位中文、字母、数字、下划线、点或短横线", i+1))
			continue
		}
		if pw != "" && len(pw) < 6 {
			errs = append(errs, fmt.Sprintf("第 %d 行（%s）：密码至少 6 位", i+1, u))
			continue
		}
		if pw == "" {
			pw = auth.RandomTeacherPassword()
		}
		var n int
		if e := s.db.QueryRow(`SELECT COUNT(*) FROM admins WHERE username=? COLLATE NOCASE`, u).Scan(&n); e != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行（%s）：查询失败", i+1, u))
			continue
		}
		if n > 0 {
			errs = append(errs, fmt.Sprintf("第 %d 行：用户名 %s 已存在，已跳过", i+1, u))
			continue
		}
		hash, e := auth.HashPassword(pw)
		if e != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行（%s）：密码处理失败", i+1, u))
			continue
		}
		if _, e = s.db.Exec(`INSERT INTO admins(username, password_hash, must_change) VALUES(?,?,0)`, u, hash); e != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行：用户名 %s 写入失败（可能已存在）", i+1, u))
			continue
		}
		created = append(created, AdminCredential{Username: u, Password: pw})
		names = append(names, u)
	}
	if len(names) > 0 {
		s.Audit(actor, "admin_create", "count="+itoa(len(names))+":"+strings.Join(names, ","))
	}
	return created, errs, nil
}

// DeleteAdmin 删除教师/管理员账号（不能删除自己或最后一个账号）。
func (s *Service) DeleteAdmin(actor, username string) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return errors.New("用户名不能为空")
	}
	if strings.EqualFold(username, actor) {
		return errors.New("不能删除当前登录的账号")
	}
	var dbUser string
	if err := s.db.QueryRow(`SELECT username FROM admins WHERE username=? COLLATE NOCASE`, username).Scan(&dbUser); err != nil {
		return errors.New("账号不存在")
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM admins`).Scan(&total); err != nil {
		return err
	}
	if total <= 1 {
		return errors.New("至少保留一个管理员账号")
	}
	if _, err := s.db.Exec(`DELETE FROM admins WHERE username=?`, dbUser); err != nil {
		return err
	}
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE kind='admin' AND subject=? COLLATE NOCASE`, dbUser)
	s.Audit(actor, "admin_delete", dbUser)
	return nil
}

// ResetAdminAccountPassword 重置指定教师账号的密码（密码留空自动生成），并踢掉其现有会话。
func (s *Service) ResetAdminAccountPassword(actor, username, password string) (string, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return "", errors.New("用户名不能为空")
	}
	if strings.EqualFold(username, actor) {
		return "", errors.New("请使用“修改管理员密码”修改当前登录账号的密码")
	}
	var dbUser string
	if err := s.db.QueryRow(`SELECT username FROM admins WHERE username=? COLLATE NOCASE`, username).Scan(&dbUser); err != nil {
		return "", errors.New("账号不存在")
	}
	pw := strings.TrimSpace(password)
	if pw == "" {
		pw = auth.RandomTeacherPassword()
	} else if len(pw) < 6 {
		return "", errors.New("密码至少 6 位")
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return "", err
	}
	if _, err := s.db.Exec(`UPDATE admins SET password_hash=?, must_change=0 WHERE username=?`, hash, dbUser); err != nil {
		return "", err
	}
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE kind='admin' AND subject=? COLLATE NOCASE`, dbUser)
	s.Audit(actor, "admin_reset_password", dbUser)
	return pw, nil
}

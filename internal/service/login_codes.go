package service

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func (s *Service) fetchLoginCodes(school string, nos []string, reset string, refresh bool) (map[string]string, error) {
	if s.GetReportConfig().Token == "" || school == "" || school != s.localSchool() {
		return nil, errors.New("请先绑定对应学校的机房")
	}
	raw, err := json.Marshal(map[string]any{"school": school, "exam_nos": nos, "reset": reset, "refresh": refresh})
	if err != nil {
		return nil, err
	}
	resp, err := s.centerRequestBody(http.MethodPost, "/api/rosters/login-codes", bytes.NewReader(raw), 8*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return nil, errors.New("请先升级数据中心以支持统一登录码")
	}
	var out struct {
		Code    *int
		Message string
		Data    struct{ Codes map[string]string }
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out)
	if err != nil || resp.StatusCode != 200 || out.Code == nil || *out.Code != 0 || out.Data.Codes == nil {
		return nil, fmt.Errorf("无法同步登录码（HTTP %d）%s", resp.StatusCode, out.Message)
	}
	codes := make(map[string]string, len(nos))
	for _, no := range nos {
		code, ok := out.Data.Codes[no]
		if !ok && refresh {
			continue
		}
		if _, err := hex.DecodeString(code); err != nil || len(code) != 8 {
			return nil, errors.New("数据中心返回的登录码不完整，请重新拉取名单")
		}
		codes[no] = code
	}
	return codes, nil
}

// ResetStudentLoginCode 统一码在中心重置，本地新增学生仍可离线重置。
func (s *Service) ResetStudentLoginCode(examNo string) (string, error) {
	s.codesMu.Lock()
	defer s.codesMu.Unlock()
	examNo = strings.TrimSpace(examNo)
	var school, old string
	var managed bool
	err := s.db.QueryRow(`SELECT school,login_code,login_code_center FROM students WHERE exam_no=? AND deleted_at=''`, examNo).Scan(&school, &old, &managed)
	if err == sql.ErrNoRows {
		return "", errNotFound
	}
	if err != nil {
		return "", err
	}
	code := newStudentLoginCode()
	if managed {
		codes, err := s.fetchLoginCodes(school, []string{examNo}, examNo, false)
		if err != nil {
			return "", err
		}
		code = codes[examNo]
	}
	if code == old {
		return "", errors.New("登录码未更新，请重试")
	}
	if err := s.applyLoginCodes(school, map[string]string{examNo: code}, managed); err != nil {
		return "", err
	}
	return code, nil
}

func (s *Service) applyLoginCodes(school string, codes map[string]string, managed bool) error {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for no, code := range codes {
		res, err := tx.Exec(`UPDATE students SET login_code=?,updated_at=? WHERE exam_no=? AND school=? AND login_code_center=? AND login_code<>? AND deleted_at=''`, code, nowStr(), no, school, managed, code)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			continue
		}
		if _, err = tx.Exec(`DELETE FROM sessions WHERE kind='student' AND subject=?`, no); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// 离线时使用已缓存的码，恢复连接后同步其他机房重置的码，避免登录依赖外网。
func (s *Service) syncLoginCodes() error {
	s.codesMu.Lock()
	defer s.codesMu.Unlock()
	school := s.localSchool()
	if school == "" || s.GetReportConfig().Token == "" {
		return nil
	}
	rows, err := s.db.Query(`SELECT exam_no,login_code FROM students WHERE school=? AND deleted_at='' AND login_code_center=1`, school)
	if err != nil {
		return err
	}
	defer rows.Close()
	var nos []string
	cached := map[string]string{}
	for rows.Next() {
		var no, code string
		if err := rows.Scan(&no, &code); err != nil {
			return err
		}
		nos = append(nos, no)
		cached[no] = code
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(nos) == 0 {
		return nil
	}
	codes, err := s.fetchLoginCodes(school, nos, "", true)
	if err != nil {
		return err
	}
	for no, code := range codes {
		if cached[no] == code {
			delete(codes, no)
		}
	}
	if len(codes) == 0 {
		return nil
	}
	return s.applyLoginCodes(school, codes, true)
}

func (s *Service) loginCodeLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := s.syncLoginCodes(); err != nil {
			s.logf("登录码同步失败，暂用本机缓存: %v", err)
		}
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
		}
	}
}

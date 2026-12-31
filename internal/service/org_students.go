package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"tzpython/internal/auth"
)

// OrgItem 班级/机房字典项。
type OrgItem struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Note         string `json:"note,omitempty"`
	SortOrder    int    `json:"sort_order"`
	StudentCount int    `json:"student_count"`
	CreatedAt    string `json:"created_at,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty"`
}

type Student struct {
	ExamNo    string `json:"exam_no"`
	School    string `json:"school"`
	Name      string `json:"name"`
	ClassID   string `json:"class_id"`
	ClassName string `json:"class_name"`
	RoomID    string `json:"room_id"`
	RoomName  string `json:"room_name"`
	Status    string `json:"status"`
	UpdatedAt string `json:"updated_at"`
}

type Credential struct {
	ExamNo    string `json:"exam_no"`
	School    string `json:"school"`
	Name      string `json:"name"`
	ClassName string `json:"class_name"`
	RoomName  string `json:"room_name"`
	Password  string `json:"password"`
}

// ---------- 班级 ----------

func (s *Service) ListClasses() ([]OrgItem, error) {
	rows, err := s.db.Query(`SELECT c.id, c.name, c.sort_order, c.created_at, c.updated_at,
		(SELECT COUNT(*) FROM students st WHERE st.class_id = c.id)
		FROM classes c ORDER BY c.sort_order, c.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OrgItem{}
	for rows.Next() {
		var it OrgItem
		if err := rows.Scan(&it.ID, &it.Name, &it.SortOrder, &it.CreatedAt, &it.UpdatedAt, &it.StudentCount); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Service) CreateClass(name string) (OrgItem, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return OrgItem{}, errors.New("班级名称不能为空")
	}
	now := nowStr()
	it := OrgItem{ID: "c_" + auth.RandomToken(6), Name: name, CreatedAt: now, UpdatedAt: now}
	_, err := s.db.Exec(`INSERT INTO classes(id, name, sort_order, created_at, updated_at) VALUES(?,?,?,?,?)`, it.ID, it.Name, 0, now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return OrgItem{}, errors.New("班级名称已存在")
		}
		return OrgItem{}, err
	}
	return it, nil
}

func (s *Service) RenameClass(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("班级名称不能为空")
	}
	res, err := s.db.Exec(`UPDATE classes SET name=?, updated_at=? WHERE id=?`, name, nowStr(), id)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return errors.New("班级名称已存在")
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

func (s *Service) DeleteClass(id string) error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM students WHERE class_id=?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("该班级下还有 %d 名学生，无法删除", n)
	}
	res, err := s.db.Exec(`DELETE FROM classes WHERE id=?`, id)
	if err != nil {
		return err
	}
	if r, _ := res.RowsAffected(); r == 0 {
		return errNotFound
	}
	return nil
}

// ---------- 机房 ----------

func (s *Service) ListRooms() ([]OrgItem, error) {
	rows, err := s.db.Query(`SELECT r.id, r.name, r.note, r.sort_order, r.created_at, r.updated_at,
		(SELECT COUNT(*) FROM students st WHERE st.room_id = r.id)
		FROM rooms r ORDER BY r.sort_order, r.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OrgItem{}
	for rows.Next() {
		var it OrgItem
		if err := rows.Scan(&it.ID, &it.Name, &it.Note, &it.SortOrder, &it.CreatedAt, &it.UpdatedAt, &it.StudentCount); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Service) CreateRoom(name, note string) (OrgItem, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return OrgItem{}, errors.New("机房名称不能为空")
	}
	now := nowStr()
	it := OrgItem{ID: "r_" + auth.RandomToken(6), Name: name, Note: strings.TrimSpace(note), CreatedAt: now, UpdatedAt: now}
	_, err := s.db.Exec(`INSERT INTO rooms(id, name, note, sort_order, created_at, updated_at) VALUES(?,?,?,?,?,?)`,
		it.ID, it.Name, it.Note, 0, now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return OrgItem{}, errors.New("机房名称已存在")
		}
		return OrgItem{}, err
	}
	return it, nil
}

func (s *Service) RenameRoom(id, name, note string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("机房名称不能为空")
	}
	res, err := s.db.Exec(`UPDATE rooms SET name=?, note=?, updated_at=? WHERE id=?`, name, strings.TrimSpace(note), nowStr(), id)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return errors.New("机房名称已存在")
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

func (s *Service) DeleteRoom(id string) error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM students WHERE room_id=?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("该机房下还有 %d 名学生，无法删除", n)
	}
	res, err := s.db.Exec(`DELETE FROM rooms WHERE id=?`, id)
	if err != nil {
		return err
	}
	if r, _ := res.RowsAffected(); r == 0 {
		return errNotFound
	}
	return nil
}

// resolveClassByName 按名称查找班级，不存在则创建。
func (s *Service) resolveClassByName(name string) (id string, err error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	err = s.db.QueryRow(`SELECT id FROM classes WHERE name=?`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	it, err := s.CreateClass(name)
	if err != nil {
		// 并发或已存在则再查一次
		if e2 := s.db.QueryRow(`SELECT id FROM classes WHERE name=?`, name).Scan(&id); e2 == nil {
			return id, nil
		}
		return "", err
	}
	return it.ID, nil
}

// ResolveRoom 按 ID 或名称查找机房，不存在则按名称创建，返回机房 ID。
func (s *Service) ResolveRoom(v string) (string, error) {
	return s.resolveRoomByNameOrID(v)
}

// resolveRoomByNameOrID 按 ID 或名称查找机房，不存在则按名称创建。
func (s *Service) resolveRoomByNameOrID(v string) (id string, err error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	err = s.db.QueryRow(`SELECT id FROM rooms WHERE id=? OR name=?`, v, v).Scan(&id)
	if err == nil {
		return id, nil
	}
	it, err := s.CreateRoom(v, "")
	if err != nil {
		if e2 := s.db.QueryRow(`SELECT id FROM rooms WHERE id=? OR name=?`, v, v).Scan(&id); e2 == nil {
			return id, nil
		}
		return "", err
	}
	return it.ID, nil
}

// ---------- 学生 ----------

const studentSelect = `SELECT st.exam_no, st.school, st.name, st.class_id, COALESCE(c.name,''), st.room_id, COALESCE(r.name,''), st.status, st.updated_at
	FROM students st
	LEFT JOIN classes c ON c.id = st.class_id
	LEFT JOIN rooms r ON r.id = st.room_id`

func scanStudents(rows interface {
	Next() bool
	Scan(...any) error
}) ([]Student, error) {
	out := []Student{}
	for rows.Next() {
		var st Student
		if err := rows.Scan(&st.ExamNo, &st.School, &st.Name, &st.ClassID, &st.ClassName, &st.RoomID, &st.RoomName, &st.Status, &st.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

func (s *Service) ListStudents(q, classID, roomID string) ([]Student, error) {
	sqlStr := studentSelect + ` WHERE 1=1`
	var args []any
	if q = strings.TrimSpace(q); q != "" {
		sqlStr += ` AND (st.exam_no LIKE ? OR st.name LIKE ? OR st.school LIKE ?)`
		like := "%" + q + "%"
		args = append(args, like, like, like)
	}
	if classID != "" {
		sqlStr += ` AND st.class_id=?`
		args = append(args, classID)
	}
	if roomID != "" {
		sqlStr += ` AND st.room_id=?`
		args = append(args, roomID)
	}
	sqlStr += ` ORDER BY st.class_id, st.exam_no LIMIT 5000`
	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanStudents(rows)
}

func (s *Service) getStudent(examNo string) (Student, string, error) {
	var st Student
	var hash string
	err := s.db.QueryRow(`SELECT st.exam_no, st.school, st.name, st.class_id, COALESCE(c.name,''), st.room_id, COALESCE(r.name,''), st.status, st.updated_at, st.password_hash
		FROM students st LEFT JOIN classes c ON c.id=st.class_id LEFT JOIN rooms r ON r.id=st.room_id WHERE st.exam_no=?`, examNo).
		Scan(&st.ExamNo, &st.School, &st.Name, &st.ClassID, &st.ClassName, &st.RoomID, &st.RoomName, &st.Status, &st.UpdatedAt, &hash)
	if err != nil {
		return Student{}, "", err
	}
	return st, hash, nil
}

// StudentInput 新增/编辑学生。Password 仅在新增时可为空（默认使用准考证号）；编辑时忽略。
type StudentInput struct {
	ExamNo   string `json:"exam_no"`
	School   string `json:"school"`
	Name     string `json:"name"`
	ClassID  string `json:"class_id"`
	RoomID   string `json:"room_id"`
	Password string `json:"password"`
	Status   string `json:"status"`
}

func (s *Service) SaveStudent(in StudentInput) (password string, err error) {
	in.ExamNo = strings.TrimSpace(in.ExamNo)
	in.School = strings.TrimSpace(in.School)
	in.Name = strings.TrimSpace(in.Name)
	if in.ExamNo == "" || in.Name == "" {
		return "", errors.New("准考证号和姓名不能为空")
	}
	if in.Status == "" {
		in.Status = "active"
	}
	if in.Status != "active" && in.Status != "disabled" {
		return "", errors.New("状态只能是 active 或 disabled")
	}
	if in.ClassID != "" {
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM classes WHERE id=?`, in.ClassID).Scan(&n)
		if n == 0 {
			return "", errors.New("所选班级不存在")
		}
	}
	if in.RoomID != "" {
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM rooms WHERE id=?`, in.RoomID).Scan(&n)
		if n == 0 {
			return "", errors.New("所选机房不存在")
		}
	}
	var exists int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM students WHERE exam_no=?`, in.ExamNo).Scan(&exists)
	now := nowStr()
	if exists == 0 {
		if strings.TrimSpace(in.Password) == "" {
			password = in.ExamNo
		} else {
			password = in.Password
		}
		hash, herr := studentPasswordHash(in.ExamNo, password)
		if herr != nil {
			return "", herr
		}
		_, err = s.db.Exec(`INSERT INTO students(exam_no, school, name, class_id, room_id, password_hash, status, updated_at) VALUES(?,?,?,?,?,?,?,?)`,
			in.ExamNo, in.School, in.Name, in.ClassID, in.RoomID, hash, in.Status, now)
		if err != nil {
			return "", err
		}
		return password, nil
	}
	_, err = s.db.Exec(`UPDATE students SET school=?, name=?, class_id=?, room_id=?, status=?, updated_at=? WHERE exam_no=?`,
		in.School, in.Name, in.ClassID, in.RoomID, in.Status, now, in.ExamNo)
	return "", err
}

func (s *Service) DeleteStudent(examNo string) error {
	res, err := s.db.Exec(`DELETE FROM students WHERE exam_no=?`, examNo)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

func (s *Service) ResetPassword(examNo string) (string, error) {
	examNo = strings.TrimSpace(examNo)
	if examNo == "" {
		return "", errNotFound
	}
	pw := examNo
	hash, err := studentPasswordHash(examNo, pw)
	if err != nil {
		return "", err
	}
	res, err := s.db.Exec(`UPDATE students SET password_hash=?, updated_at=? WHERE exam_no=?`, hash, nowStr(), examNo)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", errNotFound
	}
	return pw, nil
}

func (s *Service) setPasswordSheet(creds []Credential) {
	s.sheetMu.Lock()
	s.sheet = creds
	s.sheetMu.Unlock()
}

func (s *Service) PasswordSheet() []Credential {
	s.sheetMu.Lock()
	defer s.sheetMu.Unlock()
	out := make([]Credential, len(s.sheet))
	copy(out, s.sheet)
	return out
}

// ImportStudentsJSON 解析 JSON 数组导入。
type ImportRow struct {
	ExamNo    string `json:"exam_no"`
	School    string `json:"school"`
	Name      string `json:"name"`
	ClassName string `json:"class_name"`
	RoomID    string `json:"room_id"` // 机房名称或 ID
	Password  string `json:"password"`
}

// ImportStudents 导入名单（rows 已解析），replace=true 先清空学生表（不删班级/机房）。
// 返回成功导入数、跳过的无效行说明、以及本次生成的明文密码单。
func (s *Service) ImportStudents(rows []ImportRow, replace bool) (imported int, errs []string, sheet []Credential, err error) {
	if len(rows) == 0 {
		return 0, nil, nil, errors.New("没有可导入的数据")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, nil, nil, err
	}
	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()
	if replace {
		if _, err = tx.Exec(`DELETE FROM students`); err != nil {
			return
		}
	}
	now := nowStr()
	for i, r := range rows {
		r.ExamNo = strings.TrimSpace(r.ExamNo)
		r.School = strings.TrimSpace(r.School)
		r.Name = strings.TrimSpace(r.Name)
		if r.ExamNo == "" || r.Name == "" {
			errs = append(errs, fmt.Sprintf("第 %d 行：准考证号或姓名为空，已跳过", i+1))
			continue
		}
		classID, e := s.resolveClassByNameTx(tx, r.ClassName)
		if e != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行：班级处理失败: %v", i+1, e))
			continue
		}
		roomID, e := s.resolveRoomTx(tx, r.RoomID)
		if e != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行：机房处理失败: %v", i+1, e))
			continue
		}
		pw := strings.TrimSpace(r.Password)
		if pw == "" {
			pw = r.ExamNo
		}
		hash, e := studentPasswordHash(r.ExamNo, pw)
		if e != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行：密码处理失败: %v", i+1, e))
			continue
		}
		if _, e = tx.Exec(`INSERT INTO students(exam_no, school, name, class_id, room_id, password_hash, status, updated_at)
			VALUES(?,?,?,?,?,?,'active',?)
			ON CONFLICT(exam_no) DO UPDATE SET school=excluded.school, name=excluded.name, class_id=excluded.class_id, room_id=excluded.room_id,
			password_hash=excluded.password_hash, status='active', updated_at=excluded.updated_at`,
			r.ExamNo, r.School, r.Name, classID, roomID, hash, now); e != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行：写入失败: %v", i+1, e))
			continue
		}
		sheet = append(sheet, Credential{
			ExamNo: r.ExamNo, School: r.School, Name: r.Name, ClassName: r.ClassName, RoomName: r.RoomID, Password: pw,
		})
		imported++
	}
	if err = tx.Commit(); err != nil {
		return
	}
	s.setPasswordSheet(sheet)
	return
}

func (s *Service) resolveClassByNameTx(tx *sql.Tx, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	var id string
	if err := tx.QueryRow(`SELECT id FROM classes WHERE name=?`, name).Scan(&id); err == nil {
		return id, nil
	}
	id = "c_" + auth.RandomToken(6)
	now := nowStr()
	if _, err := tx.Exec(`INSERT INTO classes(id, name, sort_order, created_at, updated_at) VALUES(?,?,0,?,?)`, id, name, now, now); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Service) resolveRoomTx(tx *sql.Tx, v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	var id string
	if err := tx.QueryRow(`SELECT id FROM rooms WHERE id=? OR name=?`, v, v).Scan(&id); err == nil {
		return id, nil
	}
	id = "r_" + auth.RandomToken(6)
	now := nowStr()
	if _, err := tx.Exec(`INSERT INTO rooms(id, name, note, sort_order, created_at, updated_at) VALUES(?,?,'',0,?,?)`, id, v, now, now); err != nil {
		return "", err
	}
	return id, nil
}

// ParseStudentJSON 解析 JSON 名单。
func ParseStudentJSON(raw []byte) ([]ImportRow, error) {
	var rows []ImportRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("JSON 格式错误: %w", err)
	}
	return rows, nil
}

package service

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"tzpython/internal/auth"
)

// OrgItem 班级/机房字典项。
type OrgItem struct {
	ID           string `json:"id"`
	School       string `json:"school,omitempty"`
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
	LoginCode string `json:"login_code"`
	Status    string `json:"status"`
	UpdatedAt string `json:"updated_at"`
	DeletedAt string `json:"deleted_at,omitempty"`
}

// ---------- 班级 ----------

func (s *Service) localSchool() string {
	return strings.TrimSpace(s.GetGeneralSettings().School)
}

func (s *Service) orgSchoolFilter(school []string) string {
	if len(school) > 0 && strings.TrimSpace(school[0]) != "" {
		return strings.TrimSpace(school[0])
	}
	return s.localSchool()
}

func (s *Service) ListClasses(school ...string) ([]OrgItem, error) {
	sqlStr := `SELECT c.id, c.school, c.name, c.sort_order, c.created_at, c.updated_at,
		(SELECT COUNT(*) FROM students st WHERE st.class_id = c.id AND st.deleted_at='')
		FROM classes c`
	var args []any
	if sch := s.orgSchoolFilter(school); sch != "" {
		sqlStr += ` WHERE c.school = ?`
		args = append(args, sch)
	}
	sqlStr += ` ORDER BY c.sort_order, c.name`
	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OrgItem{}
	for rows.Next() {
		var it OrgItem
		if err := rows.Scan(&it.ID, &it.School, &it.Name, &it.SortOrder, &it.CreatedAt, &it.UpdatedAt, &it.StudentCount); err != nil {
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
	it := OrgItem{ID: "c_" + auth.RandomToken(6), School: s.localSchool(), Name: name, CreatedAt: now, UpdatedAt: now}
	_, err := s.db.Exec(`INSERT INTO classes(id, school, name, sort_order, created_at, updated_at) VALUES(?,?,?,?,?,?)`, it.ID, it.School, it.Name, 0, now, now)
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

func (s *Service) ListRooms(school ...string) ([]OrgItem, error) {
	sch := s.orgSchoolFilter(school)
	if sch != "" {
		// 兼容历史上在保存本机学校前自动创建的机房（school 为空），归入当前本机学校
		_, _ = s.db.Exec(`UPDATE rooms SET school=?, updated_at=? WHERE school=''`, sch, nowStr())
	}
	sqlStr := `SELECT r.id, r.school, r.name, r.note, r.sort_order, r.created_at, r.updated_at,
		(SELECT COUNT(*) FROM students st WHERE st.room_id = r.id AND st.deleted_at='')
		FROM rooms r`
	var args []any
	if sch != "" {
		sqlStr += ` WHERE r.school = ?`
		args = append(args, sch)
	}
	sqlStr += ` ORDER BY r.sort_order, r.name`
	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OrgItem{}
	for rows.Next() {
		var it OrgItem
		if err := rows.Scan(&it.ID, &it.School, &it.Name, &it.Note, &it.SortOrder, &it.CreatedAt, &it.UpdatedAt, &it.StudentCount); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Service) CreateRoom(name, note string) (OrgItem, error) {
	return s.createRoom(s.localSchool(), name, note)
}

func (s *Service) createRoom(school, name, note string) (OrgItem, error) {
	school = strings.TrimSpace(school)
	name = strings.TrimSpace(name)
	if name == "" {
		return OrgItem{}, errors.New("机房名称不能为空")
	}
	now := nowStr()
	it := OrgItem{ID: "r_" + auth.RandomToken(6), School: school, Name: name, Note: strings.TrimSpace(note), CreatedAt: now, UpdatedAt: now}
	_, err := s.db.Exec(`INSERT INTO rooms(id, school, name, note, sort_order, created_at, updated_at) VALUES(?,?,?,?,?,?,?)`,
		it.ID, it.School, it.Name, it.Note, 0, now, now)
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
	if cur := strings.TrimSpace(s.getSettingRaw(settingRoomID)); cur != "" && cur == id {
		return errors.New("该机房是本机当前设置的机房，不能删除")
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM students WHERE room_id=?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("该机房下还有 %d 名学生，无法删除", n)
	}
	var sc int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM exam_sessions WHERE room_id=?`, id).Scan(&sc); err != nil {
		return err
	}
	if sc > 0 {
		return fmt.Errorf("该机房还有 %d 个考试场次，无法删除", sc)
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
	sch := s.localSchool()
	err = s.db.QueryRow(`SELECT id FROM classes WHERE name=? AND school=?`, name, sch).Scan(&id)
	if err == nil {
		return id, nil
	}
	it, err := s.CreateClass(name)
	if err != nil {
		// 并发或已存在则再查一次
		if e2 := s.db.QueryRow(`SELECT id FROM classes WHERE name=? AND school=?`, name, sch).Scan(&id); e2 == nil {
			return id, nil
		}
		return "", err
	}
	return it.ID, nil
}

// ResolveRoom 按 ID 或名称查找机房（默认本机学校），不存在则按名称创建，返回机房 ID。
func (s *Service) ResolveRoom(v string, school ...string) (string, error) {
	return s.resolveRoomByNameOrID(v, s.orgSchoolFilter(school))
}

// resolveRoomByNameOrID 按 ID 或名称查找机房，不存在则按名称创建。
func (s *Service) resolveRoomByNameOrID(v, sch string) (id string, err error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if sch != "" {
		err = s.db.QueryRow(`SELECT id FROM rooms WHERE id=? OR (name=? AND school=?)`, v, v, sch).Scan(&id)
	} else {
		err = s.db.QueryRow(`SELECT id FROM rooms WHERE id=? OR name=?`, v, v).Scan(&id)
	}
	if err == nil {
		return id, nil
	}
	// 兼容历史上在保存本机学校前自动创建、school 为空的机房：按名称接管并归入当前学校
	if sch != "" {
		var orphanID string
		if e := s.db.QueryRow(`SELECT id FROM rooms WHERE name=? AND school='' LIMIT 1`, v).Scan(&orphanID); e == nil {
			if _, e2 := s.db.Exec(`UPDATE rooms SET school=?, updated_at=? WHERE id=?`, sch, nowStr(), orphanID); e2 == nil {
				return orphanID, nil
			}
		}
	}
	it, err := s.createRoom(sch, v, "")
	if err != nil {
		if e2 := s.db.QueryRow(`SELECT id FROM rooms WHERE id=? OR (name=? AND school=?)`, v, v, sch).Scan(&id); e2 == nil {
			return id, nil
		}
		return "", err
	}
	return it.ID, nil
}

// ---------- 学生 ----------

const studentSelect = `SELECT st.exam_no, st.school, st.name, st.class_id, COALESCE(c.name,''), st.room_id, COALESCE(r.name,''), st.login_code, st.status, st.updated_at, st.deleted_at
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
		if err := rows.Scan(&st.ExamNo, &st.School, &st.Name, &st.ClassID, &st.ClassName, &st.RoomID, &st.RoomName, &st.LoginCode, &st.Status, &st.UpdatedAt, &st.DeletedAt); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

func (s *Service) listStudentsWhere(q, school, classID, roomID, deletedCond string) ([]Student, error) {
	sqlStr := studentSelect + ` WHERE st.deleted_at` + deletedCond
	var args []any
	if q = strings.TrimSpace(q); q != "" {
		sqlStr += ` AND (st.exam_no LIKE ? OR st.name LIKE ? OR st.school LIKE ?)`
		like := "%" + q + "%"
		args = append(args, like, like, like)
	}
	if school = strings.TrimSpace(school); school != "" {
		sqlStr += ` AND st.school=?`
		args = append(args, school)
	}
	if classID != "" {
		sqlStr += ` AND st.class_id=?`
		args = append(args, classID)
	}
	if roomID != "" {
		sqlStr += ` AND st.room_id=?`
		args = append(args, roomID)
	}
	sqlStr += ` ORDER BY st.exam_no LIMIT 5000`
	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanStudents(rows)
}

func (s *Service) ListStudents(q, school, classID, roomID string) ([]Student, error) {
	return s.listStudentsWhere(q, school, classID, roomID, `=''`)
}

// ListDeletedStudents 返回已删除（软删除）的学生名单，供管理台恢复误删学生。
func (s *Service) ListDeletedStudents(q, school, classID, roomID string) ([]Student, error) {
	return s.listStudentsWhere(q, school, classID, roomID, `<>''`)
}

func (s *Service) getStudent(examNo string) (Student, string, error) {
	var st Student
	var hash string
	err := s.db.QueryRow(`SELECT st.exam_no, st.school, st.name, st.class_id, COALESCE(c.name,''), st.room_id, COALESCE(r.name,''), st.login_code, st.status, st.updated_at, st.deleted_at, st.password_hash
		FROM students st LEFT JOIN classes c ON c.id=st.class_id LEFT JOIN rooms r ON r.id=st.room_id WHERE st.exam_no=? AND st.deleted_at=''`, examNo).
		Scan(&st.ExamNo, &st.School, &st.Name, &st.ClassID, &st.ClassName, &st.RoomID, &st.RoomName, &st.LoginCode, &st.Status, &st.UpdatedAt, &st.DeletedAt, &hash)
	if err != nil {
		return Student{}, "", err
	}
	return st, hash, nil
}

// StudentInput 新增/编辑学生。
type StudentInput struct {
	ExamNo  string `json:"exam_no"`
	School  string `json:"school"`
	Name    string `json:"name"`
	ClassID string `json:"class_id"`
	RoomID  string `json:"room_id"`
	Status  string `json:"status"`
}

func (s *Service) SaveStudent(in StudentInput) error {
	in.ExamNo = strings.TrimSpace(in.ExamNo)
	in.School = strings.TrimSpace(in.School)
	in.Name = strings.TrimSpace(in.Name)
	if in.ExamNo == "" || in.Name == "" {
		return errors.New("准考证号和姓名不能为空")
	}
	if in.School == "" {
		in.School = s.localSchool()
	}
	if in.Status == "" {
		in.Status = "active"
	}
	if in.Status != "active" && in.Status != "disabled" {
		return errors.New("状态只能是 active 或 disabled")
	}
	if in.ClassID != "" {
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM classes WHERE id=?`, in.ClassID).Scan(&n)
		if n == 0 {
			return errors.New("所选班级不存在")
		}
	}
	if in.RoomID != "" {
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM rooms WHERE id=?`, in.RoomID).Scan(&n)
		if n == 0 {
			return errors.New("所选机房不存在")
		}
	}
	var exists int
	var deletedAt string
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(MAX(deleted_at),'') FROM students WHERE exam_no=?`, in.ExamNo).Scan(&exists, &deletedAt)
	now := nowStr()
	if exists == 0 {
		_, err := s.db.Exec(`INSERT INTO students(exam_no, school, name, class_id, room_id, login_code, password_hash, status, updated_at, deleted_at) VALUES(?,?,?,?,?,?,?,?,?,'')`,
			in.ExamNo, in.School, in.Name, in.ClassID, in.RoomID, newStudentLoginCode(), "", in.Status, now)
		return err
	}
	// 编辑已软删除的学生视为恢复。
	_, err := s.db.Exec(`UPDATE students SET school=?, name=?, class_id=?, room_id=?, status=?, updated_at=?, deleted_at='' WHERE exam_no=?`,
		in.School, in.Name, in.ClassID, in.RoomID, in.Status, now, in.ExamNo)
	return err
}

// newStudentLoginCode 生成学生登录凭据（8 位十六进制随机串）。
func newStudentLoginCode() string {
	return strings.ToLower(auth.RandomToken(4))
}

// DeleteStudent 软删除学生：只标记 deleted_at，保留学生行与场次考生名单，
// 以免破坏历史场次、提交记录、导出与上报中的姓名/学校/班级；可在管理台恢复。
func (s *Service) DeleteStudent(examNo string) error {
	now := nowStr()
	res, err := s.db.Exec(`UPDATE students SET deleted_at=?, updated_at=? WHERE exam_no=? AND deleted_at=''`, now, now, examNo)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

// RestoreStudent 恢复被软删除的学生。
func (s *Service) RestoreStudent(examNo string) error {
	var deletedAt string
	err := s.db.QueryRow(`SELECT deleted_at FROM students WHERE exam_no=?`, examNo).Scan(&deletedAt)
	if err == sql.ErrNoRows {
		return errNotFound
	}
	if err != nil {
		return err
	}
	if deletedAt == "" {
		return nil
	}
	_, err = s.db.Exec(`UPDATE students SET deleted_at='', updated_at=? WHERE exam_no=?`, nowStr(), examNo)
	return err
}

// ImportStudentsJSON 解析 JSON 数组导入。
type ImportRow struct {
	ExamNo    string `json:"exam_no"`
	School    string `json:"school"`
	Name      string `json:"name"`
	ClassName string `json:"class_name"`
	RoomID    string `json:"room_id"` // 机房名称或 ID
}

// ImportStudents 导入名单（rows 已解析），replace=true 先把现有学生标记为已删除再导入（不物理删除，不删班级/机房/场次名单）。
// 返回成功导入数与跳过的无效行说明。
func (s *Service) ImportStudents(rows []ImportRow, replace bool) (imported int, errs []string, err error) {
	return s.ImportStudentsWithDefaultClass(rows, replace, "")
}

// ImportTeacherStudents 导入教师名单：名单中未填写班级的考生，班级统一归入「教师」。
// 教师名单通常没有准考证号，未填写的按「学校 + 姓名」自动生成稳定考号。
func (s *Service) ImportTeacherStudents(rows []ImportRow, replace bool) (imported int, errs []string, err error) {
	localSchool := s.localSchool()
	norm := make([]ImportRow, len(rows))
	for i, r := range rows {
		if strings.TrimSpace(r.ExamNo) == "" && strings.TrimSpace(r.Name) != "" {
			school := strings.TrimSpace(r.School)
			if school == "" {
				school = localSchool
			}
			r.ExamNo = CenterTeacherExamNo(school, strings.TrimSpace(r.Name))
		}
		norm[i] = r
	}
	return s.ImportStudentsWithDefaultClass(norm, replace, TeacherClassName)
}

// ImportStudentsWithDefaultClass 导入名单；某行未填班级时使用 defaultClass。
// 本机已设置学校时，只导入学校为本校（或未填学校）的行，其他学校的行会跳过。
func (s *Service) ImportStudentsWithDefaultClass(rows []ImportRow, replace bool, defaultClass string) (imported int, errs []string, err error) {
	if len(rows) == 0 {
		return 0, nil, errors.New("没有可导入的数据")
	}
	defaultClass = strings.TrimSpace(defaultClass)
	localSchool := s.localSchool()
	s.codesMu.Lock()
	defer s.codesMu.Unlock()
	var codes map[string]string
	if localSchool != "" && s.GetReportConfig().Token != "" {
		var nos []string
		for _, row := range rows {
			school, no := strings.TrimSpace(row.School), strings.TrimSpace(row.ExamNo)
			if no != "" && strings.TrimSpace(row.Name) != "" && (school == "" || school == localSchool) {
				nos = append(nos, no)
			}
		}
		if len(nos) > 0 {
			codes, err = s.fetchLoginCodes(localSchool, nos, "", false)
			if err != nil {
				return 0, nil, err
			}
		}
	}
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()
	now := nowStr()
	if replace {
		// 全量替换不再物理删除学生与场次考生名单：先把现有学生标记为已删除，
		// 本次导入命中的考号会恢复并覆盖字段，未命中的保留为已删除（可在管理台恢复），
		// 历史场次名单与提交记录因此不受影响。
		if _, err = tx.Exec(`UPDATE students SET deleted_at=?, updated_at=? WHERE deleted_at=''`, now, now); err != nil {
			return
		}
	}
	for i, r := range rows {
		r.ExamNo = strings.TrimSpace(r.ExamNo)
		r.School = strings.TrimSpace(r.School)
		r.Name = strings.TrimSpace(r.Name)
		if r.School == "" {
			r.School = localSchool
		}
		if r.ExamNo == "" || r.Name == "" {
			errs = append(errs, fmt.Sprintf("第 %d 行：准考证号或姓名为空，已跳过", i+1))
			continue
		}
		// 设置了本机学校时只导入本校考生；其他学校的行跳过（如全市一张覆盖多所学校的教师名单）。
		if localSchool != "" && r.School != localSchool {
			errs = append(errs, fmt.Sprintf("第 %d 行：学校「%s」与本机学校「%s」不符，已跳过", i+1, r.School, localSchool))
			continue
		}
		className := strings.TrimSpace(r.ClassName)
		if className == "" {
			className = defaultClass
		}
		classID, e := s.resolveClassByNameTx(tx, r.School, className)
		if e != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行：班级处理失败: %v", i+1, e))
			continue
		}
		roomID, e := s.resolveRoomTx(tx, r.School, r.RoomID)
		if e != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行：机房处理失败: %v", i+1, e))
			continue
		}
		code := codes[r.ExamNo]
		managed := code != ""
		if !managed {
			code = newStudentLoginCode()
		}
		if _, err = tx.Exec(`DELETE FROM sessions WHERE kind='student' AND subject=? AND EXISTS
			(SELECT 1 FROM students WHERE exam_no=? AND (school<>? OR (? AND login_code<>?)))`, r.ExamNo, r.ExamNo, r.School, managed, code); err != nil {
			return
		}
		if _, e = tx.Exec(`INSERT INTO students(exam_no, school, name, class_id, room_id, login_code, login_code_center, password_hash, status, updated_at, deleted_at)
			VALUES(?,?,?,?,?,?,?,'','active',?,'')
			ON CONFLICT(exam_no) DO UPDATE SET school=excluded.school, name=excluded.name, class_id=excluded.class_id, room_id=excluded.room_id,
			login_code=CASE WHEN excluded.login_code_center OR students.login_code='' OR students.school<>excluded.school THEN excluded.login_code ELSE students.login_code END,
			login_code_center=CASE WHEN students.school=excluded.school THEN MAX(students.login_code_center,excluded.login_code_center) ELSE excluded.login_code_center END,
			password_hash='', status='active', updated_at=excluded.updated_at, deleted_at=''`,
			r.ExamNo, r.School, r.Name, classID, roomID, code, managed, now); e != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行：写入失败: %v", i+1, e))
			continue
		}
		imported++
	}
	if err = tx.Commit(); err != nil {
		return
	}
	return
}

func (s *Service) resolveClassByNameTx(tx *sql.Tx, sch, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	var id string
	if err := tx.QueryRow(`SELECT id FROM classes WHERE school=? AND name=?`, sch, name).Scan(&id); err == nil {
		return id, nil
	}
	id = "c_" + auth.RandomToken(6)
	now := nowStr()
	if _, err := tx.Exec(`INSERT INTO classes(id, school, name, sort_order, created_at, updated_at) VALUES(?,?,?,0,?,?)`, id, sch, name, now, now); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Service) resolveRoomTx(tx *sql.Tx, sch, v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	var id string
	if err := tx.QueryRow(`SELECT id FROM rooms WHERE id=? OR (name=? AND school=?)`, v, v, sch).Scan(&id); err == nil {
		return id, nil
	}
	id = "r_" + auth.RandomToken(6)
	now := nowStr()
	if _, err := tx.Exec(`INSERT INTO rooms(id, school, name, note, sort_order, created_at, updated_at) VALUES(?,?,?,'',0,?,?)`, id, sch, v, now, now); err != nil {
		return "", err
	}
	return id, nil
}

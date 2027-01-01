package service

import (
	"crypto/sha1"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const maxRosterImportSize = 10 << 20 // 名单导入大小上限

// 名单类型：学生名单 / 教师名单（各学校任课老师也参加考试，班级为「教师」）。
const (
	RosterKindStudent = "student"
	RosterKindTeacher = "teacher"
	TeacherClassName  = "教师"
)

// NormalizeRosterKind 校验并规范化名单类型，空值默认为学生名单。
func NormalizeRosterKind(kind string) (string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "", RosterKindStudent:
		return RosterKindStudent, nil
	case RosterKindTeacher:
		return RosterKindTeacher, nil
	default:
		return "", errors.New("名单类型无效，仅支持学生名单或教师名单")
	}
}

// CenterRoster 是数据中心名单库中的一份可拉取名单。
type CenterRoster struct {
	ID        string `json:"id"`
	School    string `json:"school,omitempty"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	UpdatedAt string `json:"updated_at"`
	CreatedAt string `json:"created_at"`
}

// PullCenterRosters 从数据中心拉取本校可用的名单列表（公开只读接口）。
// kind 为 student 或 teacher；数据中心旧版本返回的名单无 kind 字段，按学生名单处理。
// 教师机必须在「系统设置」中设置本机学校，只能拉取本校名单。
func (s *Service) PullCenterRosters(kind string) ([]CenterRoster, error) {
	kind, err := NormalizeRosterKind(kind)
	if err != nil {
		return nil, err
	}
	school := s.localSchool()
	if school == "" {
		return nil, errors.New("请先在「系统设置」中设置本机学校后再拉取数据中心名单")
	}
	q := url.Values{}
	if kind != RosterKindStudent {
		q.Set("kind", kind)
	}
	q.Set("school", school)
	path := "/api/rosters?" + q.Encode()
	resp, err := s.centerRequest(http.MethodGet, path, 10*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("数据中心不支持拉取名单，请升级数据中心程序")
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, errors.New("数据中心拒绝访问名单，请先在「数据中心上报」页完成机房绑定，并确认本机学校与绑定学校一致")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("数据中心返回 %d：%s", resp.StatusCode, centerRespMessage(body))
	}
	var wrap struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Rosters []CenterRoster `json:"rosters"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, errors.New("数据中心不支持拉取名单，请升级数据中心程序")
	}
	if wrap.Code != 0 {
		msg := wrap.Message
		if msg == "" {
			msg = "未知错误"
		}
		return nil, errors.New("拉取数据中心名单列表失败：" + msg)
	}
	out := make([]CenterRoster, 0, len(wrap.Data.Rosters))
	for _, r := range wrap.Data.Rosters {
		r.ID = strings.TrimSpace(r.ID)
		r.School = strings.TrimSpace(r.School)
		r.Kind = strings.ToLower(strings.TrimSpace(r.Kind))
		r.Title = strings.TrimSpace(r.Title)
		r.Filename = strings.TrimSpace(r.Filename)
		if r.ID == "" {
			continue
		}
		// 兼容旧版数据中心（不返回 school）：带了其他学校字段则跳过，只保留本校或未标注的
		if r.School != "" && r.School != school {
			continue
		}
		// 兼容旧版数据中心（不返回 kind，全部按学生名单处理）
		if r.Kind == "" {
			r.Kind = RosterKindStudent
		}
		if r.Kind != kind {
			continue
		}
		if r.Kind != RosterKindStudent && r.Kind != RosterKindTeacher {
			continue
		}
		if r.Title == "" {
			r.Title = r.Filename
		}
		if r.Title == "" {
			r.Title = r.ID
		}
		out = append(out, r)
	}
	return out, nil
}

// DownloadCenterRoster 从数据中心下载指定名单（学生/教师）的原始文件。
func (s *Service) DownloadCenterRoster(id string) (filename string, data []byte, err error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", nil, errors.New("请选择要拉取的名单")
	}
	resp, err := s.centerRequest(http.MethodGet, "/api/rosters/"+url.PathEscape(id)+"/download", 30*time.Second)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", nil, errors.New("数据中心找不到该名单，可能已被删除")
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", nil, errors.New("数据中心拒绝访问名单，请先在「数据中心上报」页完成机房绑定，并确认本机学校与绑定学校一致")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", nil, fmt.Errorf("数据中心返回 %d：%s", resp.StatusCode, centerRespMessage(body))
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, maxRosterImportSize+1))
	if err != nil {
		return "", nil, errors.New("下载名单失败")
	}
	if len(data) > maxRosterImportSize {
		return "", nil, fmt.Errorf("名单文件不能超过 %d MB", maxRosterImportSize>>20)
	}
	if len(data) == 0 {
		return "", nil, errors.New("数据中心返回的名单文件为空")
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, perr := mime.ParseMediaType(cd); perr == nil {
			filename = strings.TrimSpace(params["filename"])
		}
	}
	if filename == "" {
		ext := ".csv"
		trimmed := strings.TrimSpace(string(data))
		switch {
		case strings.HasPrefix(trimmed, "["):
			ext = ".json"
		case strings.HasPrefix(trimmed, "PK"):
			ext = ".xlsx"
		}
		filename = "center-roster-" + id + ext
	}
	return filename, data, nil
}

// CenterClassOption 是数据中心学生名单中的班级选项。
type CenterClassOption struct {
	Name         string `json:"name"`
	StudentCount int    `json:"student_count"`
}

// CenterStudentOption 是从数据中心学生名单中解析出的可选学生。
type CenterStudentOption struct {
	ExamNo    string `json:"exam_no"`
	School    string `json:"school"`
	Name      string `json:"name"`
	ClassName string `json:"class_name"`
}

// CenterTeacherOption 是从数据中心教师名单中解析出的可选任课老师。
// 旧名单可能没有准考证号，按学校与姓名生成与数据中心一致的稳定考号。
type CenterTeacherOption struct {
	ExamNo string `json:"exam_no"`
	School string `json:"school"`
	Name   string `json:"name"`
}

// CenterCandidates 是拉取数据中心本校名单后汇总的班级、学生与任课老师。
type CenterCandidates struct {
	Classes  []CenterClassOption   `json:"classes"`
	Students []CenterStudentOption `json:"students"`
	Teachers []CenterTeacherOption `json:"teachers"`
}

const centerUnassignedClass = "未分班"

func normalizeCenterClassName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return centerUnassignedClass
	}
	return name
}

// PullCenterCandidates 拉取数据中心本校学生名单与教师名单并解析为结构化候选：
// 先按班级多选，再勾选参加考试的学生（可排除请假学生），并选择本机房参加考试的任课老师。
func (s *Service) PullCenterCandidates() (CenterCandidates, error) {
	out := CenterCandidates{
		Classes:  []CenterClassOption{},
		Students: []CenterStudentOption{},
		Teachers: []CenterTeacherOption{},
	}
	school := s.localSchool()
	if school == "" {
		return out, errors.New("请先在「系统设置」中设置本机学校后再拉取数据中心名单")
	}

	studentRosters, err := s.PullCenterRosters(RosterKindStudent)
	if err != nil {
		return out, err
	}
	seenStudents := map[string]bool{}
	for _, r := range studentRosters {
		filename, data, err := s.DownloadCenterRoster(r.ID)
		if err != nil {
			return out, err
		}
		rows, perr := ParseRosterFile(filename, data)
		if perr != nil {
			s.logf("数据中心学生名单解析失败，已跳过 [%s] %s: %v", r.Title, filename, perr)
			continue
		}
		for _, row := range rows {
			rowSchool := strings.TrimSpace(row.School)
			if rowSchool != "" && rowSchool != school {
				continue
			}
			name := strings.TrimSpace(row.Name)
			examNo := strings.TrimSpace(row.ExamNo)
			if name == "" || examNo == "" {
				continue
			}
			className := normalizeCenterClassName(row.ClassName)
			key := examNo
			if seenStudents[key] {
				continue
			}
			seenStudents[key] = true
			out.Students = append(out.Students, CenterStudentOption{
				ExamNo:    examNo,
				School:    school,
				Name:      name,
				ClassName: className,
			})
		}
	}
	sort.SliceStable(out.Students, func(i, j int) bool {
		a, b := out.Students[i], out.Students[j]
		if a.ClassName != b.ClassName {
			return centerNaturalLess(a.ClassName, b.ClassName)
		}
		if a.ExamNo != b.ExamNo {
			return centerNaturalLess(a.ExamNo, b.ExamNo)
		}
		return a.Name < b.Name
	})
	classCount := map[string]int{}
	for _, st := range out.Students {
		classCount[st.ClassName]++
	}
	classNames := make([]string, 0, len(classCount))
	for name := range classCount {
		classNames = append(classNames, name)
	}
	sort.Slice(classNames, func(i, j int) bool { return centerNaturalLess(classNames[i], classNames[j]) })
	for _, name := range classNames {
		out.Classes = append(out.Classes, CenterClassOption{Name: name, StudentCount: classCount[name]})
	}

	teacherRosters, err := s.PullCenterRosters(RosterKindTeacher)
	if err != nil {
		return out, err
	}
	seenTeachers := map[string]bool{}
	for _, r := range teacherRosters {
		filename, data, err := s.DownloadCenterRoster(r.ID)
		if err != nil {
			return out, err
		}
		rows, perr := ParseRosterFile(filename, data)
		if perr != nil {
			s.logf("数据中心教师名单解析失败，已跳过 [%s] %s: %v", r.Title, filename, perr)
			continue
		}
		for _, row := range rows {
			rowSchool := strings.TrimSpace(row.School)
			if rowSchool != "" && rowSchool != school {
				continue
			}
			name := strings.TrimSpace(row.Name)
			if name == "" {
				continue
			}
			examNo := strings.TrimSpace(row.ExamNo)
			if examNo == "" {
				examNo = CenterTeacherExamNo(school, name)
			}
			if seenTeachers[examNo] {
				continue
			}
			seenTeachers[examNo] = true
			out.Teachers = append(out.Teachers, CenterTeacherOption{
				ExamNo: examNo,
				School: school,
				Name:   name,
			})
		}
	}
	sort.SliceStable(out.Teachers, func(i, j int) bool {
		a, b := out.Teachers[i], out.Teachers[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ExamNo < b.ExamNo
	})
	return out, nil
}

// CenterSelection 是确认导入的考生选择结果。
type CenterSelection struct {
	Students []CenterStudentOption `json:"students"`
	Teachers []CenterTeacherOption `json:"teachers"`
	Replace  bool                  `json:"replace"`
}

// CenterTeacherExamNo 为教师名单中未提供准考证号的任课老师生成稳定考号：
// 「TA」+ 4 位数字。
func CenterTeacherExamNo(school, name string) string {
	sum := sha1.Sum([]byte(strings.TrimSpace(school) + "\x00" + strings.TrimSpace(name)))
	n := binary.BigEndian.Uint32(sum[:4]) % 10000
	return fmt.Sprintf("TA%04d", n)
}

// ConfirmCenterSelection 将勾选的学生与任课老师导入为本机房参加考试的考生：
// 学生保留班级并归属本机房，任课老师归入「教师」班级并归属本机房。
func (s *Service) ConfirmCenterSelection(in CenterSelection) (imported int, errs []string, err error) {
	school := s.localSchool()
	if school == "" {
		return 0, nil, errors.New("请先在「系统设置」中设置本机学校后再拉取数据中心名单")
	}
	roomID := strings.TrimSpace(s.GetGeneralSettings().RoomID)
	rows := make([]ImportRow, 0, len(in.Students)+len(in.Teachers))
	seen := map[string]bool{}
	for _, st := range in.Students {
		examNo := strings.TrimSpace(st.ExamNo)
		name := strings.TrimSpace(st.Name)
		if examNo == "" || name == "" {
			continue
		}
		if seen[examNo] {
			continue
		}
		seen[examNo] = true
		rows = append(rows, ImportRow{
			ExamNo:    examNo,
			School:    school,
			Name:      name,
			ClassName: normalizeCenterClassName(st.ClassName),
			RoomID:    roomID,
		})
	}
	for _, t := range in.Teachers {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			continue
		}
		examNo := strings.TrimSpace(t.ExamNo)
		if examNo == "" {
			examNo = CenterTeacherExamNo(school, name)
		}
		if seen[examNo] {
			continue
		}
		seen[examNo] = true
		rows = append(rows, ImportRow{
			ExamNo:    examNo,
			School:    school,
			Name:      name,
			ClassName: TeacherClassName,
			RoomID:    roomID,
		})
	}
	if len(rows) == 0 {
		return 0, nil, errors.New("请至少选择一名学生或任课老师")
	}
	return s.ImportStudentsWithDefaultClass(rows, in.Replace, "")
}

// centerNaturalLess 按自然顺序比较字符串（提取连续数字段按数值比较），使「2班」排在「10班」前。
func centerNaturalLess(a, b string) bool {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ca, cb := a[ia], b[ib]
		da, db := ca >= '0' && ca <= '9', cb >= '0' && cb <= '9'
		if da && db {
			ja, jb := ia, ib
			for ja < len(a) && a[ja] >= '0' && a[ja] <= '9' {
				ja++
			}
			for jb < len(b) && b[jb] >= '0' && b[jb] <= '9' {
				jb++
			}
			na, nb := strings.TrimLeft(a[ia:ja], "0"), strings.TrimLeft(b[ib:jb], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			ia, ib = ja, jb
			continue
		}
		if ca != cb {
			return ca < cb
		}
		ia++
		ib++
	}
	return len(a) < len(b)
}

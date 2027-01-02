package service

import (
	"crypto/sha1"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const TeacherClassName = "教师"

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

	resp, err := s.centerRequest(http.MethodGet, "/api/roster-entries?school="+url.QueryEscape(school), 30*time.Second)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return out, errors.New("数据中心拒绝访问名单，请确认机房绑定和学校设置")
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return out, fmt.Errorf("数据中心返回 %d：%s", resp.StatusCode, centerRespMessage(body))
	}
	var result struct {
		Code *int `json:"code"`
		Data struct {
			Students []CenterStudentOption `json:"students"`
			Teachers []CenterTeacherOption `json:"teachers"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&result); err != nil || result.Code == nil || *result.Code != 0 || result.Data.Students == nil || result.Data.Teachers == nil {
		return out, errors.New("数据中心返回的名单格式无效")
	}
	seenStudents := map[string]bool{}
	for _, row := range result.Data.Students {
		rowSchool := strings.TrimSpace(row.School)
		if rowSchool != school {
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

	seenTeachers := map[string]bool{}
	for _, row := range result.Data.Teachers {
		rowSchool := strings.TrimSpace(row.School)
		if rowSchool != school {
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

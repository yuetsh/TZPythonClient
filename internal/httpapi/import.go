package httpapi

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"tzpython/internal/service"
)

// parseStudentFile 按文件名与内容解析学生名单（CSV / JSON）。
func parseStudentFile(filename string, data []byte) ([]service.ImportRow, error) {
	name := strings.ToLower(strings.TrimSpace(filename))
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if strings.HasSuffix(name, ".json") || (len(trimmed) > 0 && trimmed[0] == '[') {
		return service.ParseStudentJSON(data)
	}
	return parseCSVStudents(data)
}

// parseCSVStudents 解析 CSV 名单，自动识别 UTF-8 / GBK(Excel) 编码。
// 支持按表头列名映射（学校/班级/姓名/准考证号/机房/密码，任意顺序）；
// 无表头时按旧格式 exam_no,name,class_name,room_id,password 解析。
func parseCSVStudents(data []byte) ([]service.ImportRow, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		dec := simplifiedchinese.GBK.NewDecoder()
		out, err := dec.Bytes(data)
		if err != nil {
			return nil, errors.New("文件编码无法识别，请使用 UTF-8 或 GBK 编码的 CSV")
		}
		data = bytes.TrimPrefix(out, []byte{0xEF, 0xBB, 0xBF})
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("CSV 解析失败: %v", err)
	}
	start := 0
	cols := map[string]int{}
	if len(records) > 0 {
		if m, ok := headerMap(records[0]); ok {
			cols = m
			start = 1
		}
	}
	// 无表头时按旧列顺序
	if len(cols) == 0 {
		cols = map[string]int{"exam_no": 0, "name": 1, "class_name": 2, "room_id": 3, "password": 4}
	}
	var rows []service.ImportRow
	for i := start; i < len(records); i++ {
		rec := records[i]
		empty := true
		for _, c := range rec {
			if strings.TrimSpace(c) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		get := func(key string) string {
			idx, ok := cols[key]
			if !ok || idx >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[idx])
		}
		rows = append(rows, service.ImportRow{
			ExamNo:    get("exam_no"),
			School:    get("school"),
			Name:      get("name"),
			ClassName: get("class_name"),
			RoomID:    get("room_id"),
		})
	}
	if len(rows) == 0 {
		return nil, errors.New("CSV 中没有有效数据")
	}
	return rows, nil
}

func headerMap(rec []string) (map[string]int, bool) {
	m := map[string]int{}
	for i, c := range rec {
		key := strings.ToLower(strings.TrimSpace(c))
		key = strings.TrimPrefix(key, "\ufeff")
		switch key {
		case "exam_no", "examno", "准考证号", "考号", "学号":
			m["exam_no"] = i
		case "name", "姓名", "学生姓名":
			m["name"] = i
		case "class_name", "classname", "class", "班级", "班级名称":
			m["class_name"] = i
		case "room_id", "roomid", "room", "room_name", "机房", "机房名称", "机房id", "机房ID":
			m["room_id"] = i
		case "school", "school_name", "学校", "学校名称":
			m["school"] = i
		case "password", "密码", "初始密码":
			m["password"] = i
		}
	}
	_, hasExam := m["exam_no"]
	_, hasName := m["name"]
	return m, hasExam || hasName
}

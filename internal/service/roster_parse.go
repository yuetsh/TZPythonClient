package service

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// ParseRosterFile 按文件名与内容解析名单（CSV / JSON / Excel）为导入行。
// CSV 自动识别 UTF-8 / GBK 编码，支持按表头列名映射（学校/班级/姓名/准考证号/机房）；
// 无表头时按旧格式 exam_no,name,class_name,room_id,password 解析。
func ParseRosterFile(filename string, data []byte) ([]ImportRow, error) {
	name := strings.ToLower(strings.TrimSpace(filename))
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	switch {
	case strings.HasSuffix(name, ".json") || (len(trimmed) > 0 && trimmed[0] == '['):
		return ParseStudentJSON(data)
	case strings.HasSuffix(name, ".xlsx"):
		records, err := parseXLSXRows(data)
		if err != nil {
			return nil, err
		}
		return parseRosterRecords(records)
	default:
		return parseCSVRoster(data)
	}
}

func parseCSVRoster(data []byte) ([]ImportRow, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		out, err := simplifiedchinese.GBK.NewDecoder().Bytes(data)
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
		if err == io.EOF {
			return nil, errors.New("CSV 中没有有效数据")
		}
		return nil, fmt.Errorf("CSV 解析失败: %v", err)
	}
	return parseRosterRecords(records)
}

func parseRosterRecords(records [][]string) ([]ImportRow, error) {
	start := 0
	cols := map[string]int{}
	if len(records) > 0 {
		if m, ok := rosterHeaderMap(records[0]); ok {
			cols = m
			start = 1
		}
	}
	// 无表头时按旧列顺序
	if len(cols) == 0 {
		cols = map[string]int{"exam_no": 0, "name": 1, "class_name": 2, "room_id": 3, "password": 4}
	}
	var rows []ImportRow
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
		rows = append(rows, ImportRow{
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

func rosterHeaderMap(rec []string) (map[string]int, bool) {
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

// ParseStudentJSON 解析 JSON 名单（支持英文与中文键名）。
func ParseStudentJSON(raw []byte) ([]ImportRow, error) {
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})))
	dec.UseNumber()
	var objs []map[string]any
	if err := dec.Decode(&objs); err != nil {
		return nil, fmt.Errorf("JSON 格式错误: %w", err)
	}
	rows := make([]ImportRow, 0, len(objs))
	for _, m := range objs {
		norm := make(map[string]any, len(m))
		for k, v := range m {
			norm[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(k, "\ufeff")))] = v
		}
		pick := func(keys ...string) string {
			for _, k := range keys {
				if v, ok := norm[k]; ok && v != nil {
					switch t := v.(type) {
					case string:
						if s := strings.TrimSpace(t); s != "" {
							return s
						}
					case json.Number:
						return t.String()
					case bool:
						return fmt.Sprint(t)
					}
				}
			}
			return ""
		}
		row := ImportRow{
			ExamNo:    pick("exam_no", "examno", "准考证号", "考号", "学号"),
			School:    pick("school", "school_name", "学校", "学校名称"),
			Name:      pick("name", "姓名", "学生姓名"),
			ClassName: pick("class_name", "classname", "class", "班级", "班级名称"),
			RoomID:    pick("room_id", "roomid", "room", "room_name", "机房", "机房名称", "机房id"),
		}
		if row.ExamNo == "" && row.Name == "" && row.School == "" && row.ClassName == "" && row.RoomID == "" {
			continue
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, errors.New("JSON 中没有有效数据")
	}
	return rows, nil
}

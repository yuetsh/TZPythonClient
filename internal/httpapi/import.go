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

// parseCSVStudents 解析 CSV 名单，自动识别 UTF-8 / GBK(Excel) 编码。
// 列顺序：exam_no,name,class_name,room_id,password（首行表头可省略，支持中英文表头）。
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
	if len(records) > 0 && isHeaderRow(records[0]) {
		start = 1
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
		get := func(idx int) string {
			if idx < len(rec) {
				return strings.TrimSpace(rec[idx])
			}
			return ""
		}
		rows = append(rows, service.ImportRow{
			ExamNo:    get(0),
			Name:      get(1),
			ClassName: get(2),
			RoomID:    get(3),
			Password:  get(4),
		})
	}
	if len(rows) == 0 {
		return nil, errors.New("CSV 中没有有效数据")
	}
	return rows, nil
}

func isHeaderRow(rec []string) bool {
	if len(rec) == 0 {
		return false
	}
	first := strings.ToLower(strings.TrimSpace(rec[0]))
	switch first {
	case "exam_no", "examno", "准考证号", "考号", "学号":
		return true
	}
	return false
}

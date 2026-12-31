package service

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

type xlsxRichText struct {
	T string `xml:"t"`
	R []struct {
		T string `xml:"t"`
	} `xml:"r"`
}

func (r xlsxRichText) text() string {
	var sb strings.Builder
	sb.WriteString(r.T)
	for _, run := range r.R {
		sb.WriteString(run.T)
	}
	return sb.String()
}

// parseXLSXRows 读取 .xlsx 工作簿中第一个工作表的单元格内容，按行列返回字符串表格。
// 仅依赖 Go 标准库解析 OOXML（zip + xml），支持共享字符串、内联字符串与数值单元格。
func parseXLSXRows(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("不是有效的 Excel (.xlsx) 文件")
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[strings.ToLower(strings.TrimPrefix(f.Name, "/"))] = f
	}
	readFile := func(name string) ([]byte, bool, error) {
		f, ok := files[strings.ToLower(name)]
		if !ok {
			return nil, false, nil
		}
		rc, err := f.Open()
		if err != nil {
			return nil, true, err
		}
		defer rc.Close()
		b, err := io.ReadAll(io.LimitReader(rc, 64<<20))
		return b, true, err
	}

	var shared []string
	if b, ok, err := readFile("xl/sharedStrings.xml"); err != nil {
		return nil, fmt.Errorf("读取共享字符串失败: %w", err)
	} else if ok {
		var doc struct {
			SI []xlsxRichText `xml:"si"`
		}
		if err := xml.Unmarshal(b, &doc); err != nil {
			return nil, fmt.Errorf("解析共享字符串失败: %w", err)
		}
		shared = make([]string, len(doc.SI))
		for i, si := range doc.SI {
			shared[i] = si.text()
		}
	}

	sheetPath := "xl/worksheets/sheet1.xml"
	wb, wbOK, err := readFile("xl/workbook.xml")
	if err != nil {
		return nil, fmt.Errorf("读取工作簿失败: %w", err)
	}
	rels, relsOK, err := readFile("xl/_rels/workbook.xml.rels")
	if err != nil {
		return nil, fmt.Errorf("读取工作簿关系失败: %w", err)
	}
	if wbOK && relsOK {
		if target := resolveXLSXSheetTarget(wb, rels); target != "" {
			sheetPath = target
		}
	}

	b, ok, err := readFile(sheetPath)
	if err != nil {
		return nil, fmt.Errorf("读取工作表失败: %w", err)
	}
	if !ok {
		return nil, errors.New("Excel 文件中没有工作表")
	}
	return parseXLSXSheet(b, shared)
}

func resolveXLSXSheetTarget(workbook, rels []byte) string {
	var wb struct {
		Sheets []struct {
			RID string `xml:"id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal(workbook, &wb); err != nil || len(wb.Sheets) == 0 || wb.Sheets[0].RID == "" {
		return ""
	}
	rid := wb.Sheets[0].RID
	var relDoc struct {
		Rel []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := xml.Unmarshal(rels, &relDoc); err != nil {
		return ""
	}
	for _, r := range relDoc.Rel {
		if r.ID != rid || r.Target == "" {
			continue
		}
		target := strings.ReplaceAll(r.Target, "\\", "/")
		target = strings.TrimPrefix(target, "/")
		if !strings.HasPrefix(strings.ToLower(target), "xl/") {
			target = path.Join("xl", target)
		}
		return path.Clean(target)
	}
	return ""
}

func parseXLSXSheet(data []byte, shared []string) ([][]string, error) {
	var doc struct {
		Rows []struct {
			Cells []struct {
				Ref  string       `xml:"r,attr"`
				Type string       `xml:"t,attr"`
				V    string       `xml:"v"`
				IS   xlsxRichText `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	out := make([][]string, 0, len(doc.Rows))
	for _, row := range doc.Rows {
		var rec []string
		nextIdx := 0
		for _, c := range row.Cells {
			idx := nextIdx
			if c.Ref != "" {
				if col, ok := xlsxColIndex(c.Ref); ok {
					idx = col
				}
			}
			for len(rec) <= idx {
				rec = append(rec, "")
			}
			val := ""
			switch c.Type {
			case "s":
				if n, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && n >= 0 && n < len(shared) {
					val = shared[n]
				}
			case "inlineStr":
				val = c.IS.text()
			case "b":
				if strings.TrimSpace(c.V) == "1" {
					val = "TRUE"
				} else {
					val = "FALSE"
				}
			default:
				val = xlsxNumericText(c.V)
			}
			rec[idx] = val
			nextIdx = idx + 1
		}
		for len(rec) > 0 && strings.TrimSpace(rec[len(rec)-1]) == "" {
			rec = rec[:len(rec)-1]
		}
		if len(rec) == 0 {
			continue
		}
		out = append(out, rec)
	}
	if len(out) == 0 {
		return nil, errors.New("Excel 中没有有效数据")
	}
	return out, nil
}

func xlsxColIndex(ref string) (int, bool) {
	col := 0
	has := false
	for _, r := range ref {
		switch {
		case r >= 'A' && r <= 'Z':
			col = col*26 + int(r-'A'+1)
			has = true
		case r >= 'a' && r <= 'z':
			col = col*26 + int(r-'a'+1)
			has = true
		default:
			if !has {
				return 0, false
			}
			return col - 1, true
		}
	}
	if !has {
		return 0, false
	}
	return col - 1, true
}

// xlsxNumericText 把数值单元格按纯文本输出（准考证号等字段应为文本）：
// 去掉多余的小数与科学计数法，保持原样返回普通整数文本。
func xlsxNumericText(v string) string {
	s := strings.TrimSpace(v)
	if s == "" {
		return ""
	}
	if strings.HasSuffix(s, ".0") && isXLSXInteger(s[:len(s)-2]) {
		return s[:len(s)-2]
	}
	if isXLSXInteger(s) {
		return s
	}
	if strings.ContainsAny(s, "eE") {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
	}
	return s
}

func isXLSXInteger(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '-' || s[0] == '+' {
		s = s[1:]
	}
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

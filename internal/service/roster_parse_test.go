package service

import (
	"archive/zip"
	"bytes"
	"strconv"
	"strings"
	"testing"
)

func buildTestXLSX(t *testing.T, rows [][]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	index := map[string]int{}
	var items []string
	var sheetRows strings.Builder
	for ri, row := range rows {
		rowNum := strconv.Itoa(ri + 1)
		sheetRows.WriteString(`<row r="` + rowNum + `">`)
		for ci, val := range row {
			idx, ok := index[val]
			if !ok {
				idx = len(items)
				index[val] = idx
				items = append(items, val)
			}
			ref := string(rune('A'+ci)) + rowNum
			sheetRows.WriteString(`<c r="` + ref + `" t="s"><v>` + strconv.Itoa(idx) + `</v></c>`)
		}
		sheetRows.WriteString(`</row>`)
	}
	var shared strings.Builder
	shared.WriteString(`<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	for _, item := range items {
		shared.WriteString(`<si><t>` + r.Replace(item) + `</t></si>`)
	}
	shared.WriteString(`</sst>`)
	add("xl/sharedStrings.xml", shared.String())
	add("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	add("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)
	add("xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`+sheetRows.String()+`</sheetData></worksheet>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseRosterFileXLSX(t *testing.T) {
	data := buildTestXLSX(t, [][]string{
		{"学校", "姓名", "班级"},
		{"椒江二职", "王老师", "教师"},
		{"临海职校", "李老师", ""},
	})
	rows, err := ParseRosterFile("教师名单.xlsx", data)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].School != "椒江二职" || rows[0].Name != "王老师" || rows[0].ClassName != "教师" {
		t.Fatalf("row0 = %+v", rows[0])
	}
	if _, err := ParseRosterFile("损坏.xlsx", []byte("not a zip")); err == nil {
		t.Fatal("invalid xlsx should fail")
	}
}

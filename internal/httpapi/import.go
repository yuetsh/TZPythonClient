package httpapi

import (
	"tzpython/internal/service"
)

// parseStudentFile 按文件名与内容解析学生名单（CSV / JSON）。
func parseStudentFile(filename string, data []byte) ([]service.ImportRow, error) {
	return service.ParseRosterFile(filename, data)
}

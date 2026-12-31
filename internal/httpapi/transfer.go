package httpapi

import (
	"io"
	"net/http"
)

const maxTransferImportSize = 300 << 20

// adminExportData 导出整机数据迁移包（ZIP 下载）。
func (s *Server) adminExportData(w http.ResponseWriter, r *http.Request) {
	data, filename, err := s.svc.ExportAllData()
	if err != nil {
		fail(w, http.StatusInternalServerError, 50000, "导出失败："+err.Error())
		return
	}
	s.svc.Audit(subjectOf(r), "data_export", filename)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// adminImportData 导入整机数据迁移包（覆盖本机业务数据）。
func (s *Server) adminImportData(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxTransferImportSize+4<<20)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		fail(w, http.StatusBadRequest, 40001, "数据包过大（最大 300 MB）或格式错误")
		return
	}
	if r.FormValue("confirm") != "导入数据" {
		fail(w, http.StatusBadRequest, 40001, "确认文本不正确")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "请选择要导入的数据包（.zip）")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxTransferImportSize+1))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "读取数据包失败")
		return
	}
	if len(data) > maxTransferImportSize {
		fail(w, http.StatusBadRequest, 40001, "数据包不能超过 300 MB")
		return
	}
	res, err := s.svc.ImportAllData(data, subjectOf(r))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "导入失败："+err.Error())
		return
	}
	ok(w, res)
}

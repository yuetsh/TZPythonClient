package service

import (
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"tzpython/internal/auth"
)

const maxUploadSize = 5 << 20

var uploadNameRe = regexp.MustCompile(`^[a-f0-9]{32}\.(png|jpg|gif|webp)$`)

var imageMimeExt = map[string]string{
	"image/png":  "png",
	"image/jpeg": "jpg",
	"image/gif":  "gif",
	"image/webp": "webp",
}

// SaveUpload 保存题干图片到数据目录 uploads/，返回可访问 URL /files/<name>。
func (s *Service) SaveUpload(filename string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("文件为空")
	}
	if len(data) > maxUploadSize {
		return "", errors.New("图片不能超过 5 MB")
	}
	mime := http.DetectContentType(data)
	ext, ok := imageMimeExt[mime]
	if !ok {
		return "", errors.New("仅支持 PNG / JPG / GIF / WEBP 图片")
	}
	id := auth.RandomToken(16)
	name := id + "." + ext
	dir := filepath.Join(s.dataDir, "uploads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		return "", err
	}
	_, err := s.db.Exec(`INSERT INTO uploads(id, filename, mime, size, path, created_at) VALUES(?,?,?,?,?,?)`,
		id, filename, mime, len(data), "uploads/"+name, nowStr())
	if err != nil {
		return "", err
	}
	return "/files/" + name, nil
}

// deleteUploadByURL 删除本次导入已保存但最终未入库的图片（失败回滚用，尽力而为）。
func (s *Service) deleteUploadByURL(url string) {
	name := strings.TrimPrefix(url, "/files/")
	if !uploadNameRe.MatchString(name) {
		return
	}
	_, _ = s.db.Exec(`DELETE FROM uploads WHERE path=?`, "uploads/"+name)
	_ = os.Remove(filepath.Join(s.dataDir, "uploads", name))
}

// cleanupUnreferencedUploads 清理没有任何试卷再引用的上传图片。
// 调用方需持有服务锁，避免与试卷导入/更新并发。
func (s *Service) cleanupUnreferencedUploads() {
	rows, err := s.db.Query(`SELECT path FROM uploads`)
	if err != nil {
		return
	}
	var paths []string
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil {
			paths = append(paths, p)
		}
	}
	rows.Close()
	for _, p := range paths {
		name := strings.TrimPrefix(p, "uploads/")
		if name == p || !uploadNameRe.MatchString(name) {
			continue
		}
		var refs int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM exams WHERE paper_json LIKE ?`, "%/files/"+name+"%").Scan(&refs); err != nil || refs > 0 {
			continue
		}
		_, _ = s.db.Exec(`DELETE FROM uploads WHERE path=?`, p)
		_ = os.Remove(filepath.Join(s.dataDir, "uploads", name))
	}
}

var _ = sql.ErrNoRows

// UploadFilePath 校验文件名合法性并返回磁盘路径。
func (s *Service) UploadFilePath(name string) (string, bool) {
	if !uploadNameRe.MatchString(name) {
		return "", false
	}
	var rel string
	if err := s.db.QueryRow(`SELECT path FROM uploads WHERE path=?`, "uploads/"+name).Scan(&rel); err != nil {
		return "", false
	}
	return filepath.Join(s.dataDir, "uploads", name), true
}

package service

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"tzpython/internal/model"
)

const (
	maxPaperImportSize = 60 << 20 // 导入文件（zip/json）上限
	maxImportJSONSize  = 10 << 20
	maxZipImageTotal   = 50 << 20
	maxZipImages       = 100
	maxZipEntries      = 1000
)

var (
	imgTagRe           = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	imgSrcRe           = regexp.MustCompile(`(?is)(\bsrc\s*=\s*)(?:"([^"]*)"|'([^']*)'|([^\s"'=<>]+))`)
	imagePlaceholderRe = regexp.MustCompile(`(?i)^\{\{\s*(?:img|image)\s*:\s*([^}]+?)\s*\}\}$`)
)

type zipImageFile struct {
	data []byte
	name string
	key  string
}

type paperImportCtx struct {
	svc        *Service
	isZip      bool
	jsonDir    string
	named      map[string]string
	zipImages  map[string]*zipImageFile
	zipBase    map[string]string
	zipBaseDup map[string]bool
	cache      map[string]string
	images     map[[sha256.Size]byte]string
	uploaded   []string
}

func newPaperImportCtx(svc *Service) *paperImportCtx {
	return &paperImportCtx{
		svc:        svc,
		named:      map[string]string{},
		zipImages:  map[string]*zipImageFile{},
		zipBase:    map[string]string{},
		zipBaseDup: map[string]bool{},
		cache:      map[string]string{},
	}
}

func (s *Service) importExamFileWithSource(filename string, data []byte, actor, source, centerPaperID, centerUpdatedAt string) (*Exam, error) {
	return s.importExamFileWithSourceVersion(filename, data, actor, source, centerPaperID, centerUpdatedAt, "")
}

func (s *Service) importExamFileWithSourceVersion(filename string, data []byte, actor, source, centerPaperID, centerUpdatedAt, centerPaperVersion string) (*Exam, error) {
	if len(data) == 0 {
		return nil, errors.New("文件为空")
	}
	if len(data) > maxPaperImportSize {
		return nil, fmt.Errorf("导入文件不能超过 %d MB", maxPaperImportSize>>20)
	}
	lower := strings.ToLower(strings.TrimSpace(filename))
	if strings.HasSuffix(lower, ".zip") || isZipMagic(data) {
		return s.importExamZip(filename, data, actor, source, centerPaperID, centerUpdatedAt, centerPaperVersion)
	}
	ctx := newPaperImportCtx(s)
	return s.importExamJSON(baseWithoutExt(filename), data, ctx, actor, source, centerPaperID, centerUpdatedAt, centerPaperVersion)
}

func isZipMagic(data []byte) bool {
	if len(data) < 4 || data[0] != 'P' || data[1] != 'K' {
		return false
	}
	return (data[2] == 3 && data[3] == 4) || (data[2] == 5 && data[3] == 6) || (data[2] == 7 && data[3] == 8)
}

func baseWithoutExt(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	ext := path.Ext(name)
	return strings.TrimSpace(strings.TrimSuffix(name, ext))
}

func isImageExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

func decodeZipName(name string) string {
	if utf8.ValidString(name) {
		return name
	}
	if out, err := simplifiedchinese.GBK.NewDecoder().Bytes([]byte(name)); err == nil {
		return string(out)
	}
	return name
}

func normZipPath(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimLeft(name, "/")
	cleaned := path.Clean(name)
	if cleaned == "." {
		return ""
	}
	return cleaned
}

func readZipEntry(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, errors.New("解压失败")
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, errors.New("解压失败")
	}
	if int64(len(b)) > limit {
		if limit == maxUploadSize {
			return nil, errors.New("图片不能超过 5 MB")
		}
		return nil, errors.New("JSON 文件不能超过 10 MB")
	}
	return b, nil
}

func (s *Service) importExamZip(filename string, data []byte, actor, source, centerPaperID, centerUpdatedAt, centerPaperVersion string) (*Exam, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("压缩包无法解析，请使用标准 ZIP 格式")
	}
	ctx := newPaperImportCtx(s)
	ctx.isZip = true
	var jsonName string
	var jsonData []byte
	var total int64
	entries := 0
	for _, f := range zr.File {
		entries++
		if entries > maxZipEntries {
			return nil, fmt.Errorf("压缩包内文件数量过多（最多 %d 个）", maxZipEntries)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		norm := normZipPath(decodeZipName(f.Name))
		if norm == "" || strings.HasPrefix(norm, "__MACOSX/") || strings.Contains(norm, "/__MACOSX/") {
			continue
		}
		base := path.Base(norm)
		if strings.HasPrefix(base, "._") || base == ".DS_Store" || strings.EqualFold(base, "Thumbs.db") {
			continue
		}
		ext := strings.ToLower(path.Ext(norm))
		switch {
		case ext == ".json":
			if jsonName != "" {
				return nil, fmt.Errorf("压缩包内只能包含一个 JSON 试卷文件（发现 %s 和 %s）", jsonName, norm)
			}
			b, err := readZipEntry(f, maxImportJSONSize)
			if err != nil {
				return nil, fmt.Errorf("%s：%v", norm, err)
			}
			jsonName, jsonData = norm, b
		case isImageExt(ext):
			if len(ctx.zipImages) >= maxZipImages {
				return nil, fmt.Errorf("压缩包内图片过多（最多 %d 张）", maxZipImages)
			}
			b, err := readZipEntry(f, maxUploadSize)
			if err != nil {
				return nil, fmt.Errorf("%s：%v", norm, err)
			}
			total += int64(len(b))
			if total > maxZipImageTotal {
				return nil, fmt.Errorf("压缩包内图片总大小不能超过 %d MB", maxZipImageTotal>>20)
			}
			key := strings.ToLower(norm)
			if _, exists := ctx.zipImages[key]; exists {
				return nil, fmt.Errorf("压缩包内存在重复文件：%s", norm)
			}
			ctx.zipImages[key] = &zipImageFile{data: b, name: base, key: key}
			bk := strings.ToLower(base)
			if prev, ok := ctx.zipBase[bk]; ok {
				if prev != key {
					ctx.zipBaseDup[bk] = true
				}
			} else {
				ctx.zipBase[bk] = key
			}
		}
	}
	if jsonName == "" {
		return nil, errors.New("压缩包内未找到 JSON 试卷文件（如 paper.json）")
	}
	if dir := path.Dir(jsonName); dir != "." {
		ctx.jsonDir = dir
	}
	return s.importExamJSON(baseWithoutExt(filename), jsonData, ctx, actor, source, centerPaperID, centerUpdatedAt, centerPaperVersion)
}

func (s *Service) importExamJSON(fallbackTitle string, data []byte, ctx *paperImportCtx, actor, source, centerPaperID, centerUpdatedAt, centerPaperVersion string) (exam *Exam, err error) {
	defer func() {
		if err != nil {
			ctx.cleanup()
		}
	}()
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var raw struct {
		Title           string            `json:"title"`
		DurationMin     int               `json:"duration_min"`
		RoomID          string            `json:"room_id"`
		MultiplePartial bool              `json:"multiple_partial"`
		Images          map[string]string `json:"images"`
		Paper           json.RawMessage   `json:"paper"`
		Questions       json.RawMessage   `json:"questions"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("试卷 JSON 解析失败：%v", err)
	}
	var paper model.Paper
	trimmed := func(b json.RawMessage) string { return string(bytes.TrimSpace(b)) }
	if len(raw.Paper) > 0 && trimmed(raw.Paper) != "null" {
		if err := json.Unmarshal(raw.Paper, &paper); err != nil {
			return nil, fmt.Errorf("试卷 JSON 解析失败：%v", err)
		}
	} else if len(raw.Questions) > 0 && trimmed(raw.Questions) != "null" {
		if err := json.Unmarshal(raw.Questions, &paper.Questions); err != nil {
			return nil, fmt.Errorf("试卷 JSON 解析失败：%v", err)
		}
		paper.MultiplePartial = raw.MultiplePartial
	} else {
		return nil, errors.New("未找到题目数据（需要 paper.questions 或 questions 数组）")
	}
	addNamed := func(m map[string]string) {
		for k, v := range m {
			if strings.TrimSpace(v) != "" {
				ctx.named[k] = strings.TrimSpace(v)
			}
		}
	}
	addNamed(raw.Images)
	addNamed(paper.Images)
	for i := range paper.Questions {
		addNamed(paper.Questions[i].Images)
	}
	// 从查找旧图到保存试卷持有同一把锁，避免并发同步删除已复用的图片。
	s.mu.Lock()
	defer s.mu.Unlock()
	if source == ExamSourceCenter && centerPaperID != "" {
		// 同版本直接返回，保留判分结果，避免重复写入附件。
		var existing string
		err := s.db.QueryRow(`SELECT id FROM exams WHERE source='center' AND center_paper_id=? AND center_paper_version=? AND center_updated_at=? AND center_paper_version<>'' LIMIT 1`, centerPaperID, centerPaperVersion, centerUpdatedAt).Scan(&existing)
		if err == nil {
			return s.GetExam(existing)
		}
		if err != sql.ErrNoRows {
			return nil, err
		}
		ctx.indexPaperImages(centerPaperID)
	}
	for i := range paper.Questions {
		q := &paper.Questions[i]
		label := fmt.Sprintf("第 %d 题", i+1)
		if strings.TrimSpace(q.ID) != "" {
			label = "题目 " + strings.TrimSpace(q.ID)
		}
		newStem, rerr := ctx.rewriteStem(q.Stem, label)
		if rerr != nil {
			return nil, rerr
		}
		q.Stem = newStem
		q.Images = nil
	}
	paper.Images = nil
	title := strings.TrimSpace(raw.Title)
	if title == "" {
		title = fallbackTitle
	}
	if title == "" {
		title = "导入试卷"
	}
	dur := raw.DurationMin
	if dur <= 0 {
		dur = 60
	}
	if source == ExamSourceCenter {
		// 数据中心下发的试卷不保留正确答案，答案仅在考后向数据中心获取用于判分。
		paper = *HidePaperAnswers(&paper)
	}
	return s.saveExamLocked(ExamInput{
		Title:       title,
		DurationMin: dur,
		RoomID:      strings.TrimSpace(raw.RoomID),
		Paper:       paper,
	}, actor, source, centerPaperID, centerUpdatedAt, centerPaperVersion)
}

func (c *paperImportCtx) cleanup() {
	for _, u := range c.uploaded {
		c.svc.deleteUploadByURL(u)
	}
	c.uploaded = nil
}

func (c *paperImportCtx) rewriteStem(stem, label string) (string, error) {
	if !strings.Contains(strings.ToLower(stem), "<img") {
		return stem, nil
	}
	var firstErr error
	out := imgTagRe.ReplaceAllStringFunc(stem, func(tag string) string {
		if firstErr != nil {
			return tag
		}
		loc := imgSrcRe.FindStringSubmatchIndex(tag)
		if loc == nil {
			return tag
		}
		var vs, ve int
		switch {
		case loc[4] >= 0:
			vs, ve = loc[4], loc[5]
		case loc[6] >= 0:
			vs, ve = loc[6], loc[7]
		default:
			vs, ve = loc[8], loc[9]
		}
		newSrc, changed, err := c.resolveImageRef(tag[vs:ve])
		if err != nil {
			firstErr = fmt.Errorf("%s：%v", label, err)
			return tag
		}
		if !changed {
			return tag
		}
		return tag[:vs] + newSrc + tag[ve:]
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}

func (c *paperImportCtx) resolveImageRef(src string) (string, bool, error) {
	raw := strings.TrimSpace(html.UnescapeString(src))
	if raw == "" {
		return src, false, nil
	}
	if strings.HasPrefix(raw, "/files/") {
		return src, false, nil
	}
	if strings.HasPrefix(strings.ToLower(raw), "data:") {
		u, err := c.uploadDataURI(raw)
		if err != nil {
			return "", false, err
		}
		return u, true, nil
	}
	key := raw
	explicit := false
	if m := imagePlaceholderRe.FindStringSubmatch(raw); m != nil {
		key = strings.TrimSpace(m[1])
		explicit = true
	}
	if val, ok := c.named[key]; ok {
		u, err := c.resolveNamedValue(val)
		if err != nil {
			return "", false, fmt.Errorf("图片「%s」无效：%v", key, err)
		}
		return u, true, nil
	}
	if explicit {
		return "", false, fmt.Errorf("图片「%s」未在 images 中定义", key)
	}
	if c.isZip {
		img, k, ok := c.lookupZipImage(raw)
		if ok {
			u, err := c.uploadZipImage(k, img)
			if err != nil {
				return "", false, err
			}
			return u, true, nil
		}
		return "", false, fmt.Errorf("压缩包内找不到图片「%s」（请确认 JSON 中的路径与压缩包内文件路径一致）", raw)
	}
	return "", false, fmt.Errorf("图片「%s」无法识别：请使用 data:image/... 内嵌图片、在 images 中定义名称，或导入包含图片的 .zip 压缩包", raw)
}

func (c *paperImportCtx) resolveNamedValue(val string) (string, error) {
	v := strings.TrimSpace(val)
	if v == "" {
		return "", errors.New("图片数据为空")
	}
	if strings.HasPrefix(strings.ToLower(v), "data:") {
		return c.uploadDataURI(v)
	}
	if strings.HasPrefix(v, "/files/") {
		return v, nil
	}
	if c.isZip {
		img, k, ok := c.lookupZipImage(v)
		if !ok {
			return "", fmt.Errorf("在压缩包内找不到图片文件「%s」", v)
		}
		return c.uploadZipImage(k, img)
	}
	return "", errors.New("需要为 base64 编码的 data:image/... 或 /files/...")
}

func (c *paperImportCtx) lookupZipImage(src string) (*zipImageFile, string, bool) {
	try := func(s string) (*zipImageFile, string, bool) {
		p := normZipPath(s)
		if p == "" {
			return nil, "", false
		}
		var candidates []string
		if c.jsonDir != "" {
			candidates = append(candidates, normZipPath(c.jsonDir+"/"+p))
		}
		candidates = append(candidates, p)
		for _, cand := range candidates {
			k := strings.ToLower(cand)
			if img, ok := c.zipImages[k]; ok {
				return img, k, true
			}
		}
		base := strings.ToLower(path.Base(p))
		if k, ok := c.zipBase[base]; ok && !c.zipBaseDup[base] {
			if img, ok := c.zipImages[k]; ok {
				return img, k, true
			}
		}
		return nil, "", false
	}
	if img, k, ok := try(src); ok {
		return img, k, true
	}
	if unescaped, err := url.PathUnescape(src); err == nil && unescaped != src {
		return try(unescaped)
	}
	return nil, "", false
}

// 复用同卷中内容未变的配图，避免学生端把随机生成的新图片地址当作题目勘误。
func (c *paperImportCtx) indexPaperImages(paperID string) {
	c.images = make(map[[sha256.Size]byte]string)
	var doc string
	if err := c.svc.db.QueryRow(`SELECT paper_json FROM exams WHERE center_paper_id=?`, paperID).Scan(&doc); err != nil {
		return
	}
	seen := make(map[string]bool)
	for _, u := range uploadedURLRe.FindAllString(doc, -1) {
		if seen[u] {
			continue
		}
		seen[u] = true
		if file, ok := c.svc.UploadFilePath(strings.TrimPrefix(u, "/files/")); ok {
			if data, err := os.ReadFile(file); err == nil {
				c.images[sha256.Sum256(data)] = u
			}
		}
	}
}

func (c *paperImportCtx) saveImage(name string, data []byte) (string, error) {
	digest := sha256.Sum256(data)
	if u, ok := c.images[digest]; ok {
		return u, nil
	}
	u, err := c.svc.SaveUpload(name, data)
	if err != nil {
		return "", err
	}
	if c.images != nil {
		c.images[digest] = u
	}
	c.uploaded = append(c.uploaded, u)
	return u, nil
}

func (c *paperImportCtx) uploadZipImage(key string, img *zipImageFile) (string, error) {
	if u, ok := c.cache["zip:"+key]; ok {
		return u, nil
	}
	u, err := c.saveImage(img.name, img.data)
	if err != nil {
		return "", fmt.Errorf("图片 %s 无效：%v", img.name, err)
	}
	c.cache["zip:"+key] = u
	return u, nil
}

func (c *paperImportCtx) uploadDataURI(raw string) (string, error) {
	if u, ok := c.cache[raw]; ok {
		return u, nil
	}
	data, name, err := decodeImageDataURI(raw)
	if err != nil {
		return "", err
	}
	u, err := c.saveImage(name, data)
	if err != nil {
		return "", err
	}
	c.cache[raw] = u
	return u, nil
}

func decodeImageDataURI(s string) ([]byte, string, error) {
	if len(s) < 5 || !strings.EqualFold(s[:5], "data:") {
		return nil, "", errors.New("不是 data URI")
	}
	comma := strings.IndexByte(s, ',')
	if comma < 0 {
		return nil, "", errors.New("图片 data URI 格式无效")
	}
	meta := s[5:comma]
	semi := strings.LastIndexByte(meta, ';')
	if semi < 0 || !strings.EqualFold(strings.TrimSpace(meta[semi+1:]), "base64") {
		return nil, "", errors.New("图片 data URI 仅支持 base64 编码")
	}
	mime := strings.ToLower(strings.TrimSpace(meta[:semi]))
	var ext string
	switch mime {
	case "image/png":
		ext = "png"
	case "image/jpeg", "image/jpg":
		ext = "jpg"
	case "image/gif":
		ext = "gif"
	case "image/webp":
		ext = "webp"
	default:
		return nil, "", fmt.Errorf("不支持的图片类型 %s（仅支持 PNG / JPG / GIF / WEBP）", mime)
	}
	b64 := s[comma+1:]
	var sb strings.Builder
	sb.Grow(len(b64))
	for i := 0; i < len(b64); i++ {
		ch := b64[i]
		if ch == ' ' || ch == '\n' || ch == '\r' || ch == '\t' {
			continue
		}
		sb.WriteByte(ch)
	}
	clean := sb.String()
	if len(clean) > (maxUploadSize/3+1)*4+16 {
		return nil, "", errors.New("图片不能超过 5 MB")
	}
	data, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(clean)
		if err != nil {
			return nil, "", errors.New("图片 base64 数据无效")
		}
	}
	if len(data) == 0 {
		return nil, "", errors.New("图片内容为空")
	}
	if len(data) > maxUploadSize {
		return nil, "", errors.New("图片不能超过 5 MB")
	}
	return data, "image." + ext, nil
}

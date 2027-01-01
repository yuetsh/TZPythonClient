package service

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

const tinyPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Y9Z7wAAAABJRU5ErkJggg=="

func newImportTestService(t *testing.T) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	return New(db, dir, "test", nil), dir
}

func makeZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range files {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func uploadCount(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "uploads"))
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func TestImportExamJSONWithImages(t *testing.T) {
	svc, dir := newImportTestService(t)
	paper := `{
	  "title": "图片测试卷",
	  "duration_min": 45,
	  "images": {"fig1": "data:image/png;base64,` + tinyPNGBase64 + `"},
	  "paper": {
	    "questions": [
	      {"id": "q1", "type": "single",
	       "stem": "<p>看图</p><img src=\"fig1\"><img src=\"data:image/png;base64,` + tinyPNGBase64 + `\">",
	       "score": 5,
	       "options": [{"key": "A", "text": "a"}, {"key": "B", "text": "b"}],
	       "answer": ["A"]}
	    ]
	  }
	}`
	e, err := svc.importExamFileWithSource("图片测试卷.json", []byte(paper), "admin", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "图片测试卷" || e.DurationMin != 45 || e.QuestionCount != 1 {
		t.Fatalf("unexpected exam: %+v", e)
	}
	stem := e.Paper.Questions[0].Stem
	if !strings.Contains(stem, `src="/files/`) {
		t.Fatalf("image src not rewritten: %s", stem)
	}
	if strings.Contains(stem, "data:image") || strings.Contains(stem, `src="fig1"`) {
		t.Fatalf("stem still contains unresolved image: %s", stem)
	}
	if uploadCount(t, dir) != 1 {
		t.Fatalf("expected 1 uploaded image (same data URI reused), got %d", uploadCount(t, dir))
	}
}

func TestImportExamZipWithImages(t *testing.T) {
	svc, dir := newImportTestService(t)
	png, err := base64.StdEncoding.DecodeString(tinyPNGBase64)
	if err != nil {
		t.Fatal(err)
	}
	paper := `{
	  "paper": {
	    "questions": [
	      {"id": "q1", "type": "judge",
	       "stem": "<p>如图：</p><img src=\"images/fig1.png\"><img src=\"{{image:fig2}}\">",
	       "images": {"fig2": "fig2.png"},
	       "score": 5, "answer": true}
	    ]
	  }
	}`
	z := makeZip(t, map[string][]byte{
		"paper/paper.json":      []byte(paper),
		"paper/images/fig1.png": png,
		"paper/fig2.png":        png,
		"paper/readme.txt":      []byte("ignore me"),
	})
	e, err := svc.importExamFileWithSource("模拟卷（一）.zip", z, "admin", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "模拟卷（一）" || e.QuestionCount != 1 {
		t.Fatalf("unexpected exam: %+v", e)
	}
	stem := e.Paper.Questions[0].Stem
	if strings.Count(stem, `src="/files/`) != 2 {
		t.Fatalf("expected 2 rewritten images, got: %s", stem)
	}
	if uploadCount(t, dir) != 2 {
		t.Fatalf("expected 2 uploaded images, got %d", uploadCount(t, dir))
	}
}

func TestImportExamZipMissingImageCleansUploads(t *testing.T) {
	svc, dir := newImportTestService(t)
	png, err := base64.StdEncoding.DecodeString(tinyPNGBase64)
	if err != nil {
		t.Fatal(err)
	}
	paper := `{
	  "questions": [
	    {"id": "q1", "type": "judge",
	     "stem": "<p><img src=\"a.png\"><img src=\"missing.png\"></p>",
	     "score": 5, "answer": true}
	  ]
	}`
	z := makeZip(t, map[string][]byte{
		"paper.json": []byte(paper),
		"a.png":      png,
	})
	_, err = svc.importExamFileWithSource("bad.zip", z, "admin", "", "", "")
	if err == nil || !strings.Contains(err.Error(), "missing.png") {
		t.Fatalf("expected missing image error, got %v", err)
	}
	if uploadCount(t, dir) != 0 {
		t.Fatalf("uploaded image should be removed on failed import, got %d", uploadCount(t, dir))
	}
}

func TestImportExamplePaperZips(t *testing.T) {
	cases := []struct {
		file         string
		questions    int
		uploads      int
		imgQuestions int
	}{
		{"test-paper-images.zip", 24, 7, 7},
		{"test-paper-no-images.zip", 37, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			svc, dir := newImportTestService(t)
			data, err := os.ReadFile(filepath.Join("..", "..", "examples", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			e, err := svc.importExamFileWithSource(tc.file, data, "admin", "", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if e.QuestionCount != tc.questions || e.TotalScore != 100 {
				t.Fatalf("unexpected exam stats: questions=%d total=%.0f", e.QuestionCount, e.TotalScore)
			}
			if uploadCount(t, dir) != tc.uploads {
				t.Fatalf("expected %d uploaded images, got %d", tc.uploads, uploadCount(t, dir))
			}
			imgQuestions := 0
			for _, q := range e.Paper.Questions {
				if strings.Contains(q.Stem, `src="/files/`) {
					imgQuestions++
				}
			}
			if imgQuestions != tc.imgQuestions {
				t.Fatalf("expected %d questions with images, got %d", tc.imgQuestions, imgQuestions)
			}
		})
	}
}

func TestImportExamZipWithoutImages(t *testing.T) {
	svc, dir := newImportTestService(t)
	paper := `{
	  "title": "无图测试卷",
	  "paper": {
	    "questions": [
	      {"id": "q1", "type": "judge", "stem": "<p>Python 使用缩进表示代码块。</p>", "score": 10, "answer": true}
	    ]
	  }
	}`
	z := makeZip(t, map[string][]byte{"paper.json": []byte(paper)})
	e, err := svc.importExamFileWithSource("无图测试卷.zip", z, "admin", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "无图测试卷" || e.QuestionCount != 1 || e.TotalScore != 10 {
		t.Fatalf("unexpected exam: %+v", e)
	}
	if uploadCount(t, dir) != 0 {
		t.Fatalf("expected no uploads, got %d", uploadCount(t, dir))
	}
}

func TestImportExamZipValidationErrorCleansUploads(t *testing.T) {
	svc, dir := newImportTestService(t)
	png, err := base64.StdEncoding.DecodeString(tinyPNGBase64)
	if err != nil {
		t.Fatal(err)
	}
	paper := `{
	  "questions": [
	    {"id": "q1", "type": "single",
	     "stem": "<p><img src=\"a.png\"></p>",
	     "score": 5, "options": [{"key": "A", "text": "a"}], "answer": ["A"]}
	  ]
	}`
	z := makeZip(t, map[string][]byte{
		"paper.json": []byte(paper),
		"a.png":      png,
	})
	if _, err := svc.importExamFileWithSource("bad.zip", z, "admin", "", "", ""); err == nil {
		t.Fatal("expected validation error")
	}
	if uploadCount(t, dir) != 0 {
		t.Fatalf("uploaded image should be removed on failed save, got %d", uploadCount(t, dir))
	}
}

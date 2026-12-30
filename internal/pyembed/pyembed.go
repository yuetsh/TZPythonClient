package pyembed

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const MarkerVersion = "3.8.10"

// Extract 把内嵌的 Python embeddable 压缩包解压到 dataDir/python38。
// 已解压且版本一致时直接返回。
func Extract(zipData []byte, dataDir string) (pythonExe string, err error) {
	target := filepath.Join(dataDir, "python38")
	marker := filepath.Join(target, ".version")
	exe := filepath.Join(target, "python.exe")
	if b, e := os.ReadFile(marker); e == nil && strings.TrimSpace(string(b)) == MarkerVersion {
		if _, e2 := os.Stat(exe); e2 == nil {
			return exe, nil
		}
	}
	_ = os.RemoveAll(target)
	if err := os.MkdirAll(target, 0o755); err != nil {
		return "", err
	}
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return "", fmt.Errorf("解析内嵌 Python 压缩包失败: %w", err)
	}
	cleanTarget := filepath.Clean(target)
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		dest := filepath.Join(target, name)
		if !strings.HasPrefix(filepath.Clean(dest), cleanTarget+string(os.PathSeparator)) && filepath.Clean(dest) != cleanTarget {
			continue // 防 zip slip
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return "", err
		}
		if _, err := io.Copy(out, rc); err != nil {
			out.Close()
			rc.Close()
			return "", err
		}
		out.Close()
		rc.Close()
	}
	if err := os.WriteFile(marker, []byte(MarkerVersion), 0o644); err != nil {
		return "", err
	}
	if _, err := os.Stat(exe); err != nil {
		return "", fmt.Errorf("解压后未找到 python.exe: %w", err)
	}
	return exe, nil
}

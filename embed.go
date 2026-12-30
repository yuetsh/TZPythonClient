package tzpython

import (
	"embed"
	"io/fs"
)

//go:embed all:web/dist
var webDistFS embed.FS

//go:embed migrations
var migrationsFS embed.FS

//go:embed third_party/python-3.8.10-embed-amd64.zip
var pythonZip []byte

// MigrationsFS 内嵌的数据库迁移文件。
var MigrationsFS = migrationsFS

// PythonZip 内嵌的 Python 3.8.10 embeddable 压缩包。
var PythonZip = pythonZip

// DistFS 内嵌的前端构建产物（web/dist）。
func DistFS() fs.FS {
	sub, err := fs.Sub(webDistFS, "web/dist")
	if err != nil {
		panic(err)
	}
	return sub
}

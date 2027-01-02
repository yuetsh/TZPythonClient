package tzpython

import (
	"embed"
	"io/fs"
)

//go:embed all:web/dist
var webDistFS embed.FS

//go:embed migrations
var migrationsFS embed.FS

// MigrationsFS 内嵌的数据库迁移文件。
var MigrationsFS = migrationsFS

// DistFS 内嵌的前端构建产物（web/dist）。
func DistFS() fs.FS {
	sub, err := fs.Sub(webDistFS, "web/dist")
	if err != nil {
		panic(err)
	}
	return sub
}

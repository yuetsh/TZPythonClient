package config

import (
	"os"
	"path/filepath"
)

// AppName 程序显示名称。
const AppName = "台州市中职Python技能测试程序"

// Version 由 main 注入（构建时可用 -ldflags 覆盖）。
var Version = "0.2.1"

func DefaultDataDir() string {
	if d, err := os.UserCacheDir(); err == nil && d != "" {
		return filepath.Join(d, "tzpython")
	}
	return filepath.Join(".", "tzpython-data")
}

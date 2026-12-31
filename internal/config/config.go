package config

import (
	"os"
	"path/filepath"
)

// AppName 程序显示名称。
const AppName = "台州市中职Python技能测试程序"

// Version 由 main 注入（构建时可用 -ldflags 覆盖）。
var Version = "0.2.1"

type Config struct {
	DataDir   string
	Port      int
	NoBrowser bool
}

func DefaultDataDir() string {
	if d, err := os.UserCacheDir(); err == nil && d != "" {
		return filepath.Join(d, "tzpython")
	}
	return filepath.Join(".", "tzpython-data")
}

func (c *Config) DBPath() string     { return filepath.Join(c.DataDir, "app.db") }
func (c *Config) UploadsDir() string { return filepath.Join(c.DataDir, "uploads") }
func (c *Config) LogsDir() string    { return filepath.Join(c.DataDir, "logs") }
func (c *Config) PythonDir() string  { return filepath.Join(c.DataDir, "python38") }

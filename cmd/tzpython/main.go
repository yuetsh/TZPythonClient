package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"tzpython"
	"tzpython/internal/config"
	"tzpython/internal/httpapi"
	"tzpython/internal/pyembed"
	"tzpython/internal/service"
	"tzpython/internal/store"
)

func fatal(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Print(msg)
	showError(msg)
	os.Exit(1)
}

func main() {
	var (
		dataDir     = flag.String("data-dir", "", "数据目录（默认 %LOCALAPPDATA%\\tzpython 或 ~/.cache/tzpython）")
		port        = flag.Int("port", 8080, "监听端口（默认 8080，被占用时自动顺延）")
		noBrowser   = flag.Bool("no-browser", false, "启动后不自动打开浏览器")
		resetAdmin  = flag.Bool("reset-admin", false, "重置管理员密码为随机密码并退出")
		showVersion = flag.Bool("version", false, "显示版本号并退出")
	)
	flag.Parse()
	if *showVersion {
		notifyUser(config.AppName, config.Version)
		return
	}

	dir := *dataDir
	if dir == "" {
		dir = config.DefaultDataDir()
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		showError("数据目录无效: " + err.Error())
		os.Exit(1)
	}
	dir = absDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		showError("创建数据目录失败: " + err.Error())
		os.Exit(1)
	}
	_ = os.MkdirAll(filepath.Join(dir, "uploads"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "logs"), 0o755)

	// Windows 托盘模式单实例：已在运行时唤起管理台页面后退出（重置密码等管理命令除外）
	if !*resetAdmin && activateExistingInstance(dir) {
		return
	}

	// 日志写入文件；控制台版本（或非 Windows）同时输出到标准输出
	logPath := filepath.Join(dir, "logs", "app.log")
	logFile, lerr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if lerr == nil {
		log.SetOutput(logOutput(logFile))
		defer logFile.Close()
	} else {
		log.SetOutput(logOutput(nil))
	}
	log.SetFlags(log.LstdFlags)
	log.Printf("========== %s v%s ==========", config.AppName, config.Version)

	db, err := store.Open(filepath.Join(dir, "app.db"))
	if err != nil {
		fatal("打开数据库失败: %v", err)
	}
	defer db.Close()
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		fatal("数据库迁移失败: %v", err)
	}

	// 首次启动解压内嵌 Python 3.8（Windows 版运行时，仅 Windows 使用）
	if runtime.GOOS == "windows" {
		if _, err := pyembed.Extract(tzpython.PythonZip, dir); err != nil {
			log.Printf("解压内嵌 Python 失败: %v（可在管理台设置 python_path）", err)
		}
	}

	svc := service.New(db, dir, config.Version, log.Printf)
	if *resetAdmin {
		pw, err := svc.ResetAdminPassword()
		if err != nil {
			fatal("重置管理员密码失败: %v", err)
		}
		pwPath := filepath.Join(dir, "initial_admin_password.txt")
		_ = os.WriteFile(pwPath, []byte(pw+"\n"), 0o600)
		notifyUser("管理员密码已重置", fmt.Sprintf("管理员账号: %s\n新密码: %s\n（已写入 %s）", service.DefaultAdminUser, pw, pwPath))
		return
	}

	needsSetup, err := svc.NeedsSetup()
	if err != nil {
		fatal("检查管理员账号失败: %v", err)
	}
	svc.RefreshPython()
	svc.Start()
	defer svc.Stop()

	// 选择可用端口
	ln, actualPort, err := listenWithFallback(*port)
	if err != nil {
		fatal("监听端口失败: %v", err)
	}
	// 记录实际端口，供再次双击 exe 时定位已运行的服务
	portPath := filepath.Join(dir, "runtime_port.txt")
	_ = os.WriteFile(portPath, []byte(strconv.Itoa(actualPort)), 0o644)
	defer os.Remove(portPath)

	svc.SetPort(actualPort)
	info := svc.Info(config.AppName)
	adminURL := fmt.Sprintf("http://127.0.0.1:%d/admin", actualPort)
	log.Printf("数据目录: %s", dir)
	log.Printf("管理台地址（教师机本机）: %s", adminURL)
	if needsSetup {
		log.Printf("======================================================")
		log.Printf(" 首次使用：请在教师机本机浏览器打开上面的管理台地址，")
		log.Printf(" 按页面提示设置管理员账号和密码（仅本机可操作）。")
		log.Printf("======================================================")
	}
	for _, u := range info.StudentURLs {
		log.Printf("学生访问地址: %s", u)
	}
	log.Printf("Python: %s", info.PythonPath)

	srv := &http.Server{
		Handler:           httpapi.New(svc, config.AppName, tzpython.DistFS()).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP 服务退出: %v", err)
		}
	}()

	if !*noBrowser && os.Getenv("TZPYTHON_NO_BROWSER") == "" {
		go func() {
			time.Sleep(400 * time.Millisecond)
			openBrowser(adminURL)
		}()
	}

	// 非 Windows：等待 Ctrl+C；Windows：托盘常驻，右键菜单“退出”结束
	waitForExit(adminURL, dir)

	log.Printf("正在关闭...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = srv.Shutdown(ctx)
	cancel()
}

func listenWithFallback(start int) (net.Listener, int, error) {
	var lastErr error
	for p := start; p < start+30; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
		if err == nil {
			if p != start {
				log.Printf("端口 %d 被占用，已改用 %d", start, p)
			}
			return ln, p, nil
		}
		lastErr = err
	}
	return nil, 0, lastErr
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

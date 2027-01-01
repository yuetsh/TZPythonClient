package judge

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const (
	OutputLimit        = 64 * 1024
	DefaultTimeLimitMS = 2000
	MaxTimeLimitMS     = 10000
)

type RunResult struct {
	SystemError bool   // 运行环境异常，不属于学生代码错误
	Status      string // success / failed / timeout / error
	ExitCode    int
	Stdout      string
	Stderr      string
	DurationMS  int
	Reason      string // 附加说明（如命中黑名单、Python 缺失）
}

var blockedPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?m)\b(?:import|from)\s+(?:os|subprocess|socket|ctypes|winreg|urllib|requests|httpx|ftplib|smtplib|shutil|multiprocessing|http|importlib|pickle|marshal|pathlib|glob|tempfile|builtins|inspect)\b`),
	regexp.MustCompile(`\b__import__\s*\(`),
	regexp.MustCompile(`\b(?:eval|exec|compile|open|breakpoint)\s*\(`),
	regexp.MustCompile(`\bos\s*\.`),
}

// CheckCode 对代码做基础黑名单检查，返回拒绝原因；空字符串表示通过。
func CheckCode(code string) string {
	for _, re := range blockedPatterns {
		if re.MatchString(code) {
			return "代码包含不允许的调用：" + re.FindString(code)
		}
	}
	return ""
}

// checkPythonExecutable 校验解释器路径确实指向可执行文件，避免把目录/无权限文件当解释器启动。
func checkPythonExecutable(python string) error {
	if strings.TrimSpace(python) == "" {
		return errors.New("未找到 Python 运行环境")
	}
	fi, err := os.Stat(python)
	if err != nil || fi.IsDir() {
		return errors.New("未找到 Python 运行环境")
	}
	if runtime.GOOS != "windows" && fi.Mode()&0o111 == 0 {
		return errors.New("Python 运行环境不可执行")
	}
	return nil
}

// ResolvePython 按优先级定位 Python 可执行文件：
// 1. configured（管理台配置） 2. dataDir/python38（内嵌解压） 3. PATH 中的 python/python3
func ResolvePython(configured, dataDir string) (string, error) {
	if configured != "" {
		if checkPythonExecutable(configured) == nil {
			return configured, nil
		}
	}
	// 内嵌的 python.exe 是 Windows 版，仅在 Windows 上可用
	if runtime.GOOS == "windows" {
		embedded := filepath.Join(dataDir, "python38", "python.exe")
		if checkPythonExecutable(embedded) == nil {
			return embedded, nil
		}
	}
	for _, name := range []string{"python", "python3"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", errors.New("未找到 Python 运行环境")
}

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len() < l.limit {
		remain := l.limit - l.buf.Len()
		if len(p) > remain {
			l.buf.Write(p[:remain])
			l.truncated = true
		} else {
			l.buf.Write(p)
		}
	} else if len(p) > 0 {
		l.truncated = true
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string {
	if l.truncated {
		return l.buf.String() + "\n...[输出过长已截断]"
	}
	return l.buf.String()
}

// RunPython 在临时目录执行学生代码。timeoutMS<=0 用默认值，上限 MaxTimeLimitMS。
func RunPython(ctx context.Context, python, code, input string, timeoutMS int) RunResult {
	if strings.TrimSpace(code) == "" {
		return RunResult{Status: "failed", ExitCode: -1, Stderr: "未作答", Reason: "未作答"}
	}
	if reason := CheckCode(code); reason != "" {
		return RunResult{Status: "error", ExitCode: -1, Stderr: reason, Reason: reason}
	}
	if err := checkPythonExecutable(python); err != nil {
		return RunResult{SystemError: true, Status: "error", ExitCode: -1, Stderr: err.Error(), Reason: err.Error()}
	}
	if timeoutMS <= 0 {
		timeoutMS = DefaultTimeLimitMS
	}
	if timeoutMS > MaxTimeLimitMS {
		timeoutMS = MaxTimeLimitMS
	}

	tmp, err := os.MkdirTemp("", "tzpython-run-*")
	if err != nil {
		return RunResult{SystemError: true, Status: "error", ExitCode: -1, Stderr: "创建临时目录失败: " + err.Error()}
	}
	defer os.RemoveAll(tmp)
	mainPy := filepath.Join(tmp, "main.py")
	if err := os.WriteFile(mainPy, []byte(code), 0o600); err != nil {
		return RunResult{SystemError: true, Status: "error", ExitCode: -1, Stderr: "写入代码文件失败: " + err.Error()}
	}

	tctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	cmd := buildPythonCommand(python, mainPy, timeoutMS)
	cmd.Dir = tmp
	cmd.Stdin = strings.NewReader(input)
	stdout := &limitedBuffer{limit: OutputLimit}
	stderr := &limitedBuffer{limit: OutputLimit}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// 精简环境变量，避免读取教师机敏感信息
	env := []string{}
	if runtime.GOOS == "windows" {
		for _, k := range []string{"SYSTEMROOT", "TEMP", "TMP", "PATH"} {
			if v := os.Getenv(k); v != "" {
				env = append(env, k+"="+v)
			}
		}
	} else {
		env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	}
	cmd.Env = env

	start := time.Now()
	if err := cmd.Start(); err != nil {
		os.RemoveAll(tmp)
		res := RunResult{SystemError: true, Status: "error", ExitCode: -1, Stdout: stdout.String(), Stderr: stderr.String(), DurationMS: int(time.Since(start).Milliseconds())}
		if res.Stderr == "" {
			res.Stderr = "无法启动 Python，请检查解释器路径和执行权限。"
		}
		res.Reason = err.Error()
		return res
	}
	sb := attachSandbox(cmd)
	done := make(chan struct{})
	go func() {
		select {
		case <-tctx.Done():
			sb.Kill()
		case <-done:
		}
	}()
	runErr := cmd.Wait()
	close(done)
	sb.Close()
	dur := int(time.Since(start).Milliseconds())

	res := RunResult{Stdout: stdout.String(), Stderr: stderr.String(), DurationMS: dur}

	if tctx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
		res.Status = "timeout"
		res.ExitCode = -1
		if res.Stderr == "" {
			res.Stderr = "运行超时"
		}
		res.Reason = "运行超时"
		return res
	}
	if runErr == nil {
		res.Status = "success"
		res.ExitCode = 0
		return res
	}
	var ee *exec.ExitError
	if errors.As(runErr, &ee) {
		res.Status = "failed"
		res.ExitCode = ee.ExitCode()
		return res
	}
	res.SystemError = true
	res.Status = "error"
	res.ExitCode = -1
	if res.Stderr == "" {
		res.Stderr = "无法启动 Python，请检查解释器路径和执行权限。"
	}
	res.Reason = runErr.Error()
	return res
}

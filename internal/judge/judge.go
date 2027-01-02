package judge

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"io"
	"log"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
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

//go:embed runtime/python.wasm.gz
var pythonGzip []byte

const runtimeName = "CPython 3.12.0 (WASI)"
const pythonReady = "TZ_READY\n"

// 编译一次，只共享只读代码。每个用例有独立的线性内存、文件描述符和 Python 全局变量。
var (
	initOnce     sync.Once
	initErr      error
	engine       wazero.Runtime
	pythonModule wazero.CompiledModule
	slots        = make(chan struct{}, 4)
)

func ResolvePython() (string, error) {
	return ResolvePythonWithCache("")
}

// ResolvePythonWithCache 在服务预热时指定编译缓存目录；运行时复用同一进程内的模块。
func ResolvePythonWithCache(cacheDir string) (string, error) {
	initOnce.Do(func() {
		gz, err := gzip.NewReader(bytes.NewReader(pythonGzip))
		if err != nil {
			initErr = err
			return
		}
		defer gz.Close()
		wasm, err := io.ReadAll(gz)
		if err != nil {
			initErr = err
			return
		}
		engine, pythonModule, initErr = compilePython(wasm, cacheDir)
		if initErr != nil && cacheDir != "" {
			// 缓存损坏、不可读或空间不足时，仍用相同的沙箱配置在内存中编译。
			log.Printf("使用判题缓存失败，改为内存编译: %v", initErr)
			engine, pythonModule, initErr = compilePython(wasm, "")
		}
	})
	if initErr != nil {
		return "", initErr
	}
	return runtimeName, nil
}

func compilePython(wasm []byte, cacheDir string) (wazero.Runtime, wazero.CompiledModule, error) {
	ctx := context.Background()
	// 每个实例限制 128 MiB，插入上下文取消检查以打断死循环。
	cfg := wazero.NewRuntimeConfig().WithDebugInfoEnabled(false).WithMemoryLimitPages(2048).WithCloseOnContextDone(true)
	var cache wazero.CompilationCache
	if cacheDir != "" {
		// 缓存包含本机机器码，不接受软链接或其他用户可写的缓存目录。
		if err := os.MkdirAll(cacheDir, 0700); err != nil {
			return nil, nil, err
		}
		fi, err := os.Lstat(cacheDir)
		if err != nil {
			return nil, nil, err
		}
		if !fi.IsDir() || (runtime.GOOS != "windows" && fi.Mode().Perm()&0022 != 0) {
			return nil, nil, errors.New("判题缓存目录不安全")
		}
		if err := checkCacheDirOwner(fi); err != nil {
			return nil, nil, err
		}
		cache, err = wazero.NewCompilationCacheWithDir(cacheDir)
		if err != nil {
			return nil, nil, err
		}
		cfg = cfg.WithCompilationCache(cache)
	}
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	builder := rt.NewHostModuleBuilder(wasi_snapshot_preview1.ModuleName)
	wasi_snapshot_preview1.NewFunctionExporter().ExportFunctions(builder)
	builder.NewFunctionBuilder().WithFunc(pollClock).Export("poll_oneoff")
	_, err := builder.Instantiate(ctx)
	if err == nil {
		var mod wazero.CompiledModule
		if mod, err = rt.CompileModule(ctx, wasm); err == nil {
			return rt, mod, nil
		}
	}
	_ = rt.Close(ctx)
	if cache != nil {
		_ = cache.Close(ctx)
	}
	return nil, nil, err
}

// 从解释器就绪开始计时，冷启动不占学生答题的执行时限。
type startupWriter struct {
	limitedBuffer
	started time.Time
	timeout time.Duration
	timer   *time.Timer
}

func (w *startupWriter) Write(b []byte) (int, error) {
	n, err := w.limitedBuffer.Write(b)
	if w.started.IsZero() && bytes.HasPrefix(w.buf.Bytes(), []byte(pythonReady)) {
		w.started = time.Now()
		w.timer.Reset(w.timeout)
	}
	return n, err
}

const launcher = `import sys
code = sys.argv.pop()
sys.stderr.write("TZ_READY\n")
sys.stderr.flush()
exec(compile(code, "main.py", "exec"), {"__name__": "__main__", "__file__": "main.py"})
`

// RunPython 不挂载宿主目录，不继承环境变量，不提供网络、进程或本机解释器回退。
func RunPython(ctx context.Context, python, code, input string, timeoutMS int) RunResult {
	fail := func(why string) RunResult {
		return RunResult{SystemError: true, Status: "error", ExitCode: -1, Stderr: why, Reason: why}
	}
	if strings.TrimSpace(code) == "" {
		return RunResult{Status: "failed", ExitCode: -1, Stderr: "未作答", Reason: "未作答"}
	}
	if reason := CheckCode(code); reason != "" {
		return RunResult{Status: "error", ExitCode: -1, Stderr: reason, Reason: reason}
	}
	if strings.ContainsRune(code, 0) {
		return RunResult{Status: "failed", ExitCode: -1, Stderr: "代码包含空字符"}
	}
	if python != runtimeName {
		return fail("未启用 Python 沙箱")
	}
	if _, err := ResolvePython(); err != nil {
		return fail("Python 沙箱初始化失败")
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return fail("判题已取消")
	}
	if timeoutMS <= 0 {
		timeoutMS = DefaultTimeLimitMS
	}
	if timeoutMS > MaxTimeLimitMS {
		timeoutMS = MaxTimeLimitMS
	}
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	stdout := &limitedBuffer{limit: OutputLimit}
	stderr := &startupWriter{limitedBuffer: limitedBuffer{limit: OutputLimit + len(pythonReady)}, timeout: time.Duration(timeoutMS) * time.Millisecond, timer: time.AfterFunc(10*time.Second, cancel)}
	defer stderr.timer.Stop()
	cfg := sandboxConfig(code, input, stdout, stderr)
	m, err := engine.InstantiateModule(run, pythonModule, cfg)
	if m != nil {
		_ = m.Close(context.Background())
	}
	if ctx.Err() != nil {
		return fail("判题已取消")
	}
	if stderr.started.IsZero() {
		return fail("Python 沙箱启动失败：" + stderr.String())
	}
	res := RunResult{Status: "success", Stdout: stdout.String(), Stderr: strings.TrimPrefix(stderr.String(), pythonReady), DurationMS: int(time.Since(stderr.started).Milliseconds())}
	if run.Err() != nil {
		res.Status, res.ExitCode, res.Reason = "timeout", -1, "运行超时"
		if res.Stderr == "" {
			res.Stderr = res.Reason
		}
	} else if err != nil {
		res.Status, res.ExitCode = "failed", -1
		var exit *sys.ExitError
		if errors.As(err, &exit) {
			res.ExitCode = int(exit.ExitCode())
		}
		if res.Stderr == "" {
			res.Stderr = "程序异常退出或超过沙箱资源限制"
		}
	}
	return res
}

func sandboxConfig(code, input string, stdout, stderr io.Writer) wazero.ModuleConfig {
	return wazero.NewModuleConfig().WithName("").WithArgs("python", "-I", "-S", "-B", "-X", "utf8", "-c", launcher, code).
		WithStdin(strings.NewReader(input)).WithStdout(stdout).WithStderr(stderr).
		WithRandSource(rand.Reader).WithSysWalltime().WithNanotime(monotonicNS, 1)
}

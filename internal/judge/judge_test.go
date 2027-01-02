package judge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testPython(t *testing.T) string {
	t.Helper()
	py, err := ResolvePython()
	if err != nil {
		t.Fatal(err)
	}
	return py
}

func TestRunPythonSuccessAndInput(t *testing.T) {
	py := testPython(t)
	res := RunPython(context.Background(), py, "n = int(input())\nprint(n * 2)\n", "21\n", 2000)
	if res.Status != "success" || res.ExitCode != 0 || strings.TrimSpace(res.Stdout) != "42" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestRunPythonTimeout(t *testing.T) {
	py := testPython(t)
	res := RunPython(context.Background(), py, "import time\nwhile True:\n    time.sleep(0.05)\n", "", 400)
	if res.Status != "timeout" {
		t.Fatalf("expected timeout, got %+v", res)
	}
	if res.DurationMS > 5000 {
		t.Fatalf("timeout took too long: %dms", res.DurationMS)
	}
}

func TestRunPythonOutputTruncated(t *testing.T) {
	py := testPython(t)
	res := RunPython(context.Background(), py, "print('x' * 70000)\n", "", 2000)
	if res.Status != "success" {
		t.Fatalf("unexpected status: %+v", res)
	}
	if !strings.Contains(res.Stdout, "输出过长已截断") || len(res.Stdout) > OutputLimit+100 {
		t.Fatalf("output should be truncated, len=%d", len(res.Stdout))
	}
}

func TestCheckCodeBlocksDangerousCalls(t *testing.T) {
	for _, code := range []string{"import os\n", "open('a.txt','w')\n", "__import__('os')\n"} {
		if reason := CheckCode(code); reason == "" {
			t.Fatalf("expected %q to be blocked", code)
		}
	}
	if reason := CheckCode("print(1 + 1)\n"); reason != "" {
		t.Fatalf("plain code should pass, got %q", reason)
	}
}

func TestIsolatedRuntime(t *testing.T) {
	p := testPython(t)
	result := RunPython(context.Background(), p, "import math\nprint(math.isqrt(81), '中文')", "", 2000)
	if result.Status != "success" || strings.TrimSpace(result.Stdout) != "9 中文" {
		t.Fatal(result)
	}
	if native := RunPython(context.Background(), "/usr/bin/python", "print(1)", "", 2000); !native.SystemError {
		t.Fatal("native fallback")
	}
	if cpu := RunPython(context.Background(), p, "while True: pass", "", 200); cpu.Status != "timeout" {
		t.Fatalf("CPU limit %+v", cpu)
	}
	if mem := RunPython(context.Background(), p, "print(len(bytearray(256*1024*1024)))", "", 3000); mem.Status != "failed" || mem.SystemError {
		t.Fatalf("memory limit %+v", mem)
	}
}

func TestSandboxHasNoHostAccess(t *testing.T) {
	testPython(t)
	t.Setenv("TZ_PRIVATE_TEST", "secret")
	path := filepath.Join(t.TempDir(), "marker")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	name, _ := json.Marshal(path)
	// 使用与判题相同的模块配置单独检查权限，避免只测到文本过滤器。
	code := `import os,sys
assert sys.platform=="wasi"
assert not os.path.exists(` + string(name) + `)
assert "TZ_PRIVATE_TEST" not in os.environ
assert not hasattr(os,"fork")
print("isolated")`
	var stdout, stderr strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	mod, err := engine.InstantiateModule(ctx, pythonModule, sandboxConfig(code, "", &stdout, &stderr))
	if mod != nil {
		defer mod.Close(ctx)
	}
	if err != nil || strings.TrimSpace(stdout.String()) != "isolated" {
		t.Fatalf("guest capabilities: %v %s", err, stderr.String())
	}
}

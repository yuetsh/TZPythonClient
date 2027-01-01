package judge

import (
	"context"
	"strings"
	"testing"
)

func testPython(t *testing.T) string {
	t.Helper()
	py, err := ResolvePython("", t.TempDir())
	if err != nil {
		t.Skip(err)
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

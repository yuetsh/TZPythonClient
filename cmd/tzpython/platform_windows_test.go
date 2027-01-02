package main

import (
	"runtime"
	"testing"
)

func TestTrayMessageLoop(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// WM_QUIT 属于当前线程。无需启动考试服务或显示托盘即可验证正常退出。
	procPostQuitMessage.Call(0)
	if err := runTrayMessageLoop(); err != nil {
		t.Fatal(err)
	}
}

//go:build !windows

package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

// activateExistingInstance 仅 Windows 托盘模式使用。
func activateExistingInstance(dataDir string) bool { return false }

func logOutput(logFile *os.File) io.Writer {
	if logFile == nil {
		return os.Stdout
	}
	return io.MultiWriter(os.Stdout, logFile)
}

func showError(msg string) {
	fmt.Fprintln(os.Stderr, msg)
}

func notifyUser(title, msg string) {
	fmt.Printf("%s\n%s\n", title, msg)
}

func waitForExit(adminURL, dataDir string) {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
}

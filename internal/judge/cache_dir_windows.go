//go:build windows

package judge

import "os"

func checkCacheDirOwner(os.FileInfo) error { return nil }

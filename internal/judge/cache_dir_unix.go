//go:build !windows

package judge

import (
	"errors"
	"os"
	"syscall"
)

// checkCacheDirOwner 拒绝属主不是当前进程用户的缓存目录，避免读取他人放置的编译缓存。
func checkCacheDirOwner(fi os.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Geteuid() {
		return errors.New("判题缓存目录不属于当前用户")
	}
	return nil
}

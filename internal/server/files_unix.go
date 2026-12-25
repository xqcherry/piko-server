//go:build !windows && !darwin

package server

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

func fileKey(path string, f *os.File) (string, error) {
	_ = path
	info, e := f.Stat()
	if e != nil {
		return "", e
	}
	s := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", s.Dev, s.Ino), nil
}

func needsRootKeyMigration(key string) bool {
	_ = key
	return false
}
func mediaInput(cmd *exec.Cmd, f *os.File) string {
	// Pass the already checked handle, not a path that can change between calls.
	cmd.ExtraFiles = []*os.File{f}
	if runtime.GOOS == "linux" {
		return "/proc/self/fd/3"
	}
	return "/dev/fd/3"
}

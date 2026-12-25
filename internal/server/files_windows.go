package server

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func fileKey(path string, f *os.File) (string, error) {
	_ = path
	var info syscall.ByHandleFileInformation
	if e := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info); e != nil {
		return "", e
	}
	return fmt.Sprintf("%d:%d:%d", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}

func needsRootKeyMigration(key string) bool {
	_ = key
	return false
}
func mediaInput(cmd *exec.Cmd, f *os.File) string {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return f.Name()
}

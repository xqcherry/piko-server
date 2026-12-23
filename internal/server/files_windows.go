package server

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func fileKey(f *os.File) (string, error) {
	var info syscall.ByHandleFileInformation
	if e := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info); e != nil {
		return "", e
	}
	return fmt.Sprintf("%d:%d:%d", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}
func mediaInput(cmd *exec.Cmd, f *os.File) string {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return f.Name()
}

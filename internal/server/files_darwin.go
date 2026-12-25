//go:build darwin

package server

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

type darwinAttrList struct {
	Bitmapcount uint16
	Reserved    uint16
	Commonattr  uint32
	Volattr     uint32
	Dirattr     uint32
	Fileattr    uint32
	Forkattr    uint32
}

const (
	darwinAttrBitMapCount = 5
	darwinAttrVolInfo     = 0x80000000
	darwinAttrVolUUID     = 0x00040000
	darwinRootKeyPrefix   = "v2:"
)

// macOS NTFS assigns new inode numbers after every mount, so Dev:Ino cannot
// identify a shared folder across a drive reconnect. Use the volume identity,
// the folder's path relative to the mount point, and the directory birth time.
// APFS/HFS volumes expose a real volume UUID; NTFS on macOS does not, so fall
// back to stable volume attributes (label, size, filesystem type, root birth).
func fileKey(path string, f *os.File) (string, error) {
	info, e := f.Stat()
	if e != nil {
		return "", e
	}
	s, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", errors.New("unexpected stat type")
	}
	var fs syscall.Statfs_t
	if e = syscall.Statfs(path, &fs); e != nil {
		return "", e
	}
	mount := darwinCString(fs.Mntonname[:])
	if mount == "" {
		return "", errors.New("missing mount point")
	}
	vol, e := darwinVolumeID(mount, &fs)
	if e != nil {
		return "", e
	}
	rel, e := filepath.Rel(mount, path)
	if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("path is outside mount point")
	}
	birth := fmt.Sprintf("%d.%d", s.Birthtimespec.Sec, s.Birthtimespec.Nsec)
	return darwinRootKeyPrefix + digest(vol+"\x00"+filepath.ToSlash(rel)+"\x00"+birth), nil
}

func darwinVolumeID(mount string, fs *syscall.Statfs_t) (string, error) {
	if uuid, e := darwinVolumeUUID(mount); e == nil && uuid != "" {
		return "uuid:" + uuid, nil
	}
	root, e := os.Stat(mount)
	if e != nil {
		return "", e
	}
	rs, ok := root.Sys().(*syscall.Stat_t)
	if !ok {
		return "", errors.New("unexpected mount stat type")
	}
	label := filepath.Base(filepath.Clean(mount))
	if label == "" || label == string(filepath.Separator) {
		label = mount
	}
	return fmt.Sprintf("vol:%s:%s:%d:%d.%d", label, darwinCString(fs.Fstypename[:]),
		uint64(fs.Blocks)*uint64(fs.Bsize), rs.Birthtimespec.Sec, rs.Birthtimespec.Nsec), nil
}

func darwinVolumeUUID(mount string) (string, error) {
	p, e := syscall.BytePtrFromString(mount)
	if e != nil {
		return "", e
	}
	al := darwinAttrList{Bitmapcount: darwinAttrBitMapCount, Volattr: darwinAttrVolInfo | darwinAttrVolUUID}
	buf := make([]byte, 64)
	_, _, errno := syscall.Syscall6(syscall.SYS_GETATTRLIST,
		uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&al)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
	if errno != 0 {
		return "", errno
	}
	n := *(*uint32)(unsafe.Pointer(&buf[0]))
	if n < 20 || int(n) > len(buf) {
		return "", errors.New("invalid volume UUID response")
	}
	return hex.EncodeToString(buf[4:20]), nil
}

func darwinCString(b []int8) string {
	out := make([]byte, 0, len(b))
	for _, v := range b {
		if v == 0 {
			break
		}
		out = append(out, byte(v))
	}
	return string(out)
}

func needsRootKeyMigration(key string) bool {
	return !strings.HasPrefix(key, darwinRootKeyPrefix)
}

func mediaInput(cmd *exec.Cmd, f *os.File) string {
	cmd.ExtraFiles = []*os.File{f}
	if runtime.GOOS == "linux" {
		return "/proc/self/fd/3"
	}
	return "/dev/fd/3"
}

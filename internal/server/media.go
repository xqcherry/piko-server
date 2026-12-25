package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Item deliberately excludes host paths and local file identities from the API.
type Item struct {
	ID         string       `json:"id"`
	Parent     string       `json:"parentId"`
	ParentName string       `json:"parentName,omitempty"`
	Kind       string       `json:"kind"`
	Name       string       `json:"name"`
	Size       int64        `json:"size,omitempty"`
	MTime      int64        `json:"-"`
	Duration   int64        `json:"durationMs,omitempty"`
	Width      int          `json:"width,omitempty"`
	Height     int          `json:"height,omitempty"`
	Version    string       `json:"version,omitempty"`
	Previews   []PreviewRef `json:"previews,omitempty"`
	lib, rel   string
}

func digest(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:16])
}
func itemID(library, rel string) string {
	if rel == "." {
		return library
	}
	return digest(library + "\x00" + rel)
}
func videoExt(s string) bool {
	switch strings.ToLower(filepath.Ext(s)) {
	case ".mp4", ".m4v", ".mkv", ".webm", ".mov", ".avi", ".mpg", ".mpeg", ".flv", ".ts", ".mts", ".m2ts", ".3gp", ".wmv", ".ogv", ".vob", ".asf":
		return true
	}
	return false
}
func tool(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		for _, sub := range []string{"bin", "../Resources/bin"} {
			p := filepath.Join(filepath.Dir(exe), sub, name)
			if fi, e := os.Stat(p); e == nil && fi.Mode().IsRegular() {
				return p
			}
		}
	}
	p, _ := exec.LookPath(name)
	return p
}
func openLibrary(path, key string) (*os.Root, error) {
	root, e := os.OpenRoot(path)
	if e != nil {
		return nil, e
	}
	f, e := root.Open(".")
	if e != nil {
		root.Close()
		return nil, e
	}
	defer f.Close()
	got, e := fileKey(path, f)
	if e != nil || got != key {
		root.Close()
		return nil, errors.New("共享目录已更换")
	}
	return root, nil
}
func openItem(root *os.Root, it Item) (*os.File, error) {
	local, e := filepath.Localize(it.rel)
	valid := it.Kind == "video" && videoExt(local) || it.Kind == "image" && imageFormat(local) != ""
	if e != nil || !filepath.IsLocal(local) || !valid {
		return nil, fs.ErrInvalid
	}
	info, e := root.Lstat(local)
	if e != nil || !info.Mode().IsRegular() {
		return nil, fs.ErrNotExist
	}
	f, e := root.Open(local)
	if e != nil {
		return nil, e
	}
	s, e := f.Stat()
	if e != nil || !s.Mode().IsRegular() || s.Size() != it.Size || s.ModTime().UnixNano() != it.MTime || !os.SameFile(info, s) {
		f.Close()
		return nil, fs.ErrNotExist
	}
	return f, nil
}

// Reject external playlists and network protocols, even for a mislabeled media file.
func runTool(ctx context.Context, toolPath string, f *os.File, before, after []string) ([]byte, error) {
	if toolPath == "" {
		return nil, exec.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, toolPath, "-v", "error")
	cmd.Args = append(cmd.Args, before...)
	cmd.Args = append(cmd.Args, "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,flv,asf,mpeg,mpegts,ogg", "-i", mediaInput(cmd, f))
	cmd.Args = append(cmd.Args, after...)
	return cmd.Output()
}
func probeVideo(ctx context.Context, bin string, f *os.File, it *Item) error {
	data, e := runTool(ctx, bin, f, []string{"-select_streams", "V:0", "-show_entries", "stream=width,height,duration:stream_side_data=rotation:format=duration", "-of", "json"}, nil)
	if e != nil {
		return e
	}
	var result struct {
		Streams []struct {
			Width, Height int
			Duration      string
			Side          []struct{ Rotation int } `json:"side_data_list"`
		}
		Format struct{ Duration string }
	}
	if json.Unmarshal(data, &result) != nil || len(result.Streams) == 0 {
		return errors.New("没有视频轨道")
	}
	s := result.Streams[0]
	it.Width, it.Height = s.Width, s.Height
	if len(s.Side) > 0 && s.Side[0].Rotation%180 != 0 {
		it.Width, it.Height = it.Height, it.Width
	}
	for _, d := range []string{result.Format.Duration, s.Duration} {
		n, e := strconv.ParseFloat(d, 64)
		if e == nil && n > 0 && n < 1e10 {
			it.Duration = int64(math.Round(n * 1000))
			break
		}
	}
	if it.Width < 1 || it.Height < 1 || it.Duration < 1 {
		return errors.New("视频信息不完整")
	}
	return nil
}
func cover(ctx context.Context, bin string, f *os.File, it Item) ([]byte, error) {
	seek := min(12, float64(it.Duration)/10000)
	for _, sec := range []float64{seek, 0} {
		if _, err := f.Seek(0, 0); err != nil {
			return nil, err
		}
		data, e := runTool(ctx, bin, f, []string{"-nostdin", "-threads", "1", "-ss", fmt.Sprintf("%.3f", sec)}, []string{"-map", "0:V:0", "-frames:v", "1", "-vf", "scale=480:480:force_original_aspect_ratio=decrease", "-threads", "1", "-q:v", "5", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1"})
		if e == nil && bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
			return data, nil
		}
		if ctx.Err() != nil || bin == "" {
			break
		}
	}
	return nil, errors.New("封面生成失败")
}

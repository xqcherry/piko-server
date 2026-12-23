package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/riff"
	"golang.org/x/image/webp"
)

const (
	maxImageBytes  = 128 << 20
	maxImagePixels = 64_000_000
	coverEdge      = 640
)

func imageFormat(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".png":
		return "png"
	case ".webp":
		return "webp"
	case ".gif":
		return "gif"
	default:
		return ""
	}
}

// Decode only the poster frame. Check dimensions before allocating the bitmap, and
// serialize full-resolution decodes across indexing and cache misses. FFmpeg builds
// shipped for video playback don't need additional image codecs.
func (a *App) prepareImage(ctx context.Context, f *os.File, it *Item) ([]byte, error) {
	invalid := errors.New("图片损坏或超过尺寸限制")
	if it.Size <= 0 || it.Size > maxImageBytes {
		return nil, invalid
	}
	select {
	case a.imageDecoder <- struct{}{}:
		defer func() { <-a.imageDecoder }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	source := io.NewSectionReader(f, 0, it.Size)
	cfg, format, err := image.DecodeConfig(source)
	if err != nil || format != imageFormat(it.Name) || cfg.Width < 1 || cfg.Height < 1 ||
		cfg.Width > 32768 || cfg.Height > 32768 || cfg.Width*cfg.Height > maxImagePixels {
		return nil, invalid
	}
	if _, err = source.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	var src image.Image
	var origin image.Point
	var flags [21]byte
	_, _ = source.ReadAt(flags[:], 0)
	if format == "webp" && string(flags[12:16]) == "VP8X" && flags[20]&2 != 0 {
		src, origin, err = webpPoster(source, cfg.Width, cfg.Height)
	} else {
		src, _, err = image.Decode(source)
	}
	if err != nil || !src.Bounds().Add(origin).In(image.Rect(0, 0, cfg.Width, cfg.Height)) {
		return nil, invalid
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	orientation := 1
	if format == "jpeg" {
		orientation = jpegOrientation(io.NewSectionReader(f, 0, min(it.Size, 1<<20)))
	}
	it.Width, it.Height = cfg.Width, cfg.Height
	if orientation >= 5 {
		it.Width, it.Height = it.Height, it.Width
	}

	// Resize and apply EXIF orientation in one transform; an upright phone photo
	// does not require a second full-size allocation. Transparent pixels get a matte.
	scale := min(1.0, float64(coverEdge)/float64(max(it.Width, it.Height)))
	width := max(1, int(math.Round(float64(it.Width)*scale)))
	height := max(1, int(math.Round(float64(it.Height)*scale)))
	poster := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(poster, poster.Bounds(), image.NewUniform(color.RGBA{28, 28, 30, 255}), image.Point{}, draw.Src)
	x, y := float64(width), float64(height)
	sx, sy := x/float64(it.Width), y/float64(it.Height)
	matrix := [...]f64.Aff3{
		{}, {sx, 0, sx * float64(origin.X), 0, sy, sy * float64(origin.Y)}, {-sx, 0, x, 0, sy, 0}, {-sx, 0, x, 0, -sy, y}, {sx, 0, 0, 0, -sy, y},
		{0, sx, 0, sy, 0, 0}, {0, -sx, x, sy, 0, 0}, {0, -sx, x, -sy, 0, y}, {0, sx, 0, -sy, 0, y},
	}
	draw.ApproxBiLinear.Transform(poster, matrix[orientation], src, src.Bounds(), draw.Over, nil)
	var data bytes.Buffer
	err = jpeg.Encode(&data, poster, &jpeg.Options{Quality: 82})
	return data.Bytes(), err
}

// Animated WebP stores each frame as a nested ANMF chunk. Expose just the
// first frame as a still WebP to the same decoder; serve the original unchanged.
func webpPoster(source io.Reader, width, height int) (image.Image, image.Point, error) {
	_, chunks, err := riff.NewReader(source)
	if err != nil {
		return nil, image.Point{}, err
	}
	u24 := func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
	for {
		id, length, data, err := chunks.Next()
		if err != nil {
			return nil, image.Point{}, err
		}
		if string(id[:]) != "ANMF" {
			continue
		}
		var frame [20]byte // 16-byte frame header and first subchunk tag
		if length > maxImageBytes {
			return nil, image.Point{}, errors.New("图片帧过大")
		}
		if _, err = io.ReadFull(data, frame[:]); err != nil {
			return nil, image.Point{}, err
		}
		origin := image.Pt(2*u24(frame[:]), 2*u24(frame[3:]))
		if origin.X+1+u24(frame[6:]) > width || origin.Y+1+u24(frame[9:]) > height {
			return nil, image.Point{}, errors.New("图片帧超出画布")
		}
		var header [34]byte
		copy(header[:], "RIFF")
		binary.LittleEndian.PutUint32(header[4:], length-16+22)
		copy(header[8:], "WEBPVP8X")
		header[16] = 10
		if string(frame[16:]) == "ALPH" {
			header[20] = 0x10
		}
		copy(header[24:30], frame[6:12])
		copy(header[30:], frame[16:])
		img, err := webp.Decode(io.MultiReader(bytes.NewReader(header[:]), data))
		return img, origin, err
	}
}

// Read only the first IFD's scalar orientation tag. Never follow pointers to
// thumbnails, GPS data or other metadata. Invalid or absent EXIF means upright.
func jpegOrientation(source io.Reader) int {
	r := bufio.NewReader(source)
	var marker [4]byte
	if _, err := io.ReadFull(r, marker[:2]); err != nil || marker[0] != 0xff || marker[1] != 0xd8 {
		return 1
	}
	for {
		if _, err := io.ReadFull(r, marker[:]); err != nil || marker[0] != 0xff || marker[1] == 0xda {
			return 1
		}
		length := int(binary.BigEndian.Uint16(marker[2:])) - 2
		if length < 0 {
			return 1
		}
		if marker[1] != 0xe1 {
			if _, err := r.Discard(length); err != nil {
				return 1
			}
			continue
		}
		data := make([]byte, length)
		if _, err := io.ReadFull(r, data); err != nil {
			return 1
		}
		if !bytes.HasPrefix(data, []byte("Exif\x00\x00")) {
			continue
		}
		return exifOrientation(data[6:])
	}
}

func exifOrientation(data []byte) int {
	if len(data) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(data[:4]) {
	case "II\x2a\x00":
		order = binary.LittleEndian
	case "MM\x00\x2a":
		order = binary.BigEndian
	default:
		return 1
	}
	offset := order.Uint32(data[4:8])
	if offset < 8 || offset > uint32(len(data)-2) {
		return 1
	}
	ifd := data[offset:]
	count := int(order.Uint16(ifd))
	for entry := ifd[2:]; count > 0 && len(entry) >= 12; entry = entry[12:] {
		if order.Uint16(entry) == 0x0112 && order.Uint16(entry[2:]) == 3 && order.Uint32(entry[4:]) == 1 {
			if orientation := int(order.Uint16(entry[8:])); orientation >= 1 && orientation <= 8 {
				return orientation
			}
		}
		count--
	}
	return 1
}

package engine

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var geometry = regexp.MustCompile(`^(\d*)\s*x\s*(\d*)$`)
var percent = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*%$`)
var oversized = errors.New("仍超过目标大小，请提高目标 KB 或允许缩小尺寸")
var ErrWouldGrow = errors.New("压缩后仍比原图大，未保存输出")

func scaled(n int, factor float64) int { return max(1, int(math.RoundToEven(float64(n)*factor))) }
func resize(w, h int, value string) (int, int, error) {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" || v == "不使用" {
		return w, h, nil
	}
	if m := percent.FindStringSubmatch(v); m != nil {
		p, _ := strconv.ParseFloat(m[1], 64)
		if p > 0 && p <= 3200000 {
			return scaled(w, p/100), scaled(h, p/100), nil
		}
	}
	if m := geometry.FindStringSubmatch(v); m != nil && (m[1] != "" || m[2] != "") {
		x, _ := strconv.Atoi(m[1])
		y, _ := strconv.Atoi(m[2])
		if m[1] == "" {
			x = w
		}
		if m[2] == "" {
			y = h
		}
		if x > 0 && y > 0 {
			if x >= w && y >= h {
				return w, h, nil
			}
			// Like thumbnail, choose the integer pair with the closest aspect ratio.
			ratio := float64(w) / float64(h)
			if float64(x)/float64(y) >= ratio {
				a := max(1, int(float64(y)*ratio))
				if math.Abs(float64(a+1)/float64(y)-ratio) < math.Abs(float64(a)/float64(y)-ratio) {
					a++
				}
				return a, y, nil
			}
			a := max(1, int(float64(x)/ratio))
			if math.Abs(float64(x)/float64(a+1)-ratio) < math.Abs(float64(x)/float64(a)-ratio) {
				a++
			}
			return x, a, nil
		}
	}
	return 0, 0, errors.New("缩放请留空或使用 50%、1920x1080、1920x、x1080")
}

func plans(w, h int, target, size int64, allow bool) [][2]int {
	dims := [][2]int{{w, h}}
	if allow {
		base := max(.15, min(.95, math.Sqrt(float64(target)/float64(max(size, 1)))))
		for _, factor := range []float64{1, .92, .84, .76, .68} {
			f := max(.1, base*factor)
			d := [2]int{scaled(w, f), scaled(h, f)}
			if d != dims[len(dims)-1] {
				dims = append(dims, d)
			}
		}
	}
	return dims
}

func iconIndex(file string) (int, error) {
	f, err := os.Open(file)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var header [3]uint16
	if binary.Read(f, binary.LittleEndian, &header) != nil || header[1] != 1 || header[2] < 1 || header[2] > 512 {
		return 0, errors.New("无效图标")
	}
	best, idx := 0, 0
	for i := range int(header[2]) {
		var b [16]byte
		if _, err = io.ReadFull(f, b[:]); err != nil {
			return 0, err
		}
		score := int(b[0]-1) + 1
		score = score*(int(b[1]-1)+1)*65536 + int(binary.LittleEndian.Uint16(b[6:]))
		if score > best {
			best, idx = score, i
		}
	}
	return idx, nil
}

func workDir() (string, error) {
	dir, err := os.MkdirTemp("", "imagec-*")
	if err == nil {
		return dir, nil
	}
	root := userDataDir()
	if root == "" {
		return "", err
	}
	cache := filepath.Join(root, "Temp")
	if e := os.MkdirAll(cache, 0700); e != nil {
		return "", errors.Join(err, e)
	}
	dir, e := os.MkdirTemp(cache, "imagec-*")
	if e != nil {
		return "", errors.Join(err, e)
	}
	return dir, nil
}

func (b *batch) process(ctx context.Context, input string) (r Result) {
	if r.Err = b.Validate(); r.Err != nil {
		return
	}
	temp, e := workDir()
	if e != nil {
		r.Err = fmt.Errorf("无法创建临时目录：%w", e)
		return
	}
	defer os.RemoveAll(temp)
	ext := strings.ToLower(filepath.Ext(input))
	if !supported(input) {
		r.Err = errors.New("不支持此格式")
		return
	}
	if ext == ".apng" {
		ext = ".png"
	}
	if ext == ".avifs" {
		ext = ".avif"
	}
	local := "input" + ext
	path := filepath.Join(temp, local)
	f, e := os.Create(path)
	if e != nil {
		r.Err = e
		return
	}
	if r.Err = copyFile(ctx, input, f); r.Err != nil {
		return
	}
	info, e := os.Stat(path)
	if e != nil {
		r.Err = e
		return
	}
	filter := "Lanczos"
	if ext == ".png" {
		// Pillow uses nearest-neighbour resampling for indexed images.
		if f, err := os.Open(path); err == nil {
			cfg, _ := png.DecodeConfig(f)
			f.Close()
			if _, ok := cfg.ColorModel.(color.Palette); ok {
				filter = "Point"
			}
		}
	}
	frame := 0
	switch ext {
	case ".ico":
		frame, r.Err = iconIndex(path)
		if r.Err != nil {
			return
		}
		r.Note = "最大图标"
	case ".heic", ".heif":
		r.Note = "主图"
	case ".gif", ".webp", ".avif", ".png", ".tiff", ".tif", ".psd":
		r.Note = "静态图"
	}
	_, e = b.run(ctx, temp, "magick", fmt.Sprintf("%s[%d]", local, frame), "-auto-orient", "-colorspace", "sRGB", "-strip", "-depth", "8", "PNG32:base.png")
	if e != nil {
		r.Err = fmt.Errorf("读取失败：%w", e)
		return
	}
	base, e := os.Open(filepath.Join(temp, "base.png"))
	if e != nil {
		r.Err = e
		return
	}
	cfg, e := png.DecodeConfig(base)
	base.Close()
	if e != nil {
		r.Err = e
		return
	}
	w, h, e := resize(cfg.Width, cfg.Height, b.Resize)
	if e != nil {
		r.Err = e
		return
	}
	if w > 32000 || h > 32000 {
		r.Err = errors.New("缩放尺寸过大")
		return
	}
	kb, _ := strconv.ParseInt(b.KB, 10, 64)
	target := min(kb*1024, info.Size())
	candidate := "candidate." + b.Format
	for _, dim := range plans(w, h, target, info.Size(), b.Downscale) {
		if r.Err = ctx.Err(); r.Err != nil {
			return
		}
		r.Width, r.Height = dim[0], dim[1]
		args := []string{"base.png"}
		if dim != [2]int{cfg.Width, cfg.Height} {
			args = append(args, "-filter", filter, "-resize", fmt.Sprintf("%dx%d!", dim[0], dim[1]))
		}
		args = append(args, "-strip", "-depth", "8")
		if b.Format == "jpg" {
			args = append(args, "-background", "white", "-alpha", "remove", "-alpha", "off", "PNG24:source.png")
		} else {
			args = append(args, "PNG32:source.png")
		}
		if _, r.Err = b.run(ctx, temp, "magick", args...); r.Err != nil {
			return
		}
		r.Err = b.encode(ctx, temp, candidate, target)
		if errors.Is(r.Err, oversized) {
			continue
		}
		if r.Err != nil {
			return
		}
		if r.Err = b.validate(ctx, temp, candidate, dim); r.Err != nil {
			return
		}
		src := filepath.Join(temp, candidate)
		stat, e := os.Stat(src)
		if e != nil {
			r.Err = e
			return
		}
		if stat.Size() > target || stat.Size() == 0 {
			r.Err = oversized
			return
		}
		r.Size = stat.Size()
		r.Path, r.Err = b.publish(ctx, input, src)
		return
	}
	if errors.Is(r.Err, oversized) && target == info.Size() {
		r.Err = ErrWouldGrow
	}
	return
}

func (b *batch) validate(ctx context.Context, dir, name string, dim [2]int) error {
	s, e := b.run(ctx, dir, "magick", "identify", "-regard-warnings", "+ping", "-format", "%m %w %h", name)
	if e != nil {
		return fmt.Errorf("输出校验失败：%w", e)
	}
	format := strings.ToUpper(b.Format)
	if format == "JPG" {
		format = "JPEG"
	}
	if s != fmt.Sprintf("%s %d %d", format, dim[0], dim[1]) {
		return fmt.Errorf("输出格式或尺寸不符：%s", s)
	}
	return nil
}

func (b *batch) encode(ctx context.Context, dir, name string, target int64) error {
	dst := filepath.Join(dir, name)
	size := strconv.FormatInt(target, 10)
	attempt := func(tool string, args ...string) error {
		if tool != "oxipng" {
			os.Remove(dst)
		}
		if _, e := b.run(ctx, dir, tool, args...); e != nil {
			return e
		}
		f, e := os.Stat(dst)
		if e != nil {
			return e
		}
		if f.Size() == 0 {
			return errors.New("编码器输出为空")
		}
		if f.Size() > target {
			return oversized
		}
		return nil
	}
	stop := func(e error) bool { return errors.Is(e, context.DeadlineExceeded) || ctx.Err() != nil }
	if b.Format == "png" {
		var err error
		for _, q := range []int{100, 80, 60, 40, 20, 0} {
			args := []string{fmt.Sprintf("--quality=0-%d", q), "--speed", "4", "--strip", "--force", "--output", name, "source.png"}
			if q == 0 {
				args = append([]string{"2"}, args...)
			}
			err = attempt("pngquant", args...)
			if errors.Is(err, oversized) {
				err = attempt("oxipng", "-o", "2", "--strip", "all", "--threads", "1", "--force", name)
			}
			if err == nil || stop(err) {
				return err
			}
		}
		return err
	}
	try := func(q int) error {
		quality := strconv.Itoa(q)
		switch b.Format {
		case "jpg":
			if q < 0 {
				return attempt("cjpegli", "source.png", name, "--target_size", size, "--quiet")
			}
			return attempt("cjpegli", "source.png", name, "--quality="+quality, "--quiet")
		case "webp":
			if q < 0 {
				return attempt("cwebp", "-quiet", "-m", "6", "-pass", "10", "-size", size, "source.png", "-o", name)
			}
			return attempt("cwebp", "-quiet", "-m", "6", "-q", quality, "-alpha_q", quality, "source.png", "-o", name)
		default:
			if q < 0 {
				return attempt("avifenc", "--speed", "6", "--jobs", "1", "--target-size", size, "source.png", name)
			}
			return attempt("avifenc", "--speed", "6", "--jobs", "1", "--qcolor", quality, "--qalpha", quality, "source.png", name)
		}
	}
	if err := try(-1); err == nil || stop(err) {
		return err
	}
	lo, hi := 0, 100
	if b.Format == "jpg" {
		lo = 1
	}
	if err := try(lo); err != nil {
		return err
	}
	best := filepath.Join(dir, "best."+b.Format)
	if err := os.Rename(dst, best); err != nil {
		return err
	}
	for lo++; lo <= hi; {
		q := (lo + hi) / 2
		err := try(q)
		if errors.Is(err, oversized) {
			hi = q - 1
			continue
		}
		if err != nil {
			return err
		}
		if err = os.Rename(dst, best); err != nil {
			return err
		}
		lo = q + 1
	}
	return os.Rename(best, dst)
}

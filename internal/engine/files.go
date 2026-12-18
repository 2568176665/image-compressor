package engine

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const Patterns = "*.jpg;*.jpeg;*.jfif;*.jpe;*.png;*.apng;*.webp;*.avif;*.avifs;*.gif;*.bmp;*.dib;*.tif;*.tiff;*.heic;*.heif;*.ico;*.jxl;*.tga;*.psd"

func supported(path string) bool {
	return strings.Contains(";"+Patterns+";", ";*"+strings.ToLower(filepath.Ext(path))+";")
}
func key(path string) string {
	abs, err := filepath.Abs(path)
	if err == nil {
		path = abs
	}
	if real, e := filepath.EvalSymlinks(path); e == nil {
		path = real
	}
	return strings.ToLower(filepath.Clean(path))
}
func Expand(ctx context.Context, existing, paths []string) ([]string, []string) {
	seen := map[string]bool{}
	for _, p := range existing {
		seen[key(p)] = true
	}
	var added, failed []string
	add := func(p string) {
		k := key(p)
		if !seen[k] {
			seen[k] = true
			added = append(added, p)
		}
	}
	for _, p := range paths {
		if ctx.Err() != nil {
			break
		}
		p = strings.Trim(strings.TrimSpace(p), "\"")
		info, err := os.Stat(p)
		switch {
		case err != nil:
			failed = append(failed, p)
		case info.IsDir():
			list, err := os.ReadDir(p)
			if err != nil {
				failed = append(failed, p)
				continue
			}
			for _, f := range list {
				if ctx.Err() != nil {
					break
				}
				if !f.IsDir() && supported(f.Name()) {
					add(filepath.Join(p, f.Name()))
				}
			}
		case supported(p):
			add(p)
		default:
			failed = append(failed, p)
		}
	}
	return added, failed
}

type batch struct {
	Config
	Tools
	mu              sync.Mutex
	protected, used map[string]bool
}

func (b *batch) destination(input string) (string, string) {
	dir := filepath.Dir(input)
	stem := strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
	if b.Mode == "custom" {
		return b.Dir, stem
	}
	if b.Mode == "sibling_compressed" {
		dir = filepath.Join(dir, "compressed")
	}
	return dir, stem + "_ic"
}

func copyFile(ctx context.Context, src string, dst *os.File) error {
	f, e := os.Open(src)
	if e != nil {
		dst.Close()
		return e
	}
	defer f.Close()
	buf := make([]byte, 128*1024)
	for {
		if e = ctx.Err(); e != nil {
			break
		}
		n, err := f.Read(buf)
		if n > 0 {
			if _, e = dst.Write(buf[:n]); e != nil {
				break
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			e = err
			break
		}
	}
	return errors.Join(e, dst.Close())
}

// MoveFileEx without REPLACE_EXISTING also protects against other processes creating the target.
func move(src, dst string, overwrite bool) error {
	from, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	var flags uint32
	if overwrite {
		flags = windows.MOVEFILE_REPLACE_EXISTING
	}
	return windows.MoveFileEx(from, to, flags)
}

func (b *batch) publish(ctx context.Context, input, src string) (string, error) {
	dir, stem := b.destination(input)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	dir = real
	var staged string
	defer func() {
		if staged != "" {
			os.Remove(staged)
		}
	}()
	for i := 0; i < 10000; i++ {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		name := stem
		if i > 0 {
			name += fmt.Sprintf("-%d", i)
		}
		dst := filepath.Join(dir, name+"."+b.Format)
		k := key(dst)
		if b.protected[k] {
			if b.Overwrite || k == key(input) {
				return "", errors.New("目标是本批次原图，请更换输出目录")
			}
			continue
		}
		b.mu.Lock()
		if b.used[k] {
			b.mu.Unlock()
			continue
		}
		replace := b.Overwrite && i == 0
		if replace {
			if info, e := os.Lstat(dst); e == nil {
				if !info.Mode().IsRegular() {
					b.mu.Unlock()
					return "", errors.New("不能覆盖目录或链接")
				}
				for path := range b.protected {
					if orig, e := os.Stat(path); e == nil && os.SameFile(orig, info) {
						b.mu.Unlock()
						return "", errors.New("不能覆盖原图的硬链接")
					}
				}
			}
		}
		err = move(src, dst, replace)
		if err == nil {
			b.used[k] = true
			staged = ""
		}
		b.mu.Unlock()
		if err == nil {
			return dst, nil
		}
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS) {
			continue
		}
		if errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) && staged == "" {
			f, e := os.CreateTemp(dir, ".imagec-*.tmp")
			if e != nil {
				return "", e
			}
			staged = f.Name()
			if e = copyFile(ctx, src, f); e != nil {
				return "", e
			}
			if e = compareCopy(src, staged); e != nil {
				return "", e
			}
			src = staged
			i--
			continue
		}
		return "", fmt.Errorf("无法保存到 %s：%w", dst, err)
	}
	return "", errors.New("同名文件过多")
}

type Result struct {
	Index         int
	Path          string
	Size          int64
	Width, Height int
	Note          string
	Err           error
}

func (t Tools) Run(ctx context.Context, c Config, paths []string, report func(Result)) {
	b := batch{Config: c, Tools: t, protected: map[string]bool{}, used: map[string]bool{}}
	for _, p := range paths {
		b.protected[key(p)] = true
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(c.threads(), len(paths)) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				r := b.process(ctx, paths[i])
				r.Index = i
				log.Printf("%s -> %s (%d bytes) %v", paths[i], r.Path, r.Size, r.Err)
				report(r)
			}
		})
	}
loop:
	for i := range paths {
		select {
		case <-ctx.Done():
			break loop
		case jobs <- i:
		}
	}
	close(jobs)
	wg.Wait()
}

func compareCopy(src, dst string) error {
	var first string
	for _, path := range []string{src, dst} {
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		h := sha256.New()
		_, e = io.Copy(h, f)
		f.Close()
		if e != nil {
			return e
		}
		hash := string(h.Sum(nil))
		if first != "" && first != hash {
			return errors.New("跨磁盘复制校验失败")
		}
		first = hash
	}
	return nil
}

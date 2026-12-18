package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func tools(t *testing.T) Tools {
	dir, err := filepath.Abs("../../src/third_party")
	if err != nil {
		t.Fatal(err)
	}
	return Tools{dir}
}
func TestBundled(t *testing.T) {
	if e := tools(t).Check(t.Context()); e != nil {
		t.Fatal(e)
	}
}
func TestReference(t *testing.T) {
	for name, sizes := range map[string][]int64{"alpha.png": {3828, 13001, 6385, 15304}, "rotate.jpg": {3766, 13438, 6431, 16058}, "palette.png": {6350, 23707, 3340, 14152}} {
		for i, fmt := range Formats {
			t.Run(name+"/"+fmt, func(t *testing.T) {
				c := Default()
				c.Mode = "custom"
				c.Dir = t.TempDir()
				c.Format = fmt
				c.Resize = "50%"
				w, h := 150, 90
				if name == "rotate.jpg" {
					w, h = h, w
				}
				input := filepath.Join("testdata", name)
				info, err := os.Stat(input)
				if err != nil {
					t.Fatal(err)
				}
				r := (&batch{Config: c, Tools: tools(t), used: map[string]bool{}}).process(t.Context(), input)
				if r.Err != nil || r.Size > min(102400, info.Size()) || r.Width != w || r.Height != h {
					t.Errorf("%+v", r)
				}
				if r.Size*100 > sizes[i]*105 {
					t.Errorf("bytes %d, original %d", r.Size, sizes[i])
				}
			})
		}
	}
}
func TestSkipLargerOutput(t *testing.T) {
	c := Default()
	c.Mode, c.Dir, c.Format, c.Overwrite = "custom", t.TempDir(), "jpg", true
	dst := filepath.Join(c.Dir, "sample.jpg")
	if err := os.WriteFile(dst, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	b := batch{Config: c, Tools: tools(t), used: map[string]bool{}}
	r := b.process(t.Context(), "testdata/sample.gif")
	if r.Err != ErrWouldGrow || r.Path != "" || r.Size != 0 {
		t.Fatal(r)
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "keep" {
		t.Fatal("已有文件被改写", err)
	}
}
func TestWebPLimits(t *testing.T) {
	c := Default()
	c.KB = "1"
	c.Mode = "custom"
	c.Dir = t.TempDir()
	b := batch{Config: c, Tools: tools(t), used: map[string]bool{}}
	p := "testdata/alpha.png"
	r := b.process(t.Context(), p)
	if r.Err != nil && !errors.Is(r.Err, oversized) {
		t.Fatal(r.Err)
	}
	if r.Width != 301 || r.Size > 1024 {
		t.Fatal(r)
	}
	b.Downscale = true
	r = b.process(t.Context(), p)
	if r.Err != nil || r.Size > 1024 {
		t.Fatal(r)
	}
}
func TestPublish(t *testing.T) {
	d := t.TempDir()
	b := batch{Config: Default(), used: map[string]bool{}, protected: map[string]bool{}}
	b.Mode = "custom"
	b.Dir = d
	input := filepath.Join(d, "a.png")
	dst := filepath.Join(d, "a.webp")
	src := filepath.Join(d, "temp")
	os.WriteFile(dst, []byte("keep"), 0600)
	os.WriteFile(src, []byte("new"), 0600)
	path, err := b.publish(t.Context(), input, src)
	if err != nil || filepath.Base(path) != "a-1.webp" {
		t.Fatal(path, err)
	}
	os.WriteFile(src, []byte("new"), 0600)
	b.Overwrite = true
	b.protected[key(dst)] = true
	if _, e := b.publish(t.Context(), input, src); e == nil {
		t.Fatal("overwrote input")
	}
	delete(b.protected, key(dst))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := b.publish(ctx, input, src); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if v, _ := os.ReadFile(dst); string(v) != "keep" {
		t.Fatal("changed")
	}
	if _, e := b.publish(t.Context(), input, src); e != nil {
		t.Fatal(e)
	}
	if v, _ := os.ReadFile(dst); string(v) != "new" {
		t.Fatal("overwrite failed")
	}
}
func TestBatch(t *testing.T) {
	c := Default()
	c.Dir = t.TempDir()
	c.Mode = "custom"
	var files []string
	for _, d := range []string{"中文 [1] %", "相同"} {
		root := filepath.Join(t.TempDir(), d)
		os.Mkdir(root, 0755)
		f := filepath.Join(root, "样例 [1]%.png")
		data, _ := os.ReadFile("testdata/alpha.png")
		os.WriteFile(f, data, 0600)
		added, _ := Expand(t.Context(), nil, []string{f, root})
		if len(added) != 1 {
			t.Fatal(added)
		}
		files = append(files, added...)
	}
	var mu sync.Mutex
	outputs := map[string]bool{}
	tools(t).Run(t.Context(), c, files, func(r Result) {
		mu.Lock()
		defer mu.Unlock()
		if r.Err != nil {
			t.Error(r.Err)
		}
		outputs[r.Path] = true
	})
	if len(outputs) != 2 {
		t.Fatal(outputs)
	}
}
func TestConfigAndResize(t *testing.T) {
	c := Default()
	c.KB = "55"
	c.Overwrite = true
	c.Resize = "50%"
	d := t.TempDir()
	if e := c.Save(d); e != nil || Load(t.TempDir(), d) != c {
		t.Fatal(e)
	}
	for value, dim := range map[string][2]int{"50%": {150, 90}, "100x": {100, 59}, "x50": {84, 50}, "999x999": {301, 179}} {
		w, h, e := resize(301, 179, value)
		if e != nil || dim != [2]int{w, h} {
			t.Fatalf("%s: %d x %d", value, w, h)
		}
	}
	if _, _, e := resize(1, 1, "x"); e == nil {
		t.Fatal("empty")
	}
	if digest("a.txt", []byte("a\r\n")) != digest("a.txt", []byte("a\n")) {
		t.Fatal("LF")
	}
	if _, err := verify(filepath.Join(tools(t).Root, CodecDir), strings.Repeat("0", 64)); err == nil {
		t.Fatal("digest")
	}
}
func TestInputs(t *testing.T) {
	files, _ := filepath.Glob("testdata/sample.*")
	motion, _ := filepath.Glob("testdata/motion.*")
	files = append(files, motion...)
	files = append(files, "../../assets/app.ico")
	if heic := os.Getenv("IMAGEC_TEST_HEIC"); heic != "" {
		files = append(files, heic)
	}
	for _, name := range files {
		t.Run(filepath.Base(name), func(t *testing.T) {
			c := Default()
			c.Mode = "custom"
			c.Dir = t.TempDir()
			b := batch{Config: c, Tools: tools(t), used: map[string]bool{}}
			r := b.process(t.Context(), name)
			if r.Err != nil {
				t.Fatal(r.Err)
			}
			if filepath.Ext(name) == ".ico" {
				if r.Width != 256 || r.Height != 256 {
					t.Fatal(r)
				}
			} else if filepath.Ext(name) != ".heic" && (r.Width != 48 || r.Height != 32) {
				t.Fatal(r)
			}
		})
	}
}
func TestRejectAndCancel(t *testing.T) {
	d := t.TempDir()
	c := Default()
	c.Mode = "custom"
	c.Dir = d
	b := batch{Config: c, Tools: tools(t), used: map[string]bool{}}
	input := filepath.Join(t.TempDir(), "bad.png")
	os.WriteFile(input, []byte("not a png"), 0600)
	if r := b.process(t.Context(), input); r.Err == nil {
		t.Fatal("accepted malformed input")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := b.run(ctx, d, "magick", "-version"); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if files, _ := os.ReadDir(d); len(files) > 0 {
		t.Fatal(files)
	}
}

func TestWebsiteWebP(t *testing.T) {
	d := t.TempDir()
	source := filepath.Join(d, "header.png")
	data, err := os.ReadFile("testdata/alpha.png")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(source, data, 0600); err != nil {
		t.Fatal(err)
	}
	b := batch{Tools: tools(t), Config: Default(), used: map[string]bool{}}
	r := b.process(t.Context(), source)
	if r.Err != nil || !strings.EqualFold(r.Path, filepath.Join(key(d), "compressed", "header_ic.webp")) {
		t.Fatalf("%+v", r)
	}
	check, err := b.run(t.Context(), filepath.Dir(r.Path), "magick", "identify", "+ping", "-format", "%[opaque]", filepath.Base(r.Path))
	if err != nil || !strings.EqualFold(check, "false") {
		t.Fatalf("alpha %q: %v", check, err)
	}
	after, err := os.ReadFile(source)
	if err != nil || string(after) != string(data) {
		t.Fatal("original changed")
	}
}
func TestPolicyAndTimeout(t *testing.T) {
	d := t.TempDir()
	b := tools(t)
	if _, e := b.run(t.Context(), d, "magick", "-size", "1x1", "xc:red", "test.png"); e == nil {
		t.Fatal("policy not active")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	if _, e := b.run(ctx, d, "magick", "-version"); !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal(e)
	}
	var out capped
	out.Write(make([]byte, 16384))
	if out.buf.Len() != 8192 {
		t.Fatal("unbounded output")
	}
}

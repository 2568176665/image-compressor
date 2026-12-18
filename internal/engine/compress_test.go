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
				r := (&batch{Config: c, Tools: tools(t), used: map[string]bool{}}).process(t.Context(), filepath.Join("testdata", name))
				if r.Err != nil || r.Size > 102400 || r.Width != w || r.Height != h {
					t.Errorf("%+v", r)
				}
				t.Logf("bytes %d, original %d", r.Size, sizes[i])
			})
		}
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

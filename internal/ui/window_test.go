package ui

import (
	"crypto/sha256"
	"imagec/internal/engine"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestNativeControls(t *testing.T) {
	if _, err := os.Stat("rsrc_windows_amd64.syso"); err != nil {
		t.Skip("需要 Common Controls v6 测试清单")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a := &window{data: t.TempDir()}
	c := engine.Default()
	if err := a.create(c); err != nil {
		t.Fatal(err)
	}
	defer a.mw.Dispose()
	if a.config() != c || a.start.Enabled() || a.custom.Enabled() {
		t.Fatal(a.config())
	}
	a.mode.SetCurrentIndex(2)
	if !a.custom.Enabled() {
		t.Fatal("custom directory disabled")
	}
	a.ready = true
	a.rows = make([]row, 10000)
	a.reset()
	if !a.start.Enabled() {
		t.Fatal("start disabled")
	}
	if err := a.table.SetSelectedIndexes([]int{0, 2}); err != nil {
		t.Fatal(err)
	}
	a.remove()
	if len(a.rows) != 9998 {
		t.Fatal(len(a.rows))
	}
	a.begin()
	if a.start.Enabled() {
		t.Fatal("duplicate start")
	}
	a.finish()
	if !a.start.Enabled() {
		t.Fatal("unable to restart")
	}
}

func TestPortableBatch(t *testing.T) {
	root := os.Getenv("IMAGEC_PORTABLE_ROOT")
	if root == "" {
		t.Skip("需要解压后的便携目录")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a := &window{data: t.TempDir(), tools: engine.Tools{Root: root}}
	if err := a.tools.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "网站图片")
	inputs := map[string]string{"透明.png": "alpha.png", "照片.jpg": "rotate.jpg", "小图.webp": "sample.webp"}
	if p := os.Getenv("IMAGEC_TEST_HEIC"); p != "" {
		inputs["手机照片.heic"] = p
	}
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	originals := make(map[string][32]byte)
	for name, src := range inputs {
		if !filepath.IsAbs(src) {
			src = filepath.Join("../engine/testdata", src)
		}
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		originals[name] = sha256.Sum256(data)
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.create(engine.Default()); err != nil {
		t.Fatal(err)
	}
	a.ready = true
	a.add([]string{dir})
	stage := 0
	var check func()
	check = func() {
		if a.stop == nil {
			if !a.start.Enabled() || len(a.rows) != len(inputs) {
				t.Error("输入列表或开始按钮状态异常", len(a.rows))
				a.mw.Close()
				return
			}
			switch stage {
			case 0:
				a.compress()
				a.abort()
			case 1:
				if a.status.Text() != "已取消，已完成的图片已保留" {
					t.Error(a.status.Text())
				}
				a.compress()
			case 2:
				if a.progress.Value() != len(inputs) || !a.open.Enabled() {
					t.Error(a.status.Text())
				}
				for _, r := range a.rows {
					data, err := os.ReadFile(r.path)
					if err != nil || sha256.Sum256(data) != originals[filepath.Base(r.path)] {
						t.Error("原图发生变化", r.path)
					}
					info, err := os.Stat(r.output)
					if err != nil || info.Size() > min(102400, int64(len(data))) || filepath.Ext(r.output) != ".webp" {
						t.Error(r, err)
					} else {
						t.Logf("%s: %d -> %d bytes", filepath.Base(r.path), len(data), info.Size())
					}
				}
				a.mw.Close()
				return
			}
			stage++
		}
		time.AfterFunc(30*time.Millisecond, func() { a.mw.Synchronize(check) })
	}
	check()
	a.mw.Run()
	if stage != 2 {
		t.Fatal("批处理提前退出")
	}
}

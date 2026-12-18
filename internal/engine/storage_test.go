package engine

import (
	"crypto/sha256"
	"log"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigReplaceDenied(t *testing.T) {
	program := t.TempDir()
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	defer log.SetOutput(log.Writer())
	old := Default()
	if err := old.Save(program); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(program, "config.json")
	if err := os.Chmod(path, 0444); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0600)
	next := old
	next.KB = "75"
	if err := next.Save(program); err != nil {
		t.Fatal(err)
	}
	if Load(program) != old {
		t.Fatal("旧设置被覆盖")
	}
	dir, err := InitData(program)
	if err != nil || dir != filepath.Join(local, "ImageC") || Load(dir, program) != next {
		t.Fatal(dir, err)
	}
	if files, err := os.ReadDir(program); err != nil || len(files) != 1 {
		t.Fatal("未清理设置暂存文件", files, err)
	}
}

func TestUnavailableTemp(t *testing.T) {
	root := t.TempDir()
	input := os.Getenv("IMAGEC_TEST_IMAGE")
	if input == "" {
		input = "testdata/alpha.png"
	}
	before, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("TEMP", filepath.Join(root, "missing"))
	t.Setenv("TMP", filepath.Join(root, "missing"))
	c := Default()
	c.Mode, c.Dir = "custom", filepath.Join(root, "output")
	b := batch{Config: c, Tools: tools(t), used: map[string]bool{}}
	r := b.process(t.Context(), input)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	out, err := os.Stat(r.Path)
	if err != nil || out.Size() <= 0 || out.Size() > min(int64(len(before)), 102400) {
		t.Fatal(out, err)
	}
	t.Logf("%d -> %d bytes", len(before), out.Size())
	after, err := os.ReadFile(input)
	if err != nil || sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("原图发生变化", err)
	}
	if files, err := os.ReadDir(filepath.Join(root, "ImageC", "Temp")); err != nil || len(files) != 0 {
		t.Fatal("备用临时目录异常", files, err)
	}
}

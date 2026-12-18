package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPackagingResources(t *testing.T) {
	if _, err := os.Stat("rsrc_windows_amd64.syso"); err != nil {
		t.Skip("需要测试用 Windows 资源")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = resources(exe); err != nil {
		t.Fatal(err)
	}
}
func TestCopyTools(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if err = prepare(root, t.TempDir()); err != nil {
		t.Fatal(err)
	}
}

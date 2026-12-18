package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPackagingResources(t *testing.T) {
	exe := filepath.Join("..", "..", "dist", "image_compressor", "image_compressor.exe")
	if _, err := os.Stat(exe); os.IsNotExist(err) {
		t.Skip("请先生成发布版 EXE")
	}
	if err := resources(exe); err != nil {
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

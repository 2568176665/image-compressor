package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const CodecDir = "codecs/windows-x64"
const ImageDir = "tools/windows-x64/imagemagick"

type Tools struct{ Root string }
type manifest struct {
	Platform        string
	Files, Versions map[string]string
}

func digest(path string, data []byte) string {
	switch filepath.Ext(path) {
	case ".txt", ".xml", ".json":
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func verify(dir, expected string) (manifest, error) {
	var m manifest
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return m, err
	}
	if digest("manifest.json", data) != expected || json.Unmarshal(data, &m) != nil || m.Platform != "windows-x64" {
		return m, fmt.Errorf("资源清单无效：%s", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return m, err
	}
	for _, e := range entries {
		if e.Name() != "manifest.json" && m.Files[e.Name()] == "" {
			return m, fmt.Errorf("资源目录存在未登记文件：%s", e.Name())
		}
	}
	for name, want := range m.Files {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return m, err
		}
		if digest(name, b) != want {
			return m, fmt.Errorf("文件校验失败：%s", name)
		}
	}
	return m, nil
}

func (t Tools) Check(ctx context.Context) error {
	for sub, hash := range map[string]string{CodecDir: "f9f8eb20dc5b7358eebad4a8154a9a0b0f6c5272a022971685cb7e86393903de", ImageDir: "5843b86e10bd0c5ef77d279d3faf8467b1eb6ed0f477b0e1efcc920e548668bc"} {
		dir := filepath.Join(t.Root, sub)
		m, err := verify(dir, hash)
		if err != nil {
			return err
		}
		for file := range m.Versions {
			arg := "--version"
			switch file {
			case "magick.exe", "cwebp.exe":
				arg = "-version"
			case "cjpegli.exe":
				arg = "-h"
			}
			probe, cancel := context.WithTimeout(ctx, 15*time.Second)
			out, err := t.run(probe, dir, strings.TrimSuffix(file, ".exe"), arg)
			cancel()
			if err != nil {
				return fmt.Errorf("%s 启动失败：%w", file, err)
			}
			if out == "" {
				return fmt.Errorf("%s 无版本信息", file)
			}
		}
	}
	return nil
}

type capped struct{ buf bytes.Buffer }

func (b *capped) Write(p []byte) (int, error) {
	n := len(p)
	if left := 8192 - b.buf.Len(); left > 0 {
		b.buf.Write(p[:min(left, n)])
	}
	return n, nil
}

func (t Tools) run(ctx context.Context, dir, tool string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 600*time.Second)
	defer cancel()
	sub := CodecDir
	if tool == "magick" {
		sub = ImageDir
	}
	home := filepath.Join(t.Root, sub)
	cmd := exec.CommandContext(ctx, filepath.Join(home, tool+".exe"), args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if tool == "magick" {
		for _, v := range os.Environ() {
			if !strings.HasPrefix(strings.ToUpper(v), "MAGICK_") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		cmd.Env = append(cmd.Env, "MAGICK_HOME="+home, "MAGICK_CONFIGURE_PATH="+home, "MAGICK_TEMPORARY_PATH="+dir, "MAGICK_THREAD_LIMIT=1")
	}
	var out capped
	cmd.Stderr = &out
	cmd.Stdout = &out
	err := cmd.Run()
	s := strings.TrimSpace(out.buf.String())
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w %s", tool, err, s)
	}
	return s, nil
}

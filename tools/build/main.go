package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/tc-hib/winres"
	"imagec/internal/engine"
)

func run(args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOARCH=amd64", "GOOS=windows")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func resources(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	rs, err := winres.LoadFromEXE(f)
	if err != nil {
		return err
	}
	if _, err = rs.GetIcon(winres.ID(1)); err != nil {
		return err
	}
	manifest := string(rs.Get(winres.RT_MANIFEST, winres.ID(1), 0x409))
	for _, s := range []string{"asInvoker", "Microsoft.Windows.Common-Controls", ">system</dpiAwareness>"} {
		if !strings.Contains(manifest, s) {
			return fmt.Errorf("清单缺少 %s", s)
		}
	}
	if len(rs.Get(winres.RT_VERSION, winres.ID(1), 0)) == 0 && len(rs.Get(winres.RT_VERSION, winres.ID(1), 0x409)) == 0 {
		return fmt.Errorf("缺少版本信息")
	}
	return nil
}

func prepare(root, dir string) error {
	for _, sub := range []string{engine.CodecDir, engine.ImageDir} {
		if err := os.CopyFS(filepath.Join(dir, sub), os.DirFS(filepath.Join(root, "src/third_party", sub))); err != nil {
			return err
		}
	}
	if err := os.CopyFS(filepath.Join(dir, "licenses"), os.DirFS(filepath.Join(root, "licenses"))); err != nil {
		return err
	}
	const notice = "THIRD_PARTY_NOTICES.md"
	b, err := os.ReadFile(filepath.Join(root, notice))
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, notice), b, 0644); err != nil {
		return err
	}
	return (engine.Tools{Root: dir}).Check(context.Background())
}

func build() error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	v, err := os.ReadFile("VERSION")
	if err != nil {
		return err
	}
	version := strings.TrimSpace(string(v))
	if err = os.MkdirAll("dist", 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Join(root, "dist"), "imagec-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err = prepare(root, stage); err != nil {
		return err
	}
	// Keep one resource section shared by the application and native control tests.
	if err = run("tool", "go-winres", "make", "--arch", "amd64", "--out", "internal/ui/rsrc", "--file-version", version, "--product-version", version); err != nil {
		return err
	}
	const name = "image_compressor.exe"
	exe := filepath.Join(stage, name)
	if err = run("build", "-trimpath", "-ldflags", "-H=windowsgui -s -w", "-o", exe, "./cmd/imagec"); err != nil {
		return err
	}
	if err = resources(exe); err != nil {
		return err
	}
	dst := filepath.Join(root, "dist", "image_compressor")
	if _, e := os.Stat(dst); e == nil {
		for _, sub := range []string{engine.CodecDir, engine.ImageDir, "licenses", "THIRD_PARTY_NOTICES.md", name} {
			src := filepath.Join(stage, sub)
			target := filepath.Join(dst, sub)
			if sub == name || sub == "THIRD_PARTY_NOTICES.md" {
				if err = os.Rename(src, target); err != nil {
					return err
				}
				continue
			}
			if err = os.MkdirAll(target, 0755); err != nil {
				return err
			}
			entries, e := os.ReadDir(src)
			if e != nil {
				return e
			}
			for _, file := range entries {
				if e = os.Rename(filepath.Join(src, file.Name()), filepath.Join(target, file.Name())); e != nil {
					return e
				}
			}
		}
	} else if err = os.Rename(stage, dst); err != nil {
		return err
	}
	return (engine.Tools{Root: dst}).Check(context.Background())
}
func main() {
	if err := build(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("dist/image_compressor/image_compressor.exe")
}

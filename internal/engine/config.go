package engine

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

var Formats = []string{"webp", "jpg", "png", "avif"}
var Modes = []string{"sibling_compressed", "sibling", "custom"}

type Config struct {
	Mode      string `json:"output_mode"`
	Dir       string `json:"custom_output_dir"`
	KB        string `json:"target_size_kb"`
	Resize    string `json:"resize"`
	Format    string `json:"format"`
	Workers   string `json:"max_workers"`
	Overwrite bool   `json:"overwrite"`
	Downscale bool   `json:"allow_downscale"`
}

func Default() Config { return Config{Mode: Modes[0], Format: Formats[0], KB: "100", Workers: "4"} }
func Load(paths ...string) Config {
	for _, dir := range paths {
		b, e := os.ReadFile(filepath.Join(dir, "config.json"))
		c := Default()
		if e != nil || json.Unmarshal(b, &c) != nil {
			continue
		}
		if c.Resize == "不使用" {
			c.Resize = ""
		}
		c.Format = strings.ToLower(c.Format)
		if c.Format == "jpeg" {
			c.Format = "jpg"
		}
		if !slices.Contains(Formats, c.Format) {
			c.Format = Formats[0]
		}
		if !slices.Contains(Modes, c.Mode) {
			c.Mode = Modes[0]
		}
		return c
	}
	return Default()
}
func (c Config) Save(dir string) error {
	b, e := json.MarshalIndent(c, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, "settings-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, err := f.Write(b)
	if e = f.Close(); e != nil {
		return e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "config.json"))
}
func (c Config) threads() int {
	n, _ := strconv.Atoi(strings.TrimSpace(c.Workers))
	if n <= 0 {
		return min(runtime.NumCPU(), 4)
	}
	return min(n, 16)
}
func (c Config) Validate() error {
	kb, e := strconv.Atoi(c.KB)
	if e != nil || kb < 1 || kb > 2097151 {
		return errors.New("请输入有效的目标大小（1 到 2097151 KB）")
	}
	if c.Mode == "custom" && !filepath.IsAbs(c.Dir) {
		return errors.New("请选择完整的输出目录")
	}
	if !slices.Contains(Formats, c.Format) || !slices.Contains(Modes, c.Mode) {
		return errors.New("无效的输出设置")
	}
	_, _, e = resize(100, 100, c.Resize)
	return e
}
func InitData(program string) (string, error) {
	root := os.Getenv("LOCALAPPDATA")
	if root == "" {
		root, _ = os.UserCacheDir()
	}
	for _, dir := range []string{program, filepath.Join(root, "ImageC")} {
		if os.MkdirAll(dir, 0755) != nil {
			continue
		}
		f, err := os.CreateTemp(dir, ".check-*")
		if err != nil {
			continue
		}
		f.Close()
		os.Remove(f.Name())
		log.SetOutput(&rotator{path: filepath.Join(dir, "compression.log")})
		return dir, nil
	}
	return "", errors.New("配置目录不可写")
}

type rotator struct {
	mu   sync.Mutex
	path string
}

var _ io.Writer = (*rotator)(nil)

func (r *rotator) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if info, e := os.Stat(r.path); e == nil && info.Size()+int64(len(p)) >= 1<<20 {
		for i := 3; i >= 1; i-- {
			src := r.path
			if i > 1 {
				src += "." + strconv.Itoa(i-1)
			}
			os.Rename(src, r.path+"."+strconv.Itoa(i))
		}
	}
	f, e := os.OpenFile(r.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if e != nil {
		return 0, e
	}
	defer f.Close()
	return f.Write(p)
}

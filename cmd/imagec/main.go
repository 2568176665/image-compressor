package main

import (
	"github.com/lxn/walk"
	"imagec/internal/engine"
	"imagec/internal/ui"
	"os"
	"path/filepath"
	"runtime"
)

func main() {
	runtime.LockOSThread()
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		var data string
		data, err = engine.InitData(dir)
		if err == nil {
			err = ui.Run(engine.Tools{Root: dir}, data, engine.Load(data, dir))
		}
	}
	if err != nil {
		walk.MsgBox(nil, "图片压缩工具", err.Error(), walk.MsgBoxIconError)
		os.Exit(1)
	}
}

package ui

import (
	"imagec/internal/engine"
	"os"
	"runtime"
	"testing"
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

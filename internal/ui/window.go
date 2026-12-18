package ui

import (
	"context"
	"fmt"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
	"imagec/internal/engine"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type row struct{ path, size, status, output, detail string }
type model struct {
	walk.TableModelBase
	rows []row
}

func (m *model) RowCount() int { return len(m.rows) }
func (m *model) Value(i, col int) any {
	r := m.rows[i]
	switch col {
	case 0:
		return filepath.Base(r.path)
	case 1:
		return r.size
	case 2:
		return r.status
	case 3:
		if r.output != "" {
			return r.output
		}
		return r.path
	}
	return ""
}
func (m *model) paths() []string {
	p := make([]string, len(m.rows))
	for i, r := range m.rows {
		p[i] = r.path
	}
	return p
}

type window struct {
	model
	mw                              *walk.MainWindow
	table                           *walk.TableView
	actions, settings               *walk.Composite
	mode, format                    *walk.ComboBox
	target, resize, workers, custom *walk.LineEdit
	browse, start, cancel, open     *walk.PushButton
	overwrite, shrink               *walk.CheckBox
	status                          *walk.Label
	progress                        *walk.ProgressBar
	stop                            context.CancelFunc
	ready, closing, running         bool
	data                            string
	tools                           engine.Tools
}

func (a *window) create(c engine.Config) error {
	line := HBox{MarginsZero: true, Spacing: 5}
	spec := MainWindow{
		Visible:  false,
		AssignTo: &a.mw, Title: "图片压缩工具", Size: Size{Width: 620, Height: 390}, MinSize: Size{Width: 580, Height: 350},
		Font:   Font{Family: "Microsoft YaHei UI", PointSize: 9},
		Layout: VBox{Margins: Margins{Left: 8, Top: 8, Right: 8, Bottom: 8}, Spacing: 6},
		Children: []Widget{
			Composite{AssignTo: &a.actions, Layout: line, Children: []Widget{
				PushButton{Text: "添加图片…", OnClicked: func() { a.choose(false) }},
				PushButton{Text: "添加文件夹…", OnClicked: func() { a.choose(true) }},
				Label{Text: "可拖入图片或文件夹"}, HSpacer{},
				PushButton{Text: "移除选中", OnClicked: a.remove},
				PushButton{Text: "清空", OnClicked: func() { a.rows = nil; a.reset() }},
			}},
			TableView{AssignTo: &a.table, Model: &a.model, MultiSelection: true, LastColumnStretched: true, NotSortableByHeaderClick: true, StretchFactor: 1,
				Columns:         []TableViewColumn{{Title: "图片", Width: 150}, {Title: "原大小", Width: 75, Alignment: AlignFar}, {Title: "压缩结果", Width: 165}, {Title: "文件路径", Width: 120}},
				OnItemActivated: a.details},
			Composite{AssignTo: &a.settings, Layout: VBox{MarginsZero: true, Spacing: 5}, Children: []Widget{
				Composite{Layout: line, Children: []Widget{
					Label{Text: "保存到"}, ComboBox{AssignTo: &a.mode, Model: []string{"原图旁的 compressed 文件夹", "原图所在文件夹", "自定义文件夹"}, MinSize: Size{Width: 190}, MaxSize: Size{Width: 210}},
					LineEdit{AssignTo: &a.custom, Text: c.Dir, StretchFactor: 1, CueBanner: "选择自定义文件夹后可填写"},
					PushButton{AssignTo: &a.browse, Text: "浏览…", MaxSize: Size{Width: 76}, OnClicked: a.pickOutput},
				}},
				Composite{Layout: line, Children: []Widget{
					Label{Text: "格式"}, ComboBox{AssignTo: &a.format, Model: []string{"WebP", "JPG", "PNG", "AVIF"}, MinSize: Size{Width: 74}},
					Label{Text: "上限"}, LineEdit{AssignTo: &a.target, Text: c.KB, MaxSize: Size{Width: 62}}, Label{Text: "KB"},
					Label{Text: "缩放"}, LineEdit{AssignTo: &a.resize, Text: c.Resize, StretchFactor: 1, CueBanner: "原尺寸 / 50% / 1920x"},
					Label{Text: "并发"}, LineEdit{AssignTo: &a.workers, Text: c.Workers, MaxSize: Size{Width: 38}},
				}},
				Composite{Layout: line, Children: []Widget{
					CheckBox{AssignTo: &a.shrink, Text: "超出目标时允许缩小尺寸", Checked: c.Downscale},
					CheckBox{AssignTo: &a.overwrite, Text: "覆盖已有输出文件", Checked: c.Overwrite},
					HSpacer{}, Label{Text: "动画和多页图仅导出静态单图"},
				}},
			}},
			ProgressBar{AssignTo: &a.progress, MaxValue: 100, MaxSize: Size{Height: 8}},
			Composite{Layout: line, Children: []Widget{
				Label{AssignTo: &a.status, Text: "正在检查压缩组件…", EllipsisMode: EllipsisEnd, MinSize: Size{Width: 240}, NoPrefix: true}, HSpacer{},
				PushButton{AssignTo: &a.open, Text: "打开输出目录", MaxSize: Size{Width: 106}, Enabled: false, OnClicked: a.openFolder},
				PushButton{AssignTo: &a.cancel, Text: "取消", MaxSize: Size{Width: 76}, Enabled: false, OnClicked: a.abort},
				PushButton{AssignTo: &a.start, Text: "开始压缩", Enabled: false, MinSize: Size{Width: 88, Height: 27}, MaxSize: Size{Width: 96}, OnClicked: a.compress},
			}},
		}}
	if err := spec.Create(); err != nil {
		return err
	}
	a.mw.DropFiles().Attach(a.add)
	a.table.DropFiles().Attach(a.add)
	// Explorer transfers the HDROP via WM_COPYGLOBALDATA before WM_DROPFILES.
	const wmCopyGlobalData = 0x0049
	for _, hwnd := range []win.HWND{a.mw.Handle(), a.table.Handle()} {
		for _, msg := range []uint32{wmCopyGlobalData, win.WM_DROPFILES} {
			if !win.ChangeWindowMessageFilterEx(hwnd, msg, win.MSGFLT_ALLOW, nil) {
				log.Printf("无法允许跨权限文件拖放消息 %#x，窗口 %d", msg, hwnd)
			}
		}
	}
	if icon, err := walk.NewIconFromResourceId(1); err == nil {
		a.mw.SetIcon(icon)
	}
	a.mode.SetCurrentIndex(slices.Index(engine.Modes, c.Mode))
	a.format.SetCurrentIndex(slices.Index(engine.Formats, c.Format))
	a.mode.CurrentIndexChanged().Attach(a.updateMode)
	a.updateMode()
	a.mw.Closing().Attach(a.close)
	return nil
}

func Run(tools engine.Tools, data string, c engine.Config) error {
	a := &window{tools: tools, data: data}
	if err := a.create(c); err != nil {
		return err
	}
	ctx := a.begin()
	a.mw.Show()
	go func() {
		err := tools.Check(ctx)
		a.mw.Synchronize(func() {
			a.ready = err == nil
			if a.finish() {
				return
			}
			if err != nil {
				a.status.SetText("组件检查失败，请重新解压完整程序")
				a.show(err.Error())
				return
			}
			a.status.SetText("请先添加图片")
		})
	}()
	a.mw.Run()
	return nil
}

func (a *window) show(s string) {
	walk.MsgBox(a.mw, "图片压缩工具", s, walk.MsgBoxIconInformation)
}
func (a *window) updateMode() {
	custom := a.mode.CurrentIndex() == 2
	a.custom.SetEnabled(custom)
	a.browse.SetEnabled(custom)
}
func (a *window) config() engine.Config {
	return engine.Config{
		Mode: engine.Modes[max(0, a.mode.CurrentIndex())], Dir: strings.TrimSpace(a.custom.Text()),
		Format: engine.Formats[max(0, a.format.CurrentIndex())], Resize: strings.TrimSpace(a.resize.Text()),
		KB: strings.TrimSpace(a.target.Text()), Workers: strings.TrimSpace(a.workers.Text()),
		Downscale: a.shrink.Checked(), Overwrite: a.overwrite.Checked(),
	}
}
func (a *window) begin() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	a.stop = cancel
	a.actions.SetEnabled(false)
	a.settings.SetEnabled(false)
	a.start.SetEnabled(false)
	return ctx
}
func (a *window) finish() bool {
	a.stop()
	a.stop = nil
	a.running = false
	if a.closing {
		a.mw.Close()
		return true
	}
	a.actions.SetEnabled(a.ready)
	a.settings.SetEnabled(a.ready)
	a.updateMode()
	a.cancel.SetEnabled(false)
	a.start.SetEnabled(a.ready && len(a.rows) > 0)
	return false
}
func (a *window) abort() {
	if a.stop != nil {
		a.stop()
		a.cancel.SetEnabled(false)
		a.status.SetText("正在取消…")
	}
}
func (a *window) close(cancel *bool, _ walk.CloseReason) {
	if a.stop != nil {
		*cancel = true
		if a.closing {
			return
		}
		if a.running && walk.MsgBox(a.mw, "停止压缩？", "取消剩余任务并退出？已完成的图片会保留。", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != walk.DlgCmdYes {
			return
		}
		if a.stop != nil {
			a.closing = true
			a.abort()
			return
		}
		*cancel = false
	}
	if err := a.config().Save(a.data); err != nil {
		log.Print(err)
		a.show("无法保存设置：" + err.Error())
	}
}
func (a *window) choose(folder bool) {
	dlg := walk.FileDialog{Title: "选择图片", Filter: "支持的图片|" + engine.Patterns}
	var ok bool
	var err error
	if folder {
		dlg.Title = "添加文件夹"
		ok, err = dlg.ShowBrowseFolder(a.mw)
		dlg.FilePaths = []string{dlg.FilePath}
	} else {
		ok, err = dlg.ShowOpenMultiple(a.mw)
	}
	if err != nil {
		a.show(err.Error())
	} else if ok {
		a.add(dlg.FilePaths)
	}
}
func (a *window) pickOutput() {
	dlg := walk.FileDialog{Title: "选择输出文件夹"}
	if ok, err := dlg.ShowBrowseFolder(a.mw); err != nil {
		a.show(err.Error())
	} else if ok {
		a.custom.SetText(dlg.FilePath)
	}
}
func (a *window) add(paths []string) {
	if !a.ready || a.stop != nil {
		return
	}
	existing := a.paths()
	ctx := a.begin()
	a.status.SetText("正在读取文件列表…")
	go func() {
		files, failed := engine.Expand(ctx, existing, paths)
		rows := make([]row, 0, len(files))
		for _, p := range files {
			if ctx.Err() != nil {
				break
			}
			info, err := os.Stat(p)
			if err != nil {
				failed = append(failed, p)
				continue
			}
			rows = append(rows, row{path: p, size: fmt.Sprintf("%.1f KB", float64(info.Size())/1024), status: "待压缩"})
		}
		a.mw.Synchronize(func() {
			a.rows = append(a.rows, rows...)
			if a.finish() {
				return
			}
			a.reset()
			if len(failed) > 0 {
				a.show(fmt.Sprintf("%d 项无法读取或格式不受支持，例如：\n%s", len(failed), failed[0]))
			}
		})
	}()
}
func (a *window) remove() {
	selected := map[int]bool{}
	for _, i := range a.table.SelectedIndexes() {
		selected[i] = true
	}
	rows := a.rows[:0]
	for i, r := range a.rows {
		if !selected[i] {
			rows = append(rows, r)
		}
	}
	a.rows = rows
	a.reset()
}
func (a *window) reset() {
	a.PublishRowsReset()
	a.progress.SetValue(0)
	a.status.SetText(fmt.Sprintf("已添加 %d 张图片", len(a.rows)))
	a.start.SetEnabled(a.ready && len(a.rows) > 0)
	a.open.SetEnabled(slices.ContainsFunc(a.rows, func(r row) bool { return r.output != "" }))
}
func (a *window) details() {
	i := a.table.CurrentIndex()
	if i < 0 || i >= len(a.rows) {
		return
	}
	r := a.rows[i]
	a.show(strings.TrimSpace(strings.Join([]string{r.path, r.status, r.output, r.detail}, "\n")))
}
func (a *window) openFolder() {
	i := a.table.CurrentIndex()
	for j, r := range a.rows {
		if r.output != "" && (i < 0 || i >= len(a.rows) || a.rows[i].output == "") {
			i = j
			break
		}
	}
	if i < 0 || i >= len(a.rows) || a.rows[i].output == "" {
		return
	}
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"), filepath.Dir(a.rows[i].output))
	if err := cmd.Start(); err != nil {
		a.show(err.Error())
	} else {
		go cmd.Wait()
	}
}

func (a *window) compress() {
	c := a.config()
	if err := c.Validate(); err != nil {
		a.show(err.Error())
		return
	}
	paths := a.paths()
	if len(paths) == 0 || a.stop != nil {
		return
	}
	ctx := a.begin()
	a.running = true
	a.cancel.SetEnabled(true)
	a.open.SetEnabled(false)
	for i := range a.rows {
		r := &a.rows[i]
		r.output = ""
		r.detail = ""
		r.status = "等待中"
	}
	a.PublishRowsReset()
	a.progress.SetRange(0, len(paths))
	a.progress.SetValue(0)
	a.status.SetText("正在压缩…")
	done, failed, skipped := 0, 0, 0
	go func() {
		a.tools.Run(ctx, c, paths, func(result engine.Result) {
			a.mw.Synchronize(func() {
				done++
				r := &a.rows[result.Index]
				if result.Err != nil {
					if ctx.Err() != nil {
						r.status = "已取消"
					} else if result.Err == engine.ErrWouldGrow {
						skipped++
						r.status = "已跳过，结果比原图大"
					} else {
						failed++
						r.status = "失败，双击查看原因"
					}
					r.detail = result.Err.Error()
				} else {
					r.status = fmt.Sprintf("%.1f KB   %d × %d", float64(result.Size)/1024, result.Width, result.Height)
					r.output = result.Path
					r.detail = result.Note
					a.open.SetEnabled(true)
				}
				a.PublishRowChanged(result.Index)
				a.progress.SetValue(done)
				a.status.SetText(fmt.Sprintf("已处理 %d / %d，失败 %d", done, len(paths), failed))
			})
		})
		a.mw.Synchronize(func() {
			cancelled := ctx.Err() != nil
			if a.finish() {
				return
			}
			if cancelled {
				for i := range a.rows {
					if a.rows[i].status == "等待中" {
						a.rows[i].status = "已取消"
					}
				}
				a.PublishRowsReset()
				a.status.SetText("已取消，已完成的图片已保留")
			} else {
				a.status.SetText(fmt.Sprintf("完成 %d，跳过 %d，失败 %d。双击看详情", done-failed-skipped, skipped, failed))
			}
		})
	}()
}

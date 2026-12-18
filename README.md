# ImageC 图片压缩工具

适用于 Windows 10 / 11 x64。批量将网站图片离线压缩为 WebP、JPG、PNG 或 AVIF。双击启动时程序会请求管理员权限，出现 Windows 用户账户控制提示时选择“是”。

## 启动

在开发电脑上双击根目录的 **启动图片压缩.cmd**。第一次会调用本机 Go 工具链准备程序。之后也可以直接双击 `dist\image_compressor\image_compressor.exe`。

复制到另一台电脑时，带上整个 `dist\image_compressor` 文件夹。保留其中的 `codecs`、`tools` 与许可文件，目标电脑无需安装开发工具。

## 压缩网站图片

1. 等待启动检查完成，从 Windows 文件资源管理器把图片或文件夹拖入窗口或图片列表，也可以点击“添加图片”或“添加文件夹”。文件夹只扫描当前层。
2. 默认输出 WebP，目标上限为 100 KB（102400 字节）。缩放留空时保留原尺寸。可填写 `50%`、`1920x`、`x1080` 或 `1920x1080`。宽高框等比缩小，不放大。
3. 点击“开始压缩”。完成后选中一行点击“打开输出目录”，双击行可查看完整路径或失败原因。

默认保存在原图旁的 `compressed` 文件夹中，例如 `banner.jpg` 生成 `compressed\banner_ic.webp`。保存至原图所在文件夹也会追加 `_ic`，自定义文件夹保留原名。默认重名时追加序号，勾选覆盖也不会替换本批次原图。

每张图片以目标大小和原图大小中较小的一项为上限，按字节比较。若结果仍比原图大，程序会跳过该图，保留原图和已有输出。可勾选“超出目标时允许缩小尺寸”增加达标机会。取消会保留已完成的结果。透明图片转 JPG 使用白底。图片经过方向调整后移除元数据。

支持 JPEG（含 JFIF、JPE）、PNG、APNG、WebP、AVIF、GIF、BMP、DIB、TIFF、HEIC、HEIF、ICO、JXL、TGA 和带合成预览的 PSD。动画和多页文件只导出一张静态图，ICO 选择最大图标。个别特殊编码、损坏文件及超出资源限制的图片可能无法读取。

程序退出时保存设置，不保存输入列表。程序目录不可写或无法替换旧配置时，设置保存到 `%LOCALAPPDATA%\ImageC`，下次启动优先读取该位置。系统临时目录不可用时，压缩任务改用 `%LOCALAPPDATA%\ImageC\Temp`，结束后清理任务文件。

## 开发

在 Windows x64 上安装 Go 1.26 或更新版本。首次获取依赖需要网络。使用 `go run ./tools/build` 生成 Windows 资源、校验随包组件并创建便携目录。版本号来自 `VERSION`。

定向测试示例为 `go test ./internal/engine -run TestWebsiteWebP`。构建后使用 `go test ./tools/build -run TestPackagingResources -count=1` 校验发布版 EXE 的权限、DPI、图标和版本资源。原生控件测试共享应用清单，需要在管理员终端执行 `go test ./internal/ui -run TestNativeControls`。

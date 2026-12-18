# ImageC 全量迁移 Go 重构方案（待审查）

## 1. 目标与边界

- 用 Go 全量替代现有 Python/Pillow/Tkinter/PyInstaller 实现，最终仓库不保留任何 Python 运行时代码、依赖或构建链。
- 仅面向 **Windows x64** 桌面程序；GUI 使用 **walk**（原生 Win32 控件）。
- 行为等价优先：输出压缩率、目标大小硬上限、文件安全策略、配置/日志规则不回归。
- 不做：跨平台、功能增减、慢速极限压缩档位（留作迁移完成后的独立优化项）。

## 2. 已定技术决策

| 项 | 决策 |
| --- | --- |
| 语言/构建 | Go 1.24+，纯 Go（`CGO_ENABLED=0`）；walk 走 syscall，无需 C 编译器；`-ldflags "-H=windowsgui -s -w"` |
| GUI | `github.com/lxn/walk`（原生 Win32；多选、拖拽、IME、系统字体、DPI、RDP 兼容性均由系统控件保证） |
| 压缩编码器 | **原样保留**现有 5 个编码器及 DLL、许可、`manifest.json`（cjpegli / pngquant+oxipng / cwebp / avifenc） |
| 解码与变换 | 外部工具 **ImageMagick Q8**（`magick.exe`），随包放置；Go 只负责编排与像素无关的逻辑 |
| 解码备选 | 仅当 M0 验证不通过（体积/裁剪/AVIF 支持/许可）才改评估 minimal ffmpeg（自编译裁剪版）；不采用官方 119MB 大包 |
| 语言删除策略 | 迁移期间 Python 代码作为行为对照基线保留；M5 验收通过后整批删除 |

## 3. 目录结构（目标）

```text
cmd/imagec/main.go              入口：路径解析、日志、单实例/DPI（由 manifest 声明）、启动 UI
internal/config/                配置结构、默认值、读写、APP 路径与日志轮转
internal/runtime/               资源清单校验、版本探测、就绪状态
internal/compression/           请求/结果、resize 计划、重试链、命名与冲突保护、并发批处理
internal/tools/                 外部工具定位、命令构造、进程执行（取消/超时/隐藏窗口）
internal/ui/                    walk 界面与事件调度（不直接调编码器）
tools/build/main.go             唯一构建入口（校验资源 → 嵌入清单 → go build → 组装 dist → 校验产物）
winres/winres.json              go-winres 配置：图标、版本信息、UAC 清单、DPI 声明
VERSION                         版本号唯一来源（替代 pyproject.toml）
assets/app.ico                  图标（沿用）
src/third_party/codecs/windows-x64/          编码器与 manifest.json（沿用现有结构）
src/third_party/tools/windows-x64/imagemagick/  解码工具、许可证与 manifest.json（新增）
```

模块映射：`config.py`→`internal/config`，`runtime.py`→`internal/runtime`，`compression.py`→`internal/compression`，`subprocess_utils.py`→`internal/tools`，`ui.py`→`internal/ui`，`build.py`→`tools/build`。

## 4. 运行时数据与路径

- 启动顺序：解析路径 → 初始化日志 → 校验资源/清单 → 探测编码器与解码工具版本 → 创建窗口（校验失败时禁用“开始压缩”并显示原因）。
- 路径规则沿用现状：exe 所在目录可写则用该目录，否则回落到 `%LOCALAPPDATA%\ImageC\`；`config.json` 保持**同一 JSON 键与默认值**；`compression.log` 1MB × 3 份轮转。
- 配置项字段：`output_mode`、`custom_output_dir`、`target_size_kb`、`resize`、`format`、`max_workers`、`overwrite`、`allow_downscale`（不持久化输入列表）。
- 运行期资源查找：开发态回退 `src/third_party/...`；发布态在 exe 同级找 `codecs/windows-x64/` 与 `tools/windows-x64/imagemagick/`。

## 5. 单文件处理流水线（核心）

1. **认领输出路径**：完全沿用现有规则——自动输出方式（同目录/`compressed`）加 `_ic` 后缀；默认不覆盖并追加 `-1`、`-2`...；批次所有输入路径登记为受保护路径；输出与源文件相同始终拒绝，`overwrite` 也不例外。
2. **解码一次**：`magick <input> -auto-orient -strip -depth 8 PNG:<temp>/base.png`。产出无损 PNG；Go 解析 PNG IHDR 得到尺寸与是否含 alpha（含透明色表的 PNG 需验证按 RGBA 处理）。
3. **生成计划**：按现有 `_build_resize_chain` 语义（百分比/宽高框/`allow_downscale` 系数阶梯）在 Go 中计算每个计划的目标像素宽高（与 Pillow 取整规则对齐）。
4. **生成临时 PNG（每个计划一次）**：
   - 通用：`magick base.png -filter Lanczos -resize {W}x{H}! -strip -depth 8 -type TrueColor[Alpha] PNG2[4|3]:source-i.png`
   - 输出 JPG 时：`-background white -alpha remove -alpha off` 后输出 `PNG24:`（透明图白底合成）。
   - 强制 8-bit RGB/RGBA，与当前 `_convert_for_output` 的像素格式一致。
5. **编码重试链**：命令、参数、质量二分与 PNG 质量档位不变：
   - jpg：`cjpegli --target_size`，失败后 `--quality` 1..100 二分；
   - png：`pngquant --quality=a-b` 六档 + 超标时 `oxipng -o 2`；
   - webp：`cwebp -m 6 -pass 10 -size`，质量二分；
   - avif：`avifenc --speed 6 --jobs 1 --target-size`，质量二分。
6. **输出校验**：`magick identify` 验证能识别为图片，且文件大小 `<= target_size`；任何超限输出视为失败并删除候选文件。
7. **落盘**：移动到最终路径（`os.Rename` 失败时按现有逻辑回退复制后删除）；临时目录位于系统临时目录，按文件创建并在所有退出路径清理。

外部进程约束：`CREATE_NO_WINDOW` 隐藏窗口；capture stdout/stderr 并做上限截断；单命令超时 600s；取消时终止进程（必要时杀进程树）；ImageMagick 子进程设置 `MAGICK_HOME`/配置路径指向随包目录，避免读取系统注册表配置。

## 6. 必须保留的行为清单（回归基线）

- 输入展开：多选文件、选择文件夹仅扫当前层、去重归一化、支持 `.jpg/.jpeg/.jfif/.png/.webp/.avif`。
- 输出方式三档及 `_ic` 后缀规则；自定义目录为空时报错。
- 命名冲突与覆盖保护、批次输入保护、并发下的路径预占（互斥锁保证不重名）。
- 目标大小是硬上限；最低质量仍超限时仅在“允许缩小尺寸”开启时按系数阶梯重试；全部失败才报错。
- Alpha：非 JPG 保留透明（straight alpha），JPG 用白底合成；不保留元数据。
- 并发默认 `min(CPU, 4)`，可设上限 16；支持取消并停止后续计划；单文件失败不影响批次其余文件。
- 运行前校验编码器与解码工具清单 SHA-256、平台字段、版本探测；任一异常禁用开始按钮。
- exe 清单：`requireAdministrator`（管理员启动）、DPI 感知（与现有 `SetProcessDpiAwareness(1)` 一致）、图标与版本资源。

## 7. 解码工具（ImageMagick）资源与合规

- 选用官方 Windows **Q8** 便携构建并锁定具体版本；M0 阶段裁剪出实际需要的 `magick.exe` + 必要 DLL/modules/coders（仅 jpg/png/webp/avif 链路），记录下载 URL 与归档 SHA-256。
- 新增 `tools/windows-x64/manifest.json`：平台、版本、入口 exe、所有随包文件 SHA-256（`.txt` 许可证哈希按 LF 归一化，沿用现有规则）；编码器 manifest 保持原样。
- `THIRD_PARTY_NOTICES.md` 增加 ImageMagick 条目与许可证文本；保留 pngquant GPL-3.0-or-later/商业授权的发布前合规提示。
- 发布布局：`dist/image_compressor/image_compressor.exe` + `codecs/windows-x64/` + `tools/windows-x64/imagemagick/`（沿用现有 onedir 分发形态）。

## 8. GUI（walk）设计

- 窗口布局对齐现有功能：输入列表（虚拟化列表控件，支持多选移除/清空）+ “添加”菜单（原生多选文件对话框 / 文件夹对话框）+ 拖拽入窗口（`AllowDropFiles` + `DropFilesEvent`）；输出方式下拉 + 自定义目录输入/选择；参数区（目标 KB、Resize、格式、线程数、两个复选框）；开始/取消按钮；进度条；结果列表/状态提示。
- 启动时异步校验资源，失败则禁用开始并给出原因。
- 批处理在 goroutine 中执行，界面更新统一通过 `mw.Synchronize(...)` 回 UI 线程；取消通过 `context.Context` 传递到外部进程执行层；运行中关闭窗口需确认并优雅取消。
- 版本/图标/manifest 由 `winres` 生成的 `.syso` 嵌入（`go-winres` 作为 Go tool 依赖，构建时生成）。

## 9. 构建与产物校验

- `go run ./tools/build`（或 `go build ./tools/build`）为唯一构建入口：
  1. 校验第三方位图资源与 manifest（编码器 + ImageMagick）；
  2. 读 `VERSION` 生成版本资源并嵌入图标/manifest；
  3. `go build` 到 `dist/image_compressor/`；
  4. 复制 `codecs/windows-x64/` 与 `tools/windows-x64/` 到 exe 同级；
  5. 校验产物：PE 含图标、版本信息、`requireAdministrator`/DPI 清单；资源目录存在且哈希通过；外部工具未被打进 exe。
- 不使用 UPX；不保留 PyInstaller/uv/pyproject/`.venv` 相关内容。

## 10. 测试与验收门槛

- Go 单元测试覆盖：命名冲突/覆盖矩阵/批次输入保护（含并发）、resize 计划与取整、质量二分与 PNG 档位、配置往返与路径回落、清单校验（含 LF 归一化与篡改拒绝）、输出路径解析。
- 外部工具集成测试（真实调用编码器与 ImageMagick，可 `-short` 跳过）：四格式输入输出、EXIF 8 方向、透明 PNG/WebP/AVIF、调色板透明 PNG、16-bit PNG、渐进 JPEG、CMYK JPEG、损坏文件、超限失败与清理、取消终止、超时。
- 压缩率回归：固定样例集（含大图/透明/照片/截图），以迁移前 Python 版产出的体积与达标率为基线；验收要求：
  - 任何成功输出严格 `<= target_size`；
  - 相同目标/参数下输出体积不系统性地劣于 Python 基线（阈值暂定：平均偏差 ≤2%，单项 ≤5%，由审查确认）；
  - 视觉抽检无明显色偏/方向错误/透明度丢失。
- 手工验收：UAC 弹窗、目标机（含虚拟机/RDP）启动与渲染、中文路径输入、拖拽/多选、进度与取消、关闭确认、资源篡改后禁用。

## 11. 里程碑

| 阶段 | 内容 | 预估 |
| --- | --- | --- |
| M0 | 技术验证：ImageMagick Q8 裁剪与体积/许可/AVIF/EXIF 实测；样例集与 Python 基线采集；walk 最小原型（窗口/DPI/拖拽/多选/中文） | 2–3 人日 |
| M1 | Go 工程骨架、VERSION、config、runtime、tools（进程执行/取消/超时）、winres 清单 | 3–4 人日 |
| M2 | compression 核心逻辑与重试链移植 + 单元/集成测试 | 4–6 人日 |
| M3 | walk 界面与线程调度、取消、进度、日志展示 | 4–7 人日 |
| M4 | tools/build 构建脚本、资源布局、manifest、许可证与产物校验 | 2–3 人日 |
| M5 | 对比验收、修复回归；删除全部 Python 代码/测试/构建文件，更新 AGENTS.md 与 README.md | 2–3 人日 |

合计约 17–26 人日。

## 12. 风险与对策

| 风险 | 影响 | 对策 |
| --- | --- | --- |
| ImageMagick 解包体积偏大 / 依赖文件多 | 分发体积上升 | M0 实测裁剪文件集；不达标则切换 minimal ffmpeg 方案再评估 |
| ImageMagick 与 Pillow 缩放/颜色/CMYK 处理差异 | 压缩率或观感偏差 | 固定版本 + 固定参数（RGB 域缩放、去 ICC、8-bit）；样例集对比输出体积与视觉 |
| `walk` 维护活跃度较低 | 新 Go 版本兼容问题 | 锁定版本；M0 用目标 Go 版本跑通原型 |
| 清单生成/校验流程变化 | 资源完整性失效 | 沿用 SHA-256 + LF 归一化规则，测试覆盖篡改拒绝 |
| 删除 Python 后失去对照基线 | 后续回归难判定 | M5 前保留基线产物与测试样例，作为 Go 测试夹具固化 |

## 13. 待审查确认点

1. **解码工具**：接受 ImageMagick Q8 随包（宽松许可、体积需 M0 实测），以 M0 实测结果最终锁定；若不达标再评估自编译 minimal ffmpeg。
2. **exe 与程序名**：默认沿用 `image_compressor.exe` + 窗口标题“图片压缩工具”，是否需要改名为 `ImageC.exe`？
3. **配置兼容**：沿用现有 `config.json` 键、默认值与路径回落规则（推荐保留，便于旧用户配置沿用）。
4. **Python 代码删除时机**：迁移期保留作对照、M5 统一删除（推荐）；或希望一开始就删除旧实现。
5. **压缩率验收阈值**：基线体积平均偏差 ≤2%、单项 ≤5%、无成功输出超目标，是否接受？
6. **管理员权限与 DPI**：保持现在的“始终要求管理员 + System DPI 感知”，不做“按需提权”。
7. **Go module 路径**：使用本地模块名 `imagec`（不发布到远程仓库）；如有正式仓库路径请提供。

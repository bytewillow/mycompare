# MyCompare

用 [MyGo](https://mygo.egoist.dev) 原生 UI（纯 Go、GPU 绘制、无 webview）写的文件 / 文件夹对比工具。

## 界面

图标全部来自 [Lucide](https://lucide.dev)（通过 [mygoicons](https://github.com/Cyenoch/mygoicons) 以类型安全的 Go 函数引入，不在运行时下载资源），集中在 `icons.go` 一处管理；工具栏里大部分操作换成了图标按钮（交换、重新加载/扫描、展开/折叠、保存、同步、合并选择等），只给需要明确文字的主操作（保存、同步、执行）保留图标+文字，纯粹筛选性质的按钮（按状态选中、取消等）保留纯文字。`ui.Icon` 本身跟随文字颜色，不需要为深浅色各做一套图标。

右上角有一个外观切换按钮（太阳 / 月亮 / 显示器三态图标），点击在**浅色 / 深色 / 跟随系统**间循环，选择会存进会话文件，下次启动自动恢复（`theme.go`）。

标签条每个标签是一个圆角胶囊，标题文字和关闭「×」在同一个背景块里（像浏览器标签那样），不是两个各自带边框的控件拼在一起；点哪个标签的「×」都只关那一个、不会先把它切到当前；工具栏右侧有一个「关于」按钮，弹出的对话框显示应用名称和版本，两者都是从 `mygo.App.Name()`/`mygo.App.Version()` 读取（来自 `mygo.json`），不是写死的字符串。

## 功能

| 模块 | 能做什么 |
|---|---|
| **文本对比** | 左右并排或上下合并视图，单词 / 字符级行内高亮，折叠未改动的行，上一处 / 下一处跳转，增删行统计；右侧可直接编辑，鼠标悬停在差异块上可以「还原 / 保留」，Cmd/Ctrl+S 保存；自动识别 UTF-8 / UTF-8 BOM / UTF-16 / GBK(GB18030)，保存时沿用原编码和原换行符；语法高亮；**导出 HTML 对比报告** |
| **对比规则** | 忽略空白、忽略大小写、忽略空行、忽略注释（按扩展名识别 Go、C/C++/Java/C#、JS/TS、Rust、Python、Shell、YAML/TOML、INI、SQL、Lua、CSS、HTML/XML 等的注释）、忽略字符串内容、**行过滤器**（正则匹配的行不参与对比）、**替换表**（`正则 => 替换为`，两边先替换再对比）。被规则忽略或只差规则内容的行仍然显示，标 ≈，单独计数，不算差异。规则同时作用于文本对比和文件夹对比的「内容」方式 |
| **文件夹对比** | 递归扫描，**左右两棵独立的文件树并排显示**（不是合并成一张表），各自是 名称 / 大小 / 修改时间 三列，展开/折叠和排序在两侧自动保持一致；只在一侧存在的文件会在另一侧用括号标注「（文件名）」占位，保持两边行序对齐；**点列头排序**；三种对比方式：快速（大小 + 时间）、仅大小、内容（**多线程并发**逐字节，开了规则时文本文件再按规则比）；**时间容差可设**（0–7200 秒）；**按文件名搜索**（子串或 `*` `?` 通配符）；按通配符排除；按 全部 / 差异 / 相同 / 仅左 / 仅右 过滤；双击打开文件对比；**导出 HTML 报告**（只列差异或全部文件） |
| **文件夹同步** | 五种模式：更新右侧、镜像到右侧、更新左侧、镜像到左侧、双向更新；**多选（Cmd/Ctrl、Shift）或按状态一键选中**（左侧较新 / 右侧较新 / 全部不同 / 仅左 / 仅右）后批量复制或删除；所有操作都先出预览（复制几项、删除几项、多大），确认后执行，带进度；**删除默认移到回收站 / 废纸篓**，可在预览里关掉；「次要差异」的文件不会被同步 |
| **三方合并** | 选 左侧 / 基准 / 右侧 三个文件，按 diff3 算法自动合并；上方两栏分别显示「基准→左侧」「基准→右侧」的改动，下方是可编辑的合并结果，冲突行标红；右侧面板逐个解决冲突（用左侧 / 用右侧 / 左+右 / 右+左 / 用基准），也可以一键全部用某一侧；保存时还有冲突会提醒 |
| **十六进制对比** | 只读。每行 16 字节，左右并排显示十六进制和文本，不同的字节高亮；统计不同的字节数、首个差异偏移；上一处 / 下一处跳转。两个文件都会整个读进内存（单个文件上限 256 MB，超过直接拒绝，不是流式读取），列表只渲染可见行 |

| **会话与工作流** | **程序退出时自动保存所有打开的标签页**（路径、对比方式、对比规则），下次不带参数启动会自动恢复；**最近打开**列表显示在新建页，记录最近 20 条，点一下直接重新打开；**规则组合**：在「更多规则」对话框里把当前的规则（忽略空白/大小写/注释/行过滤器/替换表）存成一个有名字的组合，之后一键加载或删除，组合在不同会话、不同对比标签间共享 |

| **压缩包当文件夹展开** | 文件夹对比里勾选「压缩包当文件夹展开」，`.zip`、`.tar.gz`、`.tgz` 文件就会当作文件夹浏览和递归对比（解压到临时目录，关闭会话/重新扫描时自动清理）；压缩包节点带 📦 标注，内部文件**只读**，同步和删除时会自动跳过并提示 |
| **图片对比** | 打开两张 PNG/JPEG/GIF/WebP/BMP 图片时自动切到并排视图，显示尺寸和文件大小；尺寸相同时额外算出**像素级差异视图**（不同的像素标红，按差异程度调整透明度）和差异百分比 |
| **表格对比** | 打开两个 CSV 或 XLSX 文件时自动切到按单元格对比的表格视图（而不是当文本逐行比较），不同的单元格左右两个值都显示，仅一侧有的行/列单独标色；XLSX 多个工作表时可切换 |

其他：多标签会话、往窗口拖文件 / 文件夹直接开始对比（拖两个文件夹就是文件夹对比，拖三个文件就是三方合并）、二进制文件自动转十六进制对比、未保存的修改在标签上显示 `•`，关闭前会确认。

## 运行

需要 **Go 1.27+**。原生 UI 不需要 Bun，也不需要 webview（Linux 只要 GTK 3）。

```bash
cd mycompare
go mod tidy          # 第一次：下载 MyGo 和 golang.org/x/text，生成 go.sum
go test ./internal/...   # 核心算法的单元测试
go tool mygo dev     # 开发模式，改代码会自动重新编译并重启
```

### 排查启动慢和空闲占 CPU

`go tool mygo dev` 每次都会先编译，第一次还要下载和编译 MyGo，所以「出窗口要 10 秒」多半是编译时间。量启动速度请用打包后的程序：

```bash
go tool mygo build
./build/<平台>/MyCompare            # 或打开 build/ 下的 .app / .exe
```

空闲时仍占 CPU，说明窗口在不停重画。设置 `MYCOMPARE_DEBUG_FRAMES=1` 运行，终端每秒打印一次重画次数和当前标签页：

```bash
MYCOMPARE_DEBUG_FRAMES=1 go run .
# [frames] 0.0/s  新建页              ← 正常：什么都不做时不重画
# [frames] 60.0/s 文件夹 a ↔ b        ← 这个页面有东西在每帧触发重画
```

找到是哪个页面后，再用 MyGo 的 Inspector（检查器）看具体是哪个元素在动。已知会持续重画的：扫描中的转圈动画、扫描时每秒刷新一次的已用时间，这两个在扫描结束后都会停。

命令行直接打开：

```bash
go run . examples/text/left.go examples/text/right.go           # 文本对比
go run . examples/folders/left examples/folders/right           # 文件夹对比
go run . examples/merge/left.txt examples/merge/right.txt examples/merge/base.txt   # 三方合并：左 右 基准 [输出]
go run . examples/hex/a.bin examples/hex/b.bin                  # 十六进制对比
```

打包安装包（.app/.dmg、Windows 安装程序、.deb/.rpm）：

```bash
go tool mygo build
go tool mygo build -platform darwin/universal,windows/amd64,linux/amd64   # 任意一台机器交叉编译
```

## 快捷键

| 按键 | 作用 |
|---|---|
| Cmd/Ctrl+T | 回到新建页 |
| Cmd/Ctrl+W | 关闭当前会话 |
| Cmd/Ctrl+S | 保存（文本右侧 / 合并结果） |
| Cmd/Ctrl+R | 重新加载 / 重新扫描 / 重新合并 |
| Cmd/Ctrl+F | 在编辑器里查找 |
| Cmd+F8 / Shift+Cmd+F8（其他平台 Alt+F5） | 文本对比里跳到下一处 / 上一处差异 |

## 代码结构

```
main.go            入口，解析命令行
app.go             窗口、标签页、新建页、拖放、对话框
widgets.go         路径输入框等公共组件
icons.go           全部 SVG 图标的集中映射（Lucide，经 mygoicons 引入）
theme.go           外观（浅色/深色/跟随系统）切换与持久化
text.go            文本对比（MyGo 的 editor.DiffView）
linedetail.go      选中行时在下方弹出的可编辑对比面板
rules.go           按规则对比视图
rulesettings.go    对比规则的工具栏开关、「更多规则」对话框、规则组合的保存/加载
folder.go          文件夹对比 + 同步对话框
merge.go           三方合并
hex.go             十六进制对比
image.go           图片对比（并排 + 像素差异视图）
table.go           表格对比（CSV/XLSX 按单元格对比）
internal/
  linediff/        Myers 行级 diff、单词级差异
  rules/           对比规则：空白、大小写、空行、注释、字符串、行过滤、替换
  report/          HTML 对比报告（文本、文件夹）
  store/           会话 / 最近打开 / 规则组合的落盘（JSON）
  merge3/          diff3 三方合并、冲突块解析与解决
  dircmp/          目录扫描、多线程内容对比、同步计划与执行
  archive/         .zip / .tar.gz / .tgz 解压到临时目录，供文件夹对比展开浏览
  tablecmp/        CSV / XLSX 加载（后者用 excelize）与按单元格对比
  hexcmp/          逐字节对比
  fileutil/        编码识别 / 转换、二进制检测
examples/          用来试用的示例文件
```

## 发布新版本

把 `mygo.json` 的 `version` 改成新版本号，提交，再打一个加 `v` 前缀、和这个版本号一致的 tag 并推送：

```sh
git tag v0.2.0
git push origin v0.2.0
```

`.github/workflows/release.yml` 会被触发：先检查 tag 和 `mygo.json` 的 `version` 是否一致（不一致就直接失败，不会发布错误的版本），再在两个 Ubuntu 运行器上分别构建 Linux 和 Windows（MyGo 不需要 cgo，所以 Windows 的 `.exe` 和安装程序也能在 Linux 运行器上交叉编译出来，不需要 Windows 运行器），最后把两边的产物（Linux 的 `.tar.gz`/`.deb`/`.rpm`，Windows 的可执行文件和 NSIS 安装程序）一起发布成一个 GitHub Release。

**在 InstaBox 沙盒里真实验证过** `go tool mygo build -platform "windows/amd64"` 能在装了 `nsis` 包的 Linux 机器上成功交叉编译并打出 Windows 安装程序（之前只验证过 Linux，这是第一次确认 Windows 产物真的能做出来，不是照着文档假设）；也验证过 `actions/download-artifact` 下载后的目录结构、`gh release create` 用到的 glob 能正确只选中要发布的几个归档文件，不会带上 `.mygo-files`、图标等不该发布的内部文件。

已知限制：
- **不签名**：Windows 的 `.exe` 没有代码签名，SmartScreen 会警告；这次没有做 macOS 构建（如果以后要加，需要 macOS 运行器，而且没有 Apple 开发者证书的话应用会被 Gatekeeper 挡住，用户要自己右键打开）。
- 只构建了 `amd64`：如果以后要加 `arm64`，Windows 和 Linux 平台各自的产物文件名在不同架构间会一样（比如两个架构的 `MyCompare.exe` 文件名相同），会在同一个 Release 里互相覆盖，需要在上传前按架构重命名文件或者放进不同的子目录。

## 已知限制 / 下一步

- **这次的图标化 + 外观切换**：在 InstaBox 沙盒里编译验证过（`go vet`、`go test ./...`、`go build .`、`go tool mygo build` 全部通过），并实际打包运行、用 Xvfb 截图确认了浅色和深色两种外观下的真实渲染（背景、工具栏、输入框的配色，以及外观按钮本身的图标会跟着切换成太阳/月亮）。外观切换本身的逻辑（三态循环顺序、存盘、重启后恢复）用单元测试覆盖；点击那一下调用的是 `mygo.Theme.SetSource`，这是需要应用真实运行循环撑着的桌面服务，在无窗口的 `ui.NewTester` 里调用会一直卡住（这是该服务本身的限制，和对话框、剪贴板一样），所以这部分改成了手动构建+真机截图验证，而不是硬要塞进 headless 测试。验证过程中也踩了一个坑：MyGo 的 dev 运行（`go run .`）和打包后的正式程序（`go tool mygo build` 产物）各自的用户数据目录大小写不同（`mycompare` vs `MyCompare`），排查深色模式截图"看起来没切换"时发现的，记录在这里避免以后重复踩。
- **已在一台云端 Linux 沙盒（InstaBox，Debian 13 + Go 1.27.4）里编译验证**：`go mod tidy`、`go vet ./...`、`go test ./internal/...`、`go build .` 和 `go tool mygo build` 全部通过，四个对比模式（文本、文件夹、三方合并、十六进制）都带着示例数据跑起来并截图确认过界面正确。验证过程中发现并修了一个真实 bug：`internal/rules/syntax.go` 里丢弃行内注释后，如果这一行的块注释（`/* ... */`、Python 三引号等）跨到下一行没闭合，没有去掉行尾多余的空格——已修复并通过回归测试。沙盒没有 GPU，MyGo 回退到软件渲染，所以不能验证真实 GPU 加速下的外观和帧率；也没有测桌面打包产物（.app/.dmg/安装程序）在真机上的安装体验。
- 会话保存 / 最近打开 / 规则组合也已经在同一个沙盒里编译验证：`go vet`、`go test ./internal/...`（含新增的 `internal/store` 测试）、`go build`、`go tool mygo build` 全部通过；实际运行验证了——打开文件夹对比后杀退出，`~/.config/mycompare/mycompare.json` 落了盘；不带参数重新启动，标签页原样恢复（截图确认）；新建页的「最近打开」列表显示正确；在「更多规则」对话框里保存一个叫「宽松」的组合、重启进程后依然存在（截图确认）。过程中 `go vet` 挡住了一个真实 bug：`Recent` 结构体里 `Left, Right string` 两个字段共用了同一个 json 标签，导致两个字段序列化到同一个键——已修复。
- 文本对比只有右侧可编辑（MyGo DiffView 的限制）；想改左侧可以先点「⇄」交换。
- 开了对比规则后，文本对比切到自己画的视图，这个视图只读，只能「用左侧覆盖右侧」改右侧。原因是 MyGo 的 DiffView 不能自定义两行怎么算相同。
- 注释和字符串是按文件类型粗略识别的，不是真正的语法解析：不认识的扩展名不会识别注释；Python 的 `#` 在多行字符串里、C 的宏续行等边角情况可能识别错。还没有按语法元素分重要程度。
- 十六进制对比只能看不能改，文件整个读进内存，上限 256 MB。
- 没有手动对齐、查找替换（只有编辑器自带的查找）。
- 还没有：FTP / SFTP。压缩包当文件夹展开（.zip、.tar.gz、.tgz，只读）、图片对比（并排 + 像素差异视图）、表格对比（CSV/XLSX 按单元格对比）已实现，并在 InstaBox 沙盒里编译验证（`go vet`、`go test ./internal/...` 含新增的 `internal/archive`、`internal/tablecmp` 测试、`go build`）、实际运行并截图确认界面正确：压缩包节点展开后内部文件能正常递归对比；两张测试图片并排显示并算出像素差异百分比（与命令行单独验证的结果一致）；CSV 和 XLSX 都能正确加载并逐格标出差异。压缩包内部文件只读，不支持同步或删除——同步时会自动跳过并提示。
- **文本对比选中行面板 + 文件夹对比左右分栏树**：在 InstaBox 沙盒里编译验证过（`go vet`、`go test ./...` 全部子包、`go build .`、`go tool mygo build` 均通过）。
  - 选中行面板：用 `editor.DiffState` 的 `LineSelection`/`OnLineSelection`/`Hunks()` 实现，选中一行后用 `Hunks()` 找到对侧对应的行范围，下方弹出两个独立的小型 `editor.View` 可编辑框，分别对应左右两侧原文；点「应用」通过 `Buffer.Offset`+`Buffer.Edit` 按字节偏移写回主 diff 缓冲区。写了两个 headless 单元测试（`linedetail_test.go`，用 `ui.NewTester` 驱动真实 `textSession`），覆盖「选中一处改动行→面板内容正确→编辑后应用→主视图正确更新」和「选中新增行→另一侧正确标记为不存在、不会凑内容」两条路径，均通过。另外用 `MYCOMPARE_AUTO_LINE_DETAIL` 环境变量临时接管首次加载逻辑、在 Xvfb 真机截图确认了面板的真实视觉效果（标题「第 N 行」、应用/关闭图标按钮、左右两个带语法高亮的小编辑框），截图验证完成后这段临时代码已移除，不在正式代码里。
  - 文件夹对比左右分栏树：MyGo 明确不允许同一个 `ui.OutlineState`（或底层的 `ListState`）被两个 `List`/`Table` 同时渲染（会 panic "a ListState shown by two Lists"，这是本次验证时真实触发并确认的），所以改为左右各用独立的 `ui.OutlineState[string]`，渲染前用 `syncRightOutline()` 把左树的展开集合（`Open`）和 `Generation` 镜像到右树，保证两边展开状态和行序一致；选中行号（`int`）和多选批量操作（按路径存储的 `ui.Selection[string]`）本来就是跨两棵树共享的字段，不需要额外处理。只在一侧存在的文件，在另一侧显示为括号包裹的占位名称并附带「这一侧没有这个文件」的提示，而不是留空行，这样两棵树的行序始终严格对齐。真机截图确认：展开同一个文件夹时两侧同步展开，`only-left/`、`only-right.txt` 等只在一侧存在的文件用颜色和括号正确标注。

- **每个标签自带关闭按钮 + 关于对话框**：在 InstaBox 沙盒里编译验证过（`go vet`、`go test ./...` 全部子包、`go build .`、`go tool mygo build` 均通过）。
  - 标签关闭按钮：`ui.Tabs` 本身没有逐标签的关闭插槽，改为自己画标签条，每个标签是「文字按钮 + 紧邻的关闭图标按钮」两个平级的兄弟元素（不是关闭按钮嵌套在标签按钮里面），这样不需要关心点击事件会不会冒泡到外层——点哪个标签的关闭就只关那一个。写了 `tabstrip_test.go` 两个 headless 测试：一个用 `ui.NewTester` 的可访问性树（`AccessAll()`）按位置精确定位中间标签「Bravo」自己的关闭图标坐标，再用 `ClickAt` 精确点击，断言只有 Bravo 被关闭、Alpha 和 Charlie 都没动、且当前选中的标签没有先被切换到 Bravo；另一个确认点标签文字本身依然能正常切换标签，没有被新逻辑破坏。真机截图确认三个标签各自带关闭图标的真实外观。
  - 关于对话框：确认了系统关于菜单角色和 `mygo.App.ShowAboutPanel` 的文档都标注只在 macOS 生效，在 Linux/Windows 上不起作用，所以没有依赖它们，改为自己用 `ui.Modal` 做一个跨平台对话框，内容用 `mygo.App.Name()`/`mygo.App.Version()` 动态读取（来自 `mygo.json` 的 name/version 字段），不是写死的字符串。真机截图确认版本号正确显示为 `mygo.json` 里的 0.1.0。
  - 验证中又踩中了一次 README 里已经记过的坑：改完代码只跑了 `go build .`（dev 编译）就直接拿旧的 `go tool mygo build` 产物截图，结果对话框打不开——重新打包后才正常，再次确认"用改动后重新编译的二进制才算验证"这条规则。
- **标签改成单一圆角胶囊样式**（用户反馈上一版"文字按钮+独立关闭按钮并排"不是想要的效果，参考图是标题和「×」同处一个背景块里，类似浏览器标签）：验证了 MyGo 的点击命中测试不会越出元素本身传到外层容器（用 `ui.NewTester` 写了一个最小复现：外层 `Row` 和内层 `Button` 都监听点击，点内层按钮时只有内层收到，外层完全没反应），这样就能放心把关闭「×」嵌套进标签的圆角容器里，不用像上一版那样把两者拆成平级兄弟元素。新的 `tabPill` 用一个 `ui.Row` 做整个胶囊（背景随选中/悬停变化，本身监听 `Clicked()` 切换标签），内部嵌一个小号的 `ui.Row`（不是完整的 `ui.Button`，避免画出双重边框）包着关闭图标，单独监听 `Clicked()`。`tabstrip_test.go` 的两个测试相应改成按 `ui.RoleGroup`（`Row` 带 `Label` 时的可访问角色，不是 `ui.RoleButton`）定位元素，验证结果不变：点哪个标签的关闭都只关那个、不会先切换过去。

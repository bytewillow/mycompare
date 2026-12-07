package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mycompare/internal/fileutil"
	"mycompare/internal/store"
)

// session is a tab of the window: one comparison.
type session interface {
	Title() string
	View()
	// Dirty reports unsaved edits.
	Dirty() bool
	// Close stops the work the session started.
	Close()
	// State is enough to reopen the session the way it was, saved when
	// the app quits and restored when it starts with no files given.
	State() store.TabState
}

// App is the state of the window. Its fields that the view (which runs
// once, when the window opens) or any binding inside it reads are
// signals, so that part of the view updates itself the moment the field
// changes instead of needing the whole view to run again — which 1.0
// never does.
type App struct {
	win *mygo.Window
	// ctx is the window's context, captured once when the view runs; app
	// methods called later from an event handler, a goroutine's Post, or
	// before the window exists (toast, queued in pendingToasts) use it.
	ctx *ui.Context

	sessions *ui.Signal[[]session] // open tabs, in order
	tab      *ui.Signal[int]       // 0 is the start page, i the session i-1

	pendingToasts []string

	// appearance is the light/dark/system mode currently applied.
	appearance *ui.Signal[mygo.ThemeSource]

	// store is nil when the platform gave no writable per-user
	// directory: sessions, recents and rule sets then live only for
	// this run.
	store *store.Store

	// aboutOpen shows the About dialog.
	aboutOpen *ui.Signal[bool]

	// With MYCOMPARE_DEBUG_FRAMES set, the window counts its actual
	// painted frames (ui.OnFrame, which only runs while a frame is truly
	// drawn) and writes how many a second to stderr, with the tab shown,
	// to find what keeps the window painting while nothing changed. In
	// 1.0 the view itself never re-runs on its own, so this now measures
	// genuine paint cadence rather than view-rebuild cadence — a more
	// direct answer to the question the old counter was for.
	debugFrames bool
	frames      int
	frameStart  time.Time
}

func newApp(debugFrames bool) *App {
	return &App{
		sessions:    ui.NewSignalFunc[[]session](nil, nil),
		tab:         ui.NewSignal(0),
		appearance:  ui.NewSignal(mygo.ThemeSource("")),
		aboutOpen:   ui.NewSignal(false),
		debugFrames: debugFrames,
	}
}

func (a *App) countFrame() {
	a.frames++
	now := time.Now()
	if a.frameStart.IsZero() {
		a.frameStart = now
	}
	if d := now.Sub(a.frameStart); d >= time.Second {
		where := "新建页"
		tab, list := a.tab.Peek(), a.sessions.Peek()
		if tab > 0 && tab <= len(list) {
			where = list[tab-1].Title()
		}
		fmt.Fprintf(os.Stderr, "[frames] %.1f/s  %s\n", float64(a.frames)/d.Seconds(), where)
		a.frames, a.frameStart = 0, now
	}
}

// sessionIndex finds s in list, or -1.
func sessionIndex(list []session, s session) int {
	for i, o := range list {
		if o == s {
			return i
		}
	}
	return -1
}

func (a *App) view() {
	c := ui.Current()
	a.ctx = c
	for _, m := range a.pendingToasts {
		c.Toast(m)
	}
	a.pendingToasts = nil

	if a.debugFrames {
		ui.OnFrame(func(f ui.Frame) bool {
			a.countFrame()
			return true
		})
	}

	ui.Shortcut(ui.Cmd, ui.KeyT, func() { a.tab.Set(0) })
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if tab, list := a.tab.Peek(), a.sessions.Peek(); tab > 0 && tab <= len(list) {
			a.closeSession(list[tab-1])
		}
	})

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(0, 8, 0, 8), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			iconButton(icons.Plus, "新建", "新建（Cmd/Ctrl+T）").OnClick(func() { a.tab.Set(0) })
			a.tabStrip()
			iconButton(func() *ui.SVG { return appearanceIcon(a.appearance.Get()) }, "外观",
				func() string { return "外观：" + appearanceLabel(a.appearance.Get()) + "（点击切换）" }).
				OnClick(a.cycleAppearance)
			iconButton(icons.Info, "关于", "关于 MyCompare").OnClick(func() { a.aboutOpen.Set(true) })
		})
		ui.Column().Style(style.Grow(1)).Children(func() {
			ui.Show(func() bool {
				tab := a.tab.Get()
				return tab <= 0 || tab > len(a.sessions.Get())
			}, func() {
				a.home()
			})
			ui.For(a.sessions, func(s session) session { return s }, func(s session) {
				hidden := func() bool {
					tab := a.tab.Get()
					idx := sessionIndex(a.sessions.Peek(), s)
					return idx < 0 || tab != idx+1
				}
				ui.Column().Key(s).Style(style.Width(style.Fill), style.Height(style.Fill)).Hidden(hidden).Children(func() { s.View() })
			})
		})
	})
	a.aboutDialog()
}

// tabStrip draws the "新建" tab and one per session as one rounded pill
// each (label and close "x" together in the same background, as a
// browser's tabs look), rather than two separate bordered buttons side
// by side. The pill itself is a plain Row that answers OnClick to
// switch to it; the close "x" inside is a small Row of its own that
// also answers OnClick — not a full ui.Button, which would have drawn
// its own border/background inside the pill's. A click's hit test in
// MyGo does not reach outside the element it lands on (confirmed with
// ui.NewTester before writing this), so a click on the inner "x" never
// also triggers the pill's own OnClick.
func (a *App) tabStrip() {
	ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Gap(4), style.Grow(1)).Children(func() {
		a.tabPill("new", "新建", false, func() bool { return a.tab.Get() == 0 }, func() { a.tab.Set(0) }, nil)
		ui.For(a.sessions, func(s session) session { return s }, func(s session) {
			idx := func() int { return sessionIndex(a.sessions.Peek(), s) }
			title := func() string {
				t := s.Title()
				if s.Dirty() {
					t += " •"
				}
				return t
			}
			selected := func() bool { return a.tab.Get() == idx()+1 }
			a.tabPill(s, title(), true, selected, func() { a.tab.Set(idx() + 1) }, func() { a.closeSession(s) })
		})
	})
}

// tabPill draws one tab as a single rounded, clickable pill: label (and
// a trailing close "x" when closable) in one shared background that
// highlights when selected, instead of a label button and a separate
// close button that look like two distinct controls stuck together.
// title is read once (For's row runs once per key, same as a session's
// own tab staying mounted for as long as it is open) — the "•" dirty
// marker therefore only updates when something else that already
// re-evaluates this row's binding does; Dirty() itself is cheap enough
// that re-reading it from the label binding below keeps it live.
func (a *App) tabPill(key any, label string, closable bool, selected func() bool, selectIt func(), closeIt func()) {
	pill := ui.Row().Key(key).Style(style.Gap(6), style.Padding(6, 10, 6, 10), style.Radius(8), style.Align(style.Center), style.Cursor(style.CursorPointer),
		style.Dynamic(func() style.Attr {
			if selected() {
				return style.Background(style.Palette.Accent.Alpha(0.18))
			}
			return style.Hover(style.Background(style.Palette.SurfaceHover))
		})).Label(label)
	pill.OnClick(selectIt)
	pill.Children(func() {
		ui.Text(label).Style(style.SingleLine(true), style.MaxWidth(200)).TruncateMiddle()
		if closable {
			x := ui.Row().Key("close").Style(style.Padding(2), style.Radius(4), style.Cursor(style.CursorPointer), style.Hover(style.Background(style.Palette.Border))).
				Label("关闭").Tooltip("关闭这个会话（Cmd/Ctrl+W）")
			x.OnClick(closeIt)
			x.Children(func() {
				ui.Icon(icons.Close).Style(style.FontSize(13))
			})
		}
	})
}

// aboutDialog shows the application's name, version and the libraries
// it is built on. MyGo's own about-panel role and ShowAboutPanel only
// work on macOS, so this is a plain cross-platform dialog instead,
// reading the name and version MyGo itself resolved from mygo.json
// rather than repeating them as separate literals.
func (a *App) aboutDialog() {
	ui.Dialog(a.aboutOpen, func(panel ui.Element) {
		panel.Style(style.Width(380), style.Padding(24))
		ui.Column().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Text(mygo.App.Name()).Style(style.FontSize(20), style.FontWeight(style.Bold))
			ui.Text("版本 " + mygo.App.Version()).Style(style.TextColor(style.Palette.TextMuted))
			ui.Text("文本、文件夹、三方合并、十六进制、图片、表格对比工具。").
				Style(style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center), style.FontSize(13))
			ui.Text("基于 MyGo 原生 UI（纯 Go、GPU 绘制、无 webview）构建。").
				Style(style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center), style.FontSize(13))
			ui.Text("图标来自 Lucide。").Style(style.TextColor(style.Palette.TextMuted), style.FontSize(12))
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				// CheckForUpdates opens the updater's own window (its
				// English/Chinese/... strings, not this dialog's), which
				// says "up to date" or offers the newer version right
				// away — on a dev build, or one without a signing key,
				// it says updates are unavailable rather than silently
				// doing nothing, so the button is never a dead end.
				iconTextButton(icons.RefreshCW, "检查更新").OnClick(updater.CheckForUpdates)
				primaryIconTextButton(icons.Check, "好").OnClick(func() { a.aboutOpen.Set(false) })
			})
		})
	})
}

func (a *App) home() {
	root := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(40), style.Gap(20), style.Align(style.Center)).
		OnFileDrop(func(files []string) { a.openPaths(files) })
	root.Children(func() {
		ui.Text("MyCompare").Style(style.FontSize(30), style.FontWeight(style.Bold))
		ui.Text("选择对比方式，或者直接把两个文件 / 文件夹拖进窗口").Style(style.TextColor(style.Palette.TextMuted))
		ui.Row().Style(style.Gap(16), style.Wrap(true), style.Justify(style.Center), style.MaxWidth(1060)).Children(func() {
			card(icons.FileText, "文本对比", "左右并排逐行对比，行内单词级高亮；右侧可直接编辑、逐块还原并保存。",
				func() { a.add(newTextSession(a, "", "")) })
			card(icons.Folders, "文件夹对比", "递归扫描两个文件夹，标出相同、不同、仅一侧存在的文件，可按规则同步。",
				func() { a.add(newFolderSession(a, "", "")) })
			card(icons.GitMerge, "三方合并", "以共同祖先为基准自动合并两边的修改，冲突逐个选择左 / 右 / 都要。",
				func() { a.add(newMergeSession(a, "", "", "", "")) })
			card(icons.Binary, "十六进制对比", "逐字节对比二进制文件，高亮不同的字节，快速跳到下一处差异。",
				func() { a.add(newHexSession(a, "", "")) })
		})
		ui.Text("Cmd/Ctrl+T 新建 · Cmd/Ctrl+W 关闭 · Cmd/Ctrl+S 保存 · Cmd/Ctrl+R 重新加载").
			Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		a.startupSetting()
		a.recentList()
	})
}

// startupSetting shows the "启动时恢复上次的标签页" toggle, when there
// is a store to persist it in (without one, every run starts from the
// home page anyway, so the setting would have nothing to remember).
func (a *App) startupSetting() {
	if a.store == nil {
		return
	}
	restore := ui.NewSignal(!a.store.Data.NoRestore)
	ui.Checkbox(restore, "启动时恢复上次的标签页").
		Tooltip("关掉后，下次不带文件启动会直接看到这个新建页，而不是自动重新打开上次的标签页和扫描").
		OnChange(func() {
			a.store.Data.NoRestore = !restore.Peek()
			if err := a.store.Save(); err != nil {
				a.toast("保存设置失败：" + err.Error())
			}
		})
}

// recentList shows what was recently opened, if any is saved; each entry
// reopens it in a new tab. The list itself (a.store.Data.Recents) is
// plain data read once when home is made, same as before: it only
// changes through this app's own writes (recordRecent), each of which
// already goes through add -> persist, so nothing here needs to react
// to it changing out from under the page already shown.
func (a *App) recentList() {
	if a.store == nil || len(a.store.Data.Recents) == 0 {
		return
	}
	ui.Column().Style(style.Width(560), style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Icon(icons.History).Style(style.TextColor(style.Palette.TextMuted))
			ui.Text("最近打开").Style(style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
		})
		for i, r := range a.store.Data.Recents {
			if i >= 8 {
				break
			}
			r := r
			kind := map[string]string{"text": "文本", "folder": "文件夹", "merge": "合并", "hex": "十六进制", "image": "图片", "table": "表格"}[r.Kind]
			row := ui.Row().Key(i).Style(style.Gap(10), style.Padding(6, 10, 6, 10), style.Radius(8), style.Align(style.Center), style.Cursor(style.CursorPointer),
				style.Background(style.Palette.Surface), style.Hover(style.Background(style.Palette.SurfaceHover)))
			row.OnClick(func() {
				a.openRecent(r)
			})
			row.Children(func() {
				ui.Badge(kind)
				ui.Text(r.Label()).Style(style.SingleLine(true), style.Grow(1)).TruncateMiddle()
				ui.Text(r.When.Local().Format("01-02 15:04")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
		}
	})
}

func card(icon *ui.SVG, title, desc string, open func()) {
	box := ui.Column().Style(style.Width(240), style.Padding(20), style.Gap(10), style.Radius(12), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
		style.Background(style.Palette.Surface), style.Hover(style.Background(style.Palette.SurfaceHover)), style.Cursor(style.CursorPointer)).Label(title)
	box.OnClick(open)
	box.Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Icon(icon).Style(style.FontSize(22), style.TextColor(style.Palette.Accent))
			ui.Text(title).Style(style.FontSize(17), style.FontWeight(style.Bold))
		})
		ui.Text(desc).Style(style.TextColor(style.Palette.TextMuted))
	})
}

// add opens s in a new tab, remembers it in the recent list, and saves
// the session so a crash loses no more than this.
func (a *App) add(s session) {
	a.sessions.Update(func(list []session) []session { return append(list, s) })
	a.tab.Set(len(a.sessions.Peek()))
	a.recordRecent(s.State())
	a.persist()
}

// recordRecent adds t to the recent list when it names a file or folder,
// and tells the OS about it too, for its own recent-documents menus.
func (a *App) recordRecent(t store.TabState) {
	if a.store == nil || (t.Left == "" && t.Right == "") {
		return
	}
	a.store.AddRecent(store.Recent{Kind: t.Kind, Left: t.Left, Right: t.Right, Base: t.Base, Out: t.Out})
	for _, p := range []string{t.Left, t.Right, t.Base} {
		if p != "" {
			go mygo.App.AddRecentDocument(p)
		}
	}
}

// openRecent reopens a recent entry in a new tab.
func (a *App) openRecent(r store.Recent) {
	switch r.Kind {
	case "text":
		a.add(newTextSession(a, r.Left, r.Right))
	case "folder":
		a.add(newFolderSession(a, r.Left, r.Right))
	case "merge":
		a.add(newMergeSession(a, r.Left, r.Right, r.Base, r.Out))
	case "hex":
		a.add(newHexSession(a, r.Left, r.Right))
	case "image":
		a.add(newImageSession(a, r.Left, r.Right))
	case "table":
		a.add(newTableSession(a, r.Left, r.Right))
	}
}

// replace puts s in the tab of old.
func (a *App) replace(old, s session) {
	list := a.sessions.Peek()
	for i, o := range list {
		if o == old {
			old.Close()
			next := append([]session{}, list...)
			next[i] = s
			a.sessions.Set(next)
			a.persist()
			return
		}
	}
	a.add(s)
}

func (a *App) closeSession(s session) {
	remove := func() {
		list := a.sessions.Peek()
		for i, o := range list {
			if o != s {
				continue
			}
			s.Close()
			next := append(append([]session{}, list[:i]...), list[i+1:]...)
			a.sessions.Set(next)
			tab := a.tab.Peek()
			if tab > i {
				tab--
			}
			if tab == 0 && len(next) > 0 {
				tab = min(i+1, len(next))
			}
			a.tab.Set(tab)
			a.persist()
			return
		}
	}
	if s.Dirty() {
		a.confirm("关闭会话", "这个会话有未保存的修改，关闭后会丢失。", "关闭", remove)
		return
	}
	remove()
}

// persist saves the open tabs so the next run with no files given can
// restore them; a nil store makes this a no-op. A failure (a full disk,
// a permission error) used to be swallowed outright: the next run would
// open to an empty window with no sign of why. It is now logged with
// the file's path, and toasted too.
func (a *App) persist() {
	if a.store == nil {
		return
	}
	list := a.sessions.Peek()
	tabs := make([]store.TabState, 0, len(list))
	for _, s := range list {
		tabs = append(tabs, s.State())
	}
	a.store.Data.Session = store.State{Tabs: tabs, Tab: a.tab.Peek()}
	if err := a.store.Save(); err != nil {
		log.Println("mycompare: could not save settings to", a.store.Path(), ":", err)
		// a.win is nil before the window exists and during
		// OnBeforeQuit, when it is on its way out: toasting then
		// would never be seen, so persist() only queues one when a
		// window is actually around to show it eventually.
		if a.win != nil {
			a.toast("保存设置失败：" + err.Error())
		}
	}
}

// restoreOnStartup reports whether main should call restoreSession: not
// when the user turned the "启动时恢复上次的标签页" setting off (the
// home page's checkbox, persisted as store.Data.NoRestore), and not
// when MYCOMPARE_NO_RESTORE is set — a quick way to get to a clean
// window without digging through settings or deleting the store file
// by hand, which used to be the only way out of a tab that reopens
// into a scan of a huge folder, or a path that no longer exists, every
// single run.
func (a *App) restoreOnStartup() bool {
	if os.Getenv("MYCOMPARE_NO_RESTORE") != "" {
		return false
	}
	return a.store == nil || !a.store.Data.NoRestore
}

// restoreSession reopens the tabs saved by the previous run, called
// instead of openArgs when the command line named nothing.
func (a *App) restoreSession() {
	if a.store == nil {
		return
	}
	sess := a.store.Data.Session
	var list []session
	for _, t := range sess.Tabs {
		var s session
		switch t.Kind {
		case "text":
			s = newTextSessionFromState(a, t)
		case "folder":
			s = newFolderSessionFromState(a, t)
		case "merge":
			s = newMergeSessionFromState(a, t)
		case "hex":
			s = newHexSessionFromState(a, t)
		case "image":
			s = newImageSessionFromState(a, t)
		case "table":
			s = newTableSessionFromState(a, t)
		default:
			continue
		}
		list = append(list, s)
	}
	a.sessions.Set(list)
	if sess.Tab > 0 && sess.Tab <= len(list) {
		a.tab.Set(sess.Tab)
	}
}

// openArgs opens what the command line names.
func (a *App) openArgs(args []string) {
	switch len(args) {
	case 0:
	case 1, 2:
		a.openPaths(args)
	default:
		out := ""
		if len(args) > 3 {
			out = args[3]
		}
		a.add(newMergeSession(a, args[0], args[1], args[2], out))
	}
}

// openPaths opens a comparison of dropped or given paths: two folders, two
// files, or three files to merge (left, right, base).
func (a *App) openPaths(paths []string) {
	isDir := func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && st.IsDir()
	}
	switch len(paths) {
	case 0:
	case 1:
		if isDir(paths[0]) {
			a.add(newFolderSession(a, paths[0], ""))
		} else {
			a.openFiles(paths[0], "")
		}
	case 2:
		l, r := paths[0], paths[1]
		switch {
		case isDir(l) && isDir(r):
			a.add(newFolderSession(a, l, r))
		case isDir(l) || isDir(r):
			a.toast("不能把文件和文件夹放在一起对比")
		default:
			a.openFiles(l, r)
		}
	default:
		a.add(newMergeSession(a, paths[0], paths[1], paths[2], ""))
	}
}

// openFiles compares two files, as text unless either is binary.
func (a *App) openFiles(l, r string) {
	if isImagePath(firstNonEmpty(l, r)) && (l == "" || isImagePath(l)) && (r == "" || isImagePath(r)) {
		a.add(newImageSession(a, l, r))
		return
	}
	if isTablePath(firstNonEmpty(l, r)) && (l == "" || isTablePath(l)) && (r == "" || isTablePath(r)) {
		a.add(newTableSession(a, l, r))
		return
	}
	lb, _ := fileutil.IsBinary(l)
	rb, _ := fileutil.IsBinary(r)
	if lb || rb {
		a.add(newHexSession(a, l, r))
		return
	}
	a.add(newTextSession(a, l, r))
}

// update runs fn on the main thread, from any goroutine. Signals fn sets
// wake what reads them on their own; there is nothing left to do once fn
// has run, unlike 1.0's predecessor, which also had to ask for a redraw.
func (a *App) update(fn func()) {
	if a.ctx != nil {
		a.ctx.Post(fn)
		return
	}
	mygo.RunOnMain(fn)
}

// reportDone tells how exporting a report went, and opens it.
func (a *App) reportDone(path string, err error) {
	if err != nil {
		a.toast("导出失败：" + err.Error())
		return
	}
	a.toast("已导出 " + filepath.Base(path))
	go mygo.Shell.OpenPath(path)
}

// toast shows msg near the bottom of the window. Called before the
// window's view has run even once (ctx still nil, e.g. from openArgs at
// startup), it is queued and shown once the view runs and sets ctx.
func (a *App) toast(msg string) {
	if a.ctx != nil {
		a.ctx.Toast(msg)
		return
	}
	a.pendingToasts = append(a.pendingToasts, msg)
}

// browse asks for a file or a folder, and gives done the path chosen.
func (a *App) browse(title string, dir bool, current string, done func(string)) {
	go func() {
		opts := mygo.OpenDialogOptions{Parent: a.win, Title: title, Directory: dir, CreateDirectories: dir}
		if current != "" {
			if dir {
				opts.DefaultPath = current
			} else {
				opts.DefaultPath = filepath.Dir(current)
			}
		}
		paths, err := mygo.Dialog.Open(opts)
		if err != nil || len(paths) == 0 {
			return
		}
		a.update(func() { done(paths[0]) })
	}()
}

// saveAs asks where to save a file.
func (a *App) saveAs(title, near string, done func(string)) {
	go func() {
		opts := mygo.SaveDialogOptions{Parent: a.win, Title: title, CreateDirectories: true}
		if near != "" {
			opts.DefaultPath = near
		}
		p, err := mygo.Dialog.Save(opts)
		if err != nil || p == "" {
			return
		}
		a.update(func() { done(p) })
	}()
}

// confirm asks before something that cannot be undone.
func (a *App) confirm(title, msg, ok string, then func()) {
	go func() {
		r, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:        a.win,
			Type:          mygo.MessageWarning,
			Title:         title,
			Message:       msg,
			Buttons:       []string{"取消", ok},
			DefaultButton: 1,
		})
		if err == nil && r.Button == 1 {
			a.update(then)
		}
	}()
}

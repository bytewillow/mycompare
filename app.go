package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"mycompare/internal/fileutil"
	"mycompare/internal/store"
)

// session is a tab of the window: one comparison.
type session interface {
	Title() string
	View(c *ui.Context)
	// Dirty reports unsaved edits.
	Dirty() bool
	// Close stops the work the session started.
	Close()
	// State is enough to reopen the session the way it was, saved when
	// the app quits and restored when it starts with no files given.
	State() store.TabState
}

// App is the state of the window.
type App struct {
	win      *mygo.Window
	sessions []session
	tab      int // 0 is the start page, i the session i-1
	toasts   []string

	// appearance is the light/dark/system mode currently applied.
	appearance mygo.ThemeSource

	// store is nil when the platform gave no writable per-user
	// directory: sessions, recents and rule sets then live only for
	// this run.
	store *store.Store

	// aboutOpen shows the About dialog.
	aboutOpen bool

	// With MYCOMPARE_DEBUG_FRAMES set, the view counts its builds and
	// writes how many a second to stderr, with the tab shown, to find
	// what keeps the window drawing while nothing happens.
	debugFrames bool
	frames      int
	frameStart  time.Time
}

func (a *App) countFrame() {
	a.frames++
	now := time.Now()
	if a.frameStart.IsZero() {
		a.frameStart = now
	}
	if d := now.Sub(a.frameStart); d >= time.Second {
		where := "新建页"
		if a.tab > 0 && a.tab <= len(a.sessions) {
			where = a.sessions[a.tab-1].Title()
		}
		fmt.Fprintf(os.Stderr, "[frames] %.1f/s  %s\n", float64(a.frames)/d.Seconds(), where)
		a.frames, a.frameStart = 0, now
	}
}

func (a *App) view(c *ui.Context) {
	t := c.Theme()
	if a.debugFrames {
		a.countFrame()
	}
	for _, m := range a.toasts {
		c.Toast(m)
	}
	a.toasts = nil

	c.OnWindowShortcut(ui.Cmd, ui.KeyT, func() { a.tab = 0 })
	c.OnWindowShortcut(ui.Cmd, ui.KeyW, func() {
		if a.tab > 0 {
			a.closeSession(a.sessions[a.tab-1])
		}
	})

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Gap(8).PaddingX(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			iconButton(c, icons.Plus, "新建", "新建（Cmd/Ctrl+T）").OnClick(func() { a.tab = 0 })
			a.tabStrip(c)
			iconButton(c, appearanceIcon(a.appearance), "外观",
				"外观："+appearanceLabel(a.appearance)+"（点击切换）").
				OnClick(a.cycleAppearance)
			iconButton(c, icons.Info, "关于", "关于 MyCompare").OnClick(func() { a.aboutOpen = true })
		})
		ui.Column(c).Grow(1).Children(func() {
			if a.tab <= 0 || a.tab > len(a.sessions) {
				a.home(c)
				return
			}
			s := a.sessions[a.tab-1]
			ui.Column(c.Key(s)).Fill().Children(func() { s.View(c) })
		})
	})
	a.aboutDialog(c)
}

// tabStrip draws the "新建" tab and one per session as one rounded pill
// each (label and close "x" together in the same background, as a
// browser's tabs look), rather than two separate bordered buttons side
// by side. The pill itself is a plain Row that answers Clicked to
// switch to it; the close "x" inside is a small Row of its own that
// also answers Clicked — not a full ui.Button, which would have drawn
// its own border/background inside the pill's. A click's hit test in
// MyGo does not reach outside the element it lands on (confirmed with
// ui.NewTester before writing this), so a click on the inner "x" never
// also triggers the pill's own Clicked.
func (a *App) tabStrip(c *ui.Context) {
	ui.ScrollHorizontal(c).Gap(4).Grow(1).Children(func() {
		a.tabPill(c, "new", "新建", false, a.tab == 0, func() { a.tab = 0 }, nil)
		for i, s := range a.sessions {
			i, s := i, s
			title := s.Title()
			if s.Dirty() {
				title += " •"
			}
			a.tabPill(c, s, title, true, a.tab == i+1, func() { a.tab = i + 1 }, func() { a.closeSession(s) })
		}
	})
}

// tabPill draws one tab as a single rounded, clickable pill: label (and
// a trailing close "x" when closable) in one shared background that
// highlights when selected, instead of a label button and a separate
// close button that look like two distinct controls stuck together.
func (a *App) tabPill(c *ui.Context, key any, label string, closable, selected bool, selectIt func(), closeIt func()) {
	t := c.Theme()
	pill := ui.Row(c.Key(key)).Gap(6).PaddingX(10).PaddingY(6).Radius(8).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(label)
	bg := t.Surface
	if selected {
		bg = t.Accent.Alpha(0.18)
	} else if pill.Hovered() {
		bg = t.SurfaceHover
	}
	pill.Background(bg)
	if pill.Clicked() {
		selectIt()
	}
	pill.Children(func() {
		ui.Text(c, label).SingleLine().TruncateMiddle().MaxWidth(200)
		if closable {
			x := ui.Row(c.Key("close")).Padding(2).Radius(4).Cursor(ui.CursorPointer).
				Label("关闭").Tooltip("关闭这个会话（Cmd/Ctrl+W）")
			if x.Hovered() {
				x.Background(t.Border)
			}
			if x.Clicked() {
				closeIt()
			}
			x.Children(func() {
				ui.Icon(c, icons.Close).FontSize(13)
			})
		}
	})
}

// aboutDialog shows the application's name, version and the libraries
// it is built on. MyGo's own about-panel role and ShowAboutPanel only
// work on macOS, so this is a plain cross-platform dialog instead,
// reading the name and version MyGo itself resolved from mygo.json
// rather than repeating them as separate literals.
func (a *App) aboutDialog(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &a.aboutOpen, func() {
		ui.Column(c).Width(380).Padding(24).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, mygo.App.Name()).FontSize(20).Bold()
			ui.Text(c, "版本 "+mygo.App.Version()).TextColor(t.TextMuted)
			ui.Text(c, "文本、文件夹、三方合并、十六进制、图片、表格对比工具。").
				TextColor(t.TextMuted).TextAlign(ui.Center).FontSize(13)
			ui.Text(c, "基于 MyGo 原生 UI（纯 Go、GPU 绘制、无 webview）构建。").
				TextColor(t.TextMuted).TextAlign(ui.Center).FontSize(13)
			ui.Text(c, "图标来自 Lucide。").TextColor(t.TextMuted).FontSize(12)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				// CheckForUpdates opens the updater's own window (its
				// English/Chinese/... strings, not this dialog's), which
				// says "up to date" or offers the newer version right
				// away — on a dev build, or one without a signing key,
				// it says updates are unavailable rather than silently
				// doing nothing, so the button is never a dead end.
				iconTextButton(c, icons.RefreshCW, "检查更新").OnClick(updater.CheckForUpdates)
				primaryIconTextButton(c, icons.Check, "好").OnClick(func() { a.aboutOpen = false })
			})
		})
	})
}

func (a *App) home(c *ui.Context) {
	t := c.Theme()
	root := ui.Column(c).Fill().Padding(40).Gap(20).AlignItems(ui.Center)
	if files := root.DroppedFiles(); len(files) > 0 {
		a.openPaths(files)
	}
	root.Children(func() {
		ui.Text(c, "MyCompare").FontSize(30).Bold()
		ui.Text(c, "选择对比方式，或者直接把两个文件 / 文件夹拖进窗口").TextColor(t.TextMuted)
		ui.Row(c).Gap(16).Wrap().Justify(ui.Center).MaxWidth(1060).Children(func() {
			card(c, icons.FileText, "文本对比", "左右并排逐行对比，行内单词级高亮；右侧可直接编辑、逐块还原并保存。",
				func() { a.add(newTextSession(a, "", "")) })
			card(c, icons.Folders, "文件夹对比", "递归扫描两个文件夹，标出相同、不同、仅一侧存在的文件，可按规则同步。",
				func() { a.add(newFolderSession(a, "", "")) })
			card(c, icons.GitMerge, "三方合并", "以共同祖先为基准自动合并两边的修改，冲突逐个选择左 / 右 / 都要。",
				func() { a.add(newMergeSession(a, "", "", "", "")) })
			card(c, icons.Binary, "十六进制对比", "逐字节对比二进制文件，高亮不同的字节，快速跳到下一处差异。",
				func() { a.add(newHexSession(a, "", "")) })
		})
		ui.Text(c, "Cmd/Ctrl+T 新建 · Cmd/Ctrl+W 关闭 · Cmd/Ctrl+S 保存 · Cmd/Ctrl+R 重新加载").
			FontSize(12).TextColor(t.TextMuted)
		a.startupSetting(c)
		a.recentList(c)
	})
}

// startupSetting shows the "启动时恢复上次的标签页" toggle, when there
// is a store to persist it in (without one, every run starts from the
// home page anyway, so the setting would have nothing to remember).
func (a *App) startupSetting(c *ui.Context) {
	if a.store == nil {
		return
	}
	restore := !a.store.Data.NoRestore
	if ui.Checkbox(c, &restore, "启动时恢复上次的标签页").
		Tooltip("关掉后，下次不带文件启动会直接看到这个新建页，而不是自动重新打开上次的标签页和扫描").Changed() {
		a.store.Data.NoRestore = !restore
		if err := a.store.Save(); err != nil {
			a.toast("保存设置失败：" + err.Error())
		}
	}
}

// recentList shows what was recently opened, if any is saved; each entry
// reopens it in a new tab.
func (a *App) recentList(c *ui.Context) {
	t := c.Theme()
	if a.store == nil || len(a.store.Data.Recents) == 0 {
		return
	}
	ui.Column(c).Width(560).Gap(6).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.History).TextColor(t.TextMuted)
			ui.Text(c, "最近打开").Bold().TextColor(t.TextMuted)
		})
		for i, r := range a.store.Data.Recents {
			if i >= 8 {
				break
			}
			r := r
			kind := map[string]string{"text": "文本", "folder": "文件夹", "merge": "合并", "hex": "十六进制", "image": "图片", "table": "表格"}[r.Kind]
			row := ui.Row(c.Key(i)).Gap(10).PaddingX(10).PaddingY(6).Radius(8).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).Background(t.Surface)
			if row.Hovered() {
				row.Background(t.SurfaceHover)
			}
			if row.Clicked() {
				a.openRecent(r)
			}
			row.Children(func() {
				ui.Badge(c, kind)
				ui.Text(c, r.Label()).SingleLine().TruncateMiddle().Grow(1)
				ui.Text(c, r.When.Local().Format("01-02 15:04")).FontSize(12).TextColor(t.TextMuted)
			})
		}
	})
}

func card(c *ui.Context, icon *ui.SVG, title, desc string, open func()) {
	t := c.Theme()
	box := ui.Column(c).Width(240).Padding(20).Gap(10).Radius(12).
		Border(1, t.Border).Background(t.Surface).Cursor(ui.CursorPointer).Label(title)
	if box.Hovered() {
		box.Background(t.SurfaceHover)
	}
	if box.Clicked() {
		open()
	}
	box.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).FontSize(22).TextColor(t.Accent)
			ui.Text(c, title).FontSize(17).Bold()
		})
		ui.Text(c, desc).TextColor(t.TextMuted)
	})
}

// add opens s in a new tab, remembers it in the recent list, and saves
// the session so a crash loses no more than this.
func (a *App) add(s session) {
	a.sessions = append(a.sessions, s)
	a.tab = len(a.sessions)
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
	for i, o := range a.sessions {
		if o == old {
			old.Close()
			a.sessions[i] = s
			a.persist()
			return
		}
	}
	a.add(s)
}

func (a *App) closeSession(s session) {
	remove := func() {
		for i, o := range a.sessions {
			if o == s {
				s.Close()
				a.sessions = append(a.sessions[:i], a.sessions[i+1:]...)
				if a.tab > i {
					a.tab--
				}
				if a.tab == 0 && len(a.sessions) > 0 {
					a.tab = min(i+1, len(a.sessions))
				}
				a.persist()
				return
			}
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
// the file's path, and toasted too when the window is still around to
// show it — not when this runs from OnBeforeQuit, where the window is
// on its way out and a toast would never be seen.
func (a *App) persist() {
	if a.store == nil {
		return
	}
	tabs := make([]store.TabState, 0, len(a.sessions))
	for _, s := range a.sessions {
		tabs = append(tabs, s.State())
	}
	a.store.Data.Session = store.State{Tabs: tabs, Tab: a.tab}
	if err := a.store.Save(); err != nil {
		log.Println("mycompare: could not save settings to", a.store.Path(), ":", err)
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
		a.sessions = append(a.sessions, s)
	}
	if sess.Tab > 0 && sess.Tab <= len(a.sessions) {
		a.tab = sess.Tab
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

// update runs fn on the main thread, from any goroutine, and draws a new
// frame.
func (a *App) update(fn func()) {
	mygo.RunOnMain(func() {
		fn()
		if a.win != nil {
			a.win.Invalidate()
		}
	})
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

func (a *App) toast(msg string) {
	a.toasts = append(a.toasts, msg)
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

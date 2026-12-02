package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mycompare/internal/dircmp"
	"mycompare/internal/fileutil"
	"mycompare/internal/report"
	"mycompare/internal/store"
)

var compareModes = []string{"快速（大小 + 修改时间）", "仅比较大小", "内容（逐字节，可用规则）"}
var filterNames = []string{"全部", "差异", "相同", "仅左侧", "仅右侧"}

// folderSession compares two folder trees and synchronizes them.
type folderSession struct {
	app                 *App
	leftPath, rightPath string
	modeName, exclude   string
	tolerance           float64 // seconds
	expandArchives      bool    // browse .zip/.tar.gz/.tgz files as folders
	settings            *ruleSettings
	filter              int
	search               string

	res      *dircmp.Result
	visible  map[string]bool
	scanning bool
	progress dircmp.Progress
	started  time.Time
	cancel   context.CancelFunc
	err      string
	gen      int

	outline      ui.OutlineState[string] // left tree: also the shared source of truth for Open/Generation
	rightOutline ui.OutlineState[string] // right tree: Open/Generation mirrored from outline before each frame
	selected int
	chosen   ui.Selection[string] // rows chosen for batch actions
	sort     ui.SortOrder

	// Synchronization: the dialog choosing a mode, then the plan to confirm.
	syncOpen  bool
	syncMode  string
	planOpen  bool
	planTitle string
	plan      []dircmp.Action
	planList  ui.ListState
	trash     bool // delete by moving to the trash
	running   bool
	done      int
	current   string
	errs      []string

	reportAll bool
}

func newFolderSession(a *App, left, right string) *folderSession {
	s := &folderSession{
		app: a, leftPath: left, rightPath: right,
		modeName:  compareModes[0],
		exclude:   ".git;node_modules;.DS_Store;Thumbs.db",
		tolerance: 2,
		settings:  newRuleSettings(a.store),
		selected:  -1,
		syncMode:  dircmp.SyncModeNames[0],
		trash:     true,
	}
	s.outline.Generation = 1
	s.rescan()
	return s
}

// newFolderSessionFromState reopens a folder session as restoreSession
// saved it: built with empty paths so the constructor does not scan
// before the saved settings are applied, then scanned once.
func newFolderSessionFromState(a *App, t store.TabState) *folderSession {
	s := newFolderSession(a, "", "")
	s.leftPath, s.rightPath = t.Left, t.Right
	if t.Exclude != "" {
		s.exclude = t.Exclude
	}
	if t.Tolerance > 0 {
		s.tolerance = t.Tolerance
	}
	if t.ModeIndex >= 0 && t.ModeIndex < len(compareModes) {
		s.modeName = compareModes[t.ModeIndex]
	}
	s.expandArchives = t.ExpandArchives
	s.reportAll = t.ReportAll
	_ = s.settings.apply(t.Rules, t.Filters, t.Replace)
	s.search = t.Search
	if t.FilterIndex >= 0 && t.FilterIndex < len(filterNames) {
		s.filter = t.FilterIndex
	}
	s.sort = ui.SortOrder{Column: t.SortColumn, Descending: t.SortDescending}
	s.rescan()
	return s
}

func (s *folderSession) State() store.TabState {
	return store.TabState{
		Kind: "folder", Left: absPath(s.leftPath), Right: absPath(s.rightPath),
		ModeIndex: modeIndexOf(s.modeName), Exclude: s.exclude, Tolerance: s.tolerance,
		Rules: s.settings.r, Filters: s.settings.filters, Replace: s.settings.replace, ReportAll: s.reportAll,
		ExpandArchives: s.expandArchives,
		Search:         s.search,
		FilterIndex:    s.filter,
		SortColumn:     s.sort.Column,
		SortDescending: s.sort.Descending,
	}
}

func modeIndexOf(name string) int {
	for i, m := range compareModes {
		if m == name {
			return i
		}
	}
	return 0
}

func (s *folderSession) Title() string { return "文件夹 " + shortPair(s.leftPath, s.rightPath) }
func (s *folderSession) Dirty() bool   { return s.running }
func (s *folderSession) Close() {
	s.gen++
	if s.cancel != nil {
		s.cancel()
	}
	s.res.Cleanup()
}

func (s *folderSession) mode() dircmp.Mode {
	switch s.modeName {
	case compareModes[1]:
		return dircmp.SizeOnly
	case compareModes[2]:
		return dircmp.Content
	}
	return dircmp.Quick
}

func (s *folderSession) rescan() {
	if s.leftPath == "" || s.rightPath == "" {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.gen++
	gen := s.gen
	s.scanning, s.progress, s.err, s.started = true, dircmp.Progress{}, "", time.Now()
	l, r := s.leftPath, s.rightPath
	opt := dircmp.Options{
		Mode:           s.mode(),
		Exclude:        dircmp.ParseExclude(s.exclude),
		TimeTolerance:  time.Duration(s.tolerance * float64(time.Second)),
		ExpandArchives: s.expandArchives,
	}
	if s.tolerance <= 0 {
		opt.TimeTolerance = -1
	}
	if opt.Mode == dircmp.Content && s.settings.r.Active() {
		opt.Rules = s.settings.compiled
	}
	go func() {
		var mu sync.Mutex
		var last time.Time
		res, err := dircmp.Compare(ctx, l, r, opt, func(p dircmp.Progress) {
			// Several goroutines report: draw at most every 100 ms.
			mu.Lock()
			now := time.Now()
			skip := now.Sub(last) < 100*time.Millisecond && p.Compared != p.ToCompare
			if !skip {
				last = now
			}
			mu.Unlock()
			if skip {
				return
			}
			s.app.update(func() {
				if gen == s.gen {
					s.progress = p
				}
			})
		})
		s.app.update(func() {
			if gen != s.gen {
				return
			}
			s.scanning = false
			if err != nil {
				if ctx.Err() == nil {
					s.err = err.Error()
				}
				return
			}
			old := s.res
			s.res = res
			s.chosen.Clear()
			s.refilter()
			old.Cleanup()
		})
	}()
}

func (s *folderSession) stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.gen++
	s.scanning = false
}

func (s *folderSession) matches(n *dircmp.Node) bool {
	if q := strings.TrimSpace(s.search); q != "" && !nameMatches(n.Name, q) {
		return false
	}
	switch s.filter {
	case 1:
		return n.Status.Differs()
	case 2:
		return !n.Status.Differs()
	case 3:
		return n.Status == dircmp.LeftOnly
	case 4:
		return n.Status == dircmp.RightOnly
	}
	return true
}

// nameMatches matches a name with a pattern of * and ?, or as a part of
// it without them, ignoring case.
func nameMatches(name, q string) bool {
	name, q = strings.ToLower(name), strings.ToLower(q)
	if strings.ContainsAny(q, "*?[") {
		ok, _ := path.Match(q, name)
		return ok
	}
	return strings.Contains(name, q)
}

func (s *folderSession) filtering() bool {
	return s.filter != 0 || strings.TrimSpace(s.search) != ""
}

// refilter works out which items show: those matching the filter and the
// search, and the folders holding them.
func (s *folderSession) refilter() {
	s.visible = map[string]bool{}
	if s.res != nil {
		s.markVisible("")
		if s.filtering() {
			// Open the folders holding what was found.
			for rel, vis := range s.visible {
				if vis && rel != "" && s.res.Nodes[rel].IsDir {
					s.outline.Open.Add(rel)
				}
			}
		}
	}
	s.outline.Generation++
}

func (s *folderSession) markVisible(rel string) bool {
	n := s.res.Nodes[rel]
	hit := false
	for _, ch := range n.Children {
		if s.markVisible(ch) {
			hit = true
		}
	}
	vis := !s.filtering() || hit || (rel != "" && s.matches(n) && (!n.IsDir || len(n.Children) == 0 || strings.TrimSpace(s.search) != ""))
	s.visible[rel] = vis
	return vis
}

// sortKey compares two items by the column sorted by.
func (s *folderSession) less(a, b *dircmp.Node) bool {
	if a.IsDir != b.IsDir {
		return a.IsDir
	}
	size := func(e *dircmp.Entry) int64 {
		if e == nil {
			return -1
		}
		return e.Size
	}
	tm := func(e *dircmp.Entry) int64 {
		if e == nil {
			return -1
		}
		return e.ModTime.UnixNano()
	}
	cmp := 0
	switch s.sort.Column {
	case "lsize":
		cmp = compare(size(a.Left), size(b.Left))
	case "rsize":
		cmp = compare(size(a.Right), size(b.Right))
	case "ltime":
		cmp = compare(tm(a.Left), tm(b.Left))
	case "rtime":
		cmp = compare(tm(a.Right), tm(b.Right))
	case "status":
		cmp = compare(int64(a.Status), int64(b.Status))
	}
	if cmp == 0 {
		cmp = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	}
	if s.sort.Descending {
		return cmp > 0
	}
	return cmp < 0
}

func compare(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func (s *folderSession) children(rel string) []string {
	if s.res == nil {
		return nil
	}
	n := s.res.Nodes[rel]
	if n == nil || !n.IsDir {
		return nil
	}
	var out []string
	for _, ch := range n.Children {
		if s.visible[ch] {
			out = append(out, ch)
		}
	}
	if s.sort.Column != "" && s.sort.Column != "name" || s.sort.Descending {
		nodes := s.res.Nodes
		sort.SliceStable(out, func(i, j int) bool { return s.less(nodes[out[i]], nodes[out[j]]) })
	}
	return out
}

func (s *folderSession) fullPath(rel string, left bool) string {
	return s.res.RealPath(rel, left)
}

// open opens a folder, or a comparison of a file.
func (s *folderSession) open(rel string) {
	n := s.res.Nodes[rel]
	if n == nil {
		return
	}
	if n.IsDir {
		if s.outline.Open.Has(rel) {
			s.outline.Open.Remove(rel)
		} else {
			s.outline.Open.Add(rel)
		}
		return
	}
	l, r := "", ""
	if n.Left != nil {
		l = s.fullPath(rel, true)
	}
	if n.Right != nil {
		r = s.fullPath(rel, false)
	}
	s.app.openFiles(l, r)
}

func (s *folderSession) expandAll() {
	for rel, n := range s.res.Nodes {
		if n.IsDir && rel != "" {
			s.outline.Open.Add(rel)
		}
	}
}

// targets are the items an action from the menu or the toolbar acts on:
// the rows chosen, without those inside a folder chosen too.
func (s *folderSession) targets() []string {
	var out []string
	for rel := range s.chosen.All() {
		if s.res.Nodes[rel] == nil {
			continue
		}
		inside := false
		for p := path.Dir(rel); p != "." && p != ""; p = path.Dir(p) {
			if s.chosen.Has(p) {
				inside = true
				break
			}
		}
		if !inside {
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out
}

// batch proposes kind on the items chosen that it applies to.
func (s *folderSession) batch(kind dircmp.ActionKind) {
	var plan []dircmp.Action
	skipped := 0
	for _, rel := range s.targets() {
		n := s.res.Nodes[rel]
		inLeft := kind == dircmp.CopyToRight || kind == dircmp.DeleteLeft
		inRight := kind == dircmp.CopyToLeft || kind == dircmp.DeleteRight
		if (inLeft && s.res.InArchive(rel, true)) || (inRight && s.res.InArchive(rel, false)) {
			skipped++
			continue
		}
		ok := false
		switch kind {
		case dircmp.CopyToRight:
			ok = n.Left != nil && n.Status != dircmp.TypeMismatch && n.Status.Differs()
		case dircmp.CopyToLeft:
			ok = n.Right != nil && n.Status != dircmp.TypeMismatch && n.Status.Differs()
		case dircmp.DeleteLeft:
			ok = n.Left != nil
		case dircmp.DeleteRight:
			ok = n.Right != nil
		}
		if ok {
			plan = append(plan, dircmp.ActionFor(s.res, rel, kind))
		}
	}
	if skipped > 0 {
		s.app.toast(fmt.Sprintf("已跳过 %d 项压缩包内部的文件，不支持同步或删除", skipped))
	}
	s.propose(fmt.Sprintf("%s（选中的 %d 项）", kind, s.chosen.Len()), plan)
}

// chooseByStatus chooses every file shown with a status: the batch
// actions then act on them.
func (s *folderSession) chooseByStatus(match func(n *dircmp.Node) bool) {
	s.chosen.Clear()
	for rel, n := range s.res.Nodes {
		if rel != "" && !n.IsDir && s.visible[rel] && match(n) {
			s.chosen.Add(rel)
		}
	}
	if s.chosen.Len() == 0 {
		s.app.toast("当前视图里没有这类文件")
	}
}

func (s *folderSession) propose(title string, plan []dircmp.Action) {
	s.planTitle, s.plan, s.errs = title, plan, nil
	s.planList = ui.ListState{}
	s.syncOpen, s.planOpen = false, true
}

func (s *folderSession) execute() {
	plan := s.plan
	l, r := s.res.LeftRoot, s.res.RightRoot
	var remove dircmp.Remover // nil deletes for good
	if s.trash {
		remove = mygo.Shell.TrashItem
	}
	s.running, s.done, s.current, s.errs = true, 0, "", nil
	go func() {
		errs := dircmp.Execute(context.Background(), l, r, plan, remove, func(done int, cur string) {
			s.app.update(func() { s.done, s.current = done, cur })
		})
		s.app.update(func() {
			s.running = false
			for _, e := range errs {
				s.errs = append(s.errs, e.Error())
			}
			if len(errs) == 0 {
				s.planOpen = false
				s.app.toast(fmt.Sprintf("已完成 %d 项操作", len(plan)))
			}
			s.rescan()
		})
	}()
}

func (s *folderSession) exportReport() {
	res, all := s.res, s.reportAll
	near := filepath.Join(s.leftPath, "..", "文件夹对比报告.html")
	s.app.saveAs("导出 HTML 文件夹对比报告", near, func(p string) {
		go func() {
			var buf bytes.Buffer
			err := report.FolderReport(&buf, res, report.FolderOptions{All: all})
			if err == nil {
				err = os.WriteFile(p, buf.Bytes(), 0o644)
			}
			s.app.update(func() { s.app.reportDone(p, err) })
		}()
	})
}

func statusText(n *dircmp.Node) string {
	switch {
	case n.Status == dircmp.Different && n.IsDir:
		return "含差异"
	case n.Status == dircmp.Different && n.Newer < 0:
		return "左侧较新"
	case n.Status == dircmp.Different && n.Newer > 0:
		return "右侧较新"
	}
	return n.Status.String()
}

func statusColor(t *ui.Theme, n *dircmp.Node) ui.Color {
	switch n.Status {
	case dircmp.Same:
		return t.Text
	case dircmp.Minor:
		return t.TextMuted
	case dircmp.Different:
		return t.Danger
	case dircmp.LeftOnly:
		return colorLeftOnly()
	case dircmp.RightOnly:
		return colorRightOnly()
	}
	return t.Warning
}

func sizeText(n *dircmp.Node, e *dircmp.Entry) string {
	if e == nil || n.IsDir {
		return ""
	}
	return fileutil.HumanSize(e.Size)
}

func timeText(e *dircmp.Entry) string {
	if e == nil {
		return ""
	}
	return fileutil.ShortTime(e.ModTime)
}

func (s *folderSession) progressText() string {
	p := s.progress
	elapsed := time.Since(s.started).Round(time.Second)
	if p.ToCompare > 0 {
		return fmt.Sprintf("正在对比内容… %d / %d 个文件（已用 %s）", p.Compared, p.ToCompare, elapsed)
	}
	return fmt.Sprintf("正在扫描… 已找到 %d 个文件（已用 %s）", p.Listed, elapsed)
}

func (s *folderSession) View(c *ui.Context) {
	t := c.Theme()
	c.OnWindowShortcut(ui.Cmd, ui.KeyR, s.rescan)

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Gap(8).Padding(8).AlignItems(ui.Center).Children(func() {
			pathField(c, s.app, &s.leftPath, "左侧文件夹", true, s.rescan)
			iconButton(c, icons.Swap, "交换左右", "交换左右").OnClick(func() {
				s.leftPath, s.rightPath = s.rightPath, s.leftPath
				s.rescan()
			})
			pathField(c, s.app, &s.rightPath, "右侧文件夹", true, s.rescan)
		})
		toolbar(c, func() {
			if ui.Select(c, &s.modeName, compareModes).Changed() {
				s.rescan()
			}
			if s.mode() == dircmp.Content {
				s.settings.toolbar(c, s.rescan)
			}
			ui.Text(c, "时间容差").TextColor(t.TextMuted)
			if ui.NumberInput(c, &s.tolerance, 0, 7200, 1).Width(90).
				Tooltip("修改时间相差不超过这么多秒算作相同；FAT/exFAT 盘建议 2 秒，跨时区或夏令时可设 3600").Changed() {
				s.rescan()
			}
			ui.Text(c, "秒").TextColor(t.TextMuted)
			ui.Text(c, "排除").TextColor(t.TextMuted)
			if ui.TextInput(c, &s.exclude).Placeholder(".git;*.tmp").Width(200).
				Tooltip("按名称匹配的通配符，用分号分隔；回车后重新扫描").Submitted() {
				s.rescan()
			}
			if ui.Checkbox(c, &s.expandArchives, "压缩包当文件夹展开").
				Tooltip("把 .zip、.tar.gz、.tgz 文件当作文件夹浏览和对比，只读；同步和删除不作用于压缩包内部").Changed() {
				s.rescan()
			}
			ui.Spacer(c)
			iconButton(c, icons.RefreshCW, "重新扫描", "重新扫描（Cmd/Ctrl+R）").OnClick(s.rescan)
		})
		toolbar(c, func() {
			if ui.SearchField(c.Key("folder-search"), &s.search).Placeholder("按文件名搜索（支持 * ?）").Width(220).Changed() {
				s.refilter()
			}
			filter := s.filter
			ui.Segmented(c, &filter, filterNames...).Label("显示")
			if filter != s.filter {
				s.filter = filter
				s.refilter()
			}
			ui.Spacer(c)
			noRes := s.res == nil
			iconButton(c, icons.ChevronsDown, "全部展开", "全部展开").Disabled(noRes).OnClick(s.expandAll)
			iconButton(c, icons.ChevronsUp, "全部折叠", "全部折叠").Disabled(noRes).OnClick(func() { s.outline.Open.Clear() })
			ui.MenuButton(c, "导出报告", func(m *ui.Menu) {
				if m.Item("只列出差异").Disabled(noRes).Chosen() {
					s.reportAll = false
					s.exportReport()
				}
				if m.Item("列出全部文件").Disabled(noRes).Chosen() {
					s.reportAll = true
					s.exportReport()
				}
			})
			primaryIconTextButton(c, icons.FolderSync, "同步…").Disabled(noRes || s.running || s.scanning).OnClick(func() { s.syncOpen = true })
		})
		if s.res != nil && s.chosen.Len() > 0 {
			s.batchBar(c)
		} else if s.res != nil {
			ui.Row(c).Gap(6).PaddingX(10).PaddingY(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "按状态选中：").FontSize(12).TextColor(t.TextMuted)
				ui.Button(c, "左侧较新").OnClick(func() {
					s.chooseByStatus(func(n *dircmp.Node) bool { return n.Status == dircmp.Different && n.Newer < 0 })
				})
				ui.Button(c, "右侧较新").OnClick(func() {
					s.chooseByStatus(func(n *dircmp.Node) bool { return n.Status == dircmp.Different && n.Newer > 0 })
				})
				ui.Button(c, "全部不同").OnClick(func() {
					s.chooseByStatus(func(n *dircmp.Node) bool { return n.Status == dircmp.Different })
				})
				ui.Button(c, "仅左侧").OnClick(func() {
					s.chooseByStatus(func(n *dircmp.Node) bool { return n.Status == dircmp.LeftOnly })
				})
				ui.Button(c, "仅右侧").OnClick(func() {
					s.chooseByStatus(func(n *dircmp.Node) bool { return n.Status == dircmp.RightOnly })
				})
				ui.Text(c, "也可以 Cmd/Ctrl 或 Shift 点选多行").FontSize(12).TextColor(t.TextMuted)
			})
		}
		if s.scanning {
			ui.Row(c).Gap(8).PaddingX(12).PaddingY(6).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c)
				ui.Text(c, s.progressText()).TextColor(t.TextMuted).Grow(1)
				iconButton(c, icons.SquareX, "停止", "停止").OnClick(s.stop)
			})
			// The elapsed time ticks once a second, no faster.
			c.After(time.Second)
		}
		if s.err != "" {
			banner(c, s.err, t.Danger, "", nil)
		}
		if s.res == nil {
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Text(c, "选择或拖入左右两个文件夹开始对比").TextColor(t.TextMuted)
			})
			return
		}
		s.table(c)
		st := s.res.Stats
		ui.Row(c).Gap(16).PaddingX(12).PaddingY(6).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
			ui.Text(c, fmt.Sprintf("相同 %d", st.Same)).TextColor(t.TextMuted)
			if st.Minor > 0 {
				ui.Text(c, fmt.Sprintf("次要差异 %d", st.Minor)).TextColor(t.TextMuted).
					Tooltip("字节不同，但按对比规则相同")
			}
			ui.Text(c, fmt.Sprintf("不同 %d", st.Different)).TextColor(t.Danger)
			ui.Text(c, fmt.Sprintf("仅左侧 %d", st.LeftOnly)).TextColor(colorLeftOnly())
			ui.Text(c, fmt.Sprintf("仅右侧 %d", st.RightOnly)).TextColor(colorRightOnly())
			if st.Errors > 0 {
				ui.Text(c, fmt.Sprintf("错误 %d", st.Errors)).TextColor(t.Warning)
			}
			ui.Spacer(c)
			ui.Text(c, fmt.Sprintf("共 %d 个文件 · 双击打开对比 · 点列头排序", st.Files)).TextColor(t.TextMuted)
		})
	})
	s.syncDialog(c)
	s.planDialog(c)
}

func (s *folderSession) batchBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Gap(6).PaddingX(10).PaddingY(4).AlignItems(ui.Center).Background(t.Accent.Alpha(0.10)).Children(func() {
		ui.Text(c, fmt.Sprintf("已选中 %d 项", s.chosen.Len())).Bold()
		iconTextButton(c, icons.ArrowRight, "复制到右侧").OnClick(func() { s.batch(dircmp.CopyToRight) })
		iconTextButton(c, icons.ArrowLeft, "复制到左侧").OnClick(func() { s.batch(dircmp.CopyToLeft) })
		iconTextButton(c, icons.Trash, "删除左侧").OnClick(func() { s.batch(dircmp.DeleteLeft) })
		iconTextButton(c, icons.Trash, "删除右侧").OnClick(func() { s.batch(dircmp.DeleteRight) })
		ui.Spacer(c)
		iconButton(c, icons.SquareX, "取消选择", "取消选择").OnClick(func() { s.chosen.Clear() })
	})
}

func (s *folderSession) table(c *ui.Context) {
	t := c.Theme()
	res := s.res
	s.syncRightOutline()

	leftCols := []ui.TableColumn{
		{Title: "名称", ID: "name", MinWidth: 200, Sortable: true},
		{Title: "大小", ID: "lsize", Width: 90, Align: ui.End, Sortable: true},
		{Title: "修改时间", ID: "ltime", Width: 150, Sortable: true},
	}
	rightCols := []ui.TableColumn{
		{Title: "名称", ID: "name", MinWidth: 200, Sortable: true},
		{Title: "大小", ID: "rsize", Width: 90, Align: ui.End, Sortable: true},
		{Title: "修改时间", ID: "rtime", Width: 150, Sortable: true},
	}

	sorted := s.sort
	s.outline.List.Selected = &s.selected
	s.outline.List.Selection = &s.chosen
	s.outline.List.Sort = &s.sort
	s.outline.List.Label = func(row int) string {
		if n := res.Nodes[s.outline.Item(row)]; n != nil {
			return n.Name
		}
		return ""
	}
	s.outline.List.CellMenu = func(m *ui.Menu, row, col int) { s.rowMenu(m, s.outline.Item(row)) }
	s.rightOutline.List.Selected = &s.selected
	s.rightOutline.List.Selection = &s.chosen
	s.rightOutline.List.Sort = &s.sort
	s.rightOutline.List.Label = func(row int) string {
		if n := res.Nodes[s.rightOutline.Item(row)]; n != nil {
			return n.Name
		}
		return ""
	}
	s.rightOutline.List.CellMenu = func(m *ui.Menu, row, col int) { s.rowMenu(m, s.rightOutline.Item(row)) }

	timeColorFor := func(n *dircmp.Node, left bool) ui.Color {
		if n.Status != dircmp.Different || n.IsDir || n.Newer == 0 {
			return t.TextMuted
		}
		if (n.Newer < 0) == left {
			return t.Danger // the newer side
		}
		return t.TextMuted
	}

	var leftSubmitted, rightSubmitted bool
	ui.Row(c).Grow(1).Gap(1).Children(func() {
		ui.Column(c.Key("left-tree")).Grow(1).FillHeight().Children(func() {
			leftSubmitted = ui.OutlineTable(c, &s.outline, leftCols, s.children(""), s.children, func(rel string, col int) {
				n := res.Nodes[rel]
				if n == nil {
					return
				}
				color := statusColor(t, n)
				switch col {
				case 0:
					nodeNameCell(c, n, color, true)
				case 1:
					ui.Text(c, sizeText(n, n.Left)).TextColor(color).SingleLine()
				case 2:
					ui.Text(c, timeText(n.Left)).TextColor(timeColorFor(n, true)).SingleLine()
				}
			}).Grow(1).Submitted()
		})
		ui.Box(c).Width(1).FillHeight().Background(t.Border)
		ui.Column(c.Key("right-tree")).Grow(1).FillHeight().Children(func() {
			rightSubmitted = ui.OutlineTable(c, &s.rightOutline, rightCols, s.children(""), s.children, func(rel string, col int) {
				n := res.Nodes[rel]
				if n == nil {
					return
				}
				color := statusColor(t, n)
				switch col {
				case 0:
					nodeNameCell(c, n, color, false)
				case 1:
					ui.Text(c, sizeText(n, n.Right)).TextColor(color).SingleLine()
				case 2:
					ui.Text(c, timeText(n.Right)).TextColor(timeColorFor(n, false)).SingleLine()
				}
			}).Grow(1).Submitted()
		})
	})

	if s.sort != sorted {
		s.outline.Generation++ // the children come in another order
		s.rightOutline.Generation++
	}
	if (leftSubmitted || rightSubmitted) && s.selected >= 0 {
		s.open(s.outline.Item(s.selected))
	}
}

// nodeNameCell renders a tree's name cell: the archive marker and the
// directory slash as before, a tooltip for a problem reading the file,
// and a parenthesized name (instead of a blank row) where this side has
// no entry for it, so a left-only or right-only file still shows where
// it would sit in the other tree's order without claiming the other
// side also has it.
func nodeNameCell(c *ui.Context, n *dircmp.Node, color ui.Color, left bool) {
	name := n.Name
	archiveHere := (n.Left != nil && n.Left.Archive) || (n.Right != nil && n.Right.Archive)
	if archiveHere {
		name = "📦 " + name
	}
	if n.IsDir {
		name += "/"
	}
	present := n.Left != nil
	if !left {
		present = n.Right != nil
	}
	if !present && !n.IsDir {
		name = "（" + name + "）"
	}
	txt := ui.Text(c, name).TextColor(color).SingleLine().TruncateMiddle()
	switch {
	case archiveHere:
		txt.Tooltip("压缩包，当文件夹浏览和对比；只读，不支持同步或删除内部文件")
	case n.Err != "":
		txt.Tooltip(n.Err)
	case !present && !n.IsDir:
		txt.Tooltip("这一侧没有这个文件")
	}
}

// syncRightOutline mirrors the left tree's open folders and generation
// onto the right tree before either renders, so both show the same rows
// in the same order. The two trees are otherwise fully independent
// ui.OutlineState values — MyGo panics if one state is given to two
// Lists/Tables in the same frame — but they must agree on which folders
// are expanded for a side-by-side comparison to line up at all.
func (s *folderSession) syncRightOutline() {
	if s.rightOutline.Open.Len() == s.outline.Open.Len() {
		same := true
		for rel := range s.outline.Open.All() {
			if !s.rightOutline.Open.Has(rel) {
				same = false
				break
			}
		}
		if same {
			return
		}
	}
	s.rightOutline.Open.Clear()
	for rel := range s.outline.Open.All() {
		s.rightOutline.Open.Add(rel)
	}
	s.rightOutline.Generation = s.outline.Generation
}

func (s *folderSession) rowMenu(m *ui.Menu, rel string) {
	if s.res == nil {
		return
	}
	n := s.res.Nodes[rel]
	if n == nil || rel == "" {
		return
	}
	if s.chosen.Len() > 1 && s.chosen.Has(rel) {
		label := fmt.Sprintf("（%d 项）", s.chosen.Len())
		if m.Item("复制到右侧 →" + label).Chosen() {
			s.batch(dircmp.CopyToRight)
		}
		if m.Item("← 复制到左侧" + label).Chosen() {
			s.batch(dircmp.CopyToLeft)
		}
		m.Separator()
		if m.Item("删除左侧" + label).Chosen() {
			s.batch(dircmp.DeleteLeft)
		}
		if m.Item("删除右侧" + label).Chosen() {
			s.batch(dircmp.DeleteRight)
		}
		return
	}
	mismatch := n.Status == dircmp.TypeMismatch
	if m.Item("打开对比").Disabled(n.IsDir).Chosen() {
		s.open(rel)
	}
	if m.Item("在文件管理器中显示").Chosen() {
		p := s.fullPath(rel, n.Left != nil)
		go mygo.Shell.ShowItemInFolder(p)
	}
	m.Separator()
	if m.Item("复制到右侧 →").Disabled(n.Left == nil || mismatch).Chosen() {
		s.propose("复制到右侧", []dircmp.Action{dircmp.ActionFor(s.res, rel, dircmp.CopyToRight)})
	}
	if m.Item("← 复制到左侧").Disabled(n.Right == nil || mismatch).Chosen() {
		s.propose("复制到左侧", []dircmp.Action{dircmp.ActionFor(s.res, rel, dircmp.CopyToLeft)})
	}
	m.Separator()
	if m.Item("删除左侧").Disabled(n.Left == nil).Chosen() {
		s.propose("删除左侧", []dircmp.Action{dircmp.ActionFor(s.res, rel, dircmp.DeleteLeft)})
	}
	if m.Item("删除右侧").Disabled(n.Right == nil).Chosen() {
		s.propose("删除右侧", []dircmp.Action{dircmp.ActionFor(s.res, rel, dircmp.DeleteRight)})
	}
}

func (s *folderSession) syncDialog(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &s.syncOpen, func() {
		ui.Column(c).Width(520).Padding(20).Gap(14).Children(func() {
			ui.Text(c, "同步文件夹").FontSize(18).Bold()
			ui.Text(c, "先生成操作预览，确认后才会真正修改文件。只做部分文件时，可以在列表里按状态选中或多选后用批量操作。").
				TextColor(t.TextMuted)
			ui.RadioGroup(c, func() {
				for _, name := range dircmp.SyncModeNames {
					ui.Radio(c, &s.syncMode, name, name)
				}
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				ui.Button(c, "取消").OnClick(func() { s.syncOpen = false })
				primaryIconTextButton(c, icons.Eye, "预览操作").OnClick(func() {
					mode := dircmp.UpdateRight
					for i, name := range dircmp.SyncModeNames {
						if name == s.syncMode {
							mode = dircmp.SyncMode(i)
						}
					}
					s.propose("同步："+s.syncMode, dircmp.Plan(s.res, mode))
				})
			})
		})
	})
}

func (s *folderSession) planDialog(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &s.planOpen, func() {
		ui.Column(c).Width(680).Height(540).Padding(20).Gap(12).Children(func() {
			ui.Text(c, s.planTitle).FontSize(18).Bold()
			var copies, deletes int
			var bytes int64
			for _, a := range s.plan {
				if a.Kind.IsDelete() {
					deletes++
				} else {
					copies++
					bytes += a.Size
				}
			}
			ui.Text(c, fmt.Sprintf("共 %d 项：复制 %d 项（%s），删除 %d 项", len(s.plan), copies, fileutil.HumanSize(bytes), deletes)).
				TextColor(t.TextMuted)
			if deletes > 0 {
				ui.Checkbox(c, &s.trash, "删除时移到回收站 / 废纸篓（推荐）")
				if !s.trash {
					ui.Text(c, "注意：直接删除不经过回收站，无法撤销。").TextColor(t.Danger)
				}
			}
			ui.List(c, &s.planList, len(s.plan), func(i int) {
				a := s.plan[i]
				color := t.Text
				if a.Kind.IsDelete() {
					color = t.Danger
				}
				ui.Row(c).Gap(10).PaddingX(8).PaddingY(3).Children(func() {
					ui.Text(c, a.Kind.String()).TextColor(color).Width(80).SingleLine()
					name := a.Rel
					if a.IsDir {
						name += "/"
					}
					ui.Text(c, name).SingleLine().TruncateMiddle().Grow(1)
					ui.Text(c, fileutil.HumanSize(a.Size)).TextColor(t.TextMuted).SingleLine()
				})
			}).Grow(1).Border(1, t.Border).Radius(6).Children(func() {
				if len(s.plan) == 0 {
					ui.Text(c, "没有需要执行的操作。").TextColor(t.TextMuted).Padding(12)
				}
			})
			if s.running {
				ui.Progress(c, float64(s.done)/float64(max(len(s.plan), 1)))
				ui.Text(c, s.current).TextColor(t.TextMuted).SingleLine().TruncateMiddle()
			}
			for _, e := range s.errs {
				ui.Text(c, e).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				ui.Button(c, "关闭").Disabled(s.running).OnClick(func() { s.planOpen = false })
				primaryIconTextButton(c, icons.Play, "执行").Disabled(s.running || len(s.plan) == 0 || len(s.errs) > 0).OnClick(s.execute)
			})
		})
	})
}

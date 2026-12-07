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
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mycompare/internal/dircmp"
	"mycompare/internal/fileutil"
	"mycompare/internal/report"
	"mycompare/internal/store"
)

var compareModes = []string{"快速（大小 + 修改时间）", "仅比较大小", "内容（逐字节，可用规则）"}
var filterNames = []string{"全部", "差异", "相同", "仅左侧", "仅右侧"}

// folderSession compares two folder trees and synchronizes them.
//
// openFolders, selected and chosen are each shared between the left and
// right trees (one *ui.Set or *ui.Signal given to both OutlineTable
// calls), which keeps them in lockstep automatically — a simpler
// replacement for the pre-1.0 syncRightOutline step, which had to copy
// the left tree's open set onto the right one's every frame because
// each side held its own OutlineState.
type folderSession struct {
	app                 *App
	leftPath, rightPath *ui.Signal[string]
	modeName            *ui.Signal[string]
	exclude             *ui.Signal[string]
	tolerance           *ui.Signal[float64] // seconds
	expandArchives      *ui.Signal[bool]    // browse .zip/.tar.gz/.tgz files as folders
	settings            *ruleSettings
	filter              *ui.Signal[int]
	search              *ui.Signal[string]

	res *ui.Signal[*dircmp.Result]
	// visible and filterGen implement the same "plain data plus a
	// counter signal" pattern as ruleView's items: visible is recomputed
	// in full by refilter (whole-tree walk, too costly to redo from a
	// memo on every row query), and filterGen is bumped each time so
	// that children(), read from inside OutlineTable's reactive roots
	// and children callbacks, has one cheap signal to subscribe to.
	visible   map[string]bool
	filterGen *ui.Signal[int]
	scanning  *ui.Signal[bool]
	progress  *ui.Signal[dircmp.Progress]
	started   time.Time
	cancel    context.CancelFunc
	err       *ui.Signal[string]
	gen       int

	openFolders *ui.Set[string]    // shared: which folders are expanded
	selected    *ui.Signal[string] // shared: the row highlighted, "" none
	chosen      *ui.Set[string]    // shared: rows chosen for batch actions
	sort        *ui.Signal[ui.SortOrder]

	// Synchronization: the dialog choosing a mode, then the plan to confirm.
	syncOpen *ui.Signal[bool]
	syncMode *ui.Signal[string]
	planOpen *ui.Signal[bool]
	planInfo *ui.Signal[planInfo]
	trash    *ui.Signal[bool] // delete by moving to the trash
	running  *ui.Signal[bool]
	done     *ui.Signal[int]
	current  *ui.Signal[string]

	reportAll bool
}

// planInfo is the plan dialog's title, the actions proposed and any
// errors executing them hit, set together by propose and by execute's
// completion.
type planInfo struct {
	title   string
	actions []dircmp.Action
	errs    []string
}

func newFolderSession(a *App, left, right string) *folderSession {
	s := &folderSession{
		app: a, leftPath: ui.NewSignal(left), rightPath: ui.NewSignal(right),
		modeName:       ui.NewSignal(compareModes[0]),
		exclude:        ui.NewSignal(".git;node_modules;.DS_Store;Thumbs.db"),
		tolerance:      ui.NewSignal(2.0),
		expandArchives: ui.NewSignal(false),
		settings:       newRuleSettings(a.store),
		filter:         ui.NewSignal(0),
		search:         ui.NewSignal(""),

		res:       ui.NewSignalFunc[*dircmp.Result](nil, nil),
		filterGen: ui.NewSignal(0),
		scanning:  ui.NewSignal(false),
		progress:  ui.NewSignal(dircmp.Progress{}),
		err:       ui.NewSignal(""),

		openFolders: ui.NewSet[string](),
		selected:    ui.NewSignal(""),
		chosen:      ui.NewSet[string](),
		sort:        ui.NewSignal(ui.SortOrder{}),

		syncOpen: ui.NewSignal(false),
		syncMode: ui.NewSignal(dircmp.SyncModeNames[0]),
		planOpen: ui.NewSignal(false),
		planInfo: ui.NewSignalFunc(planInfo{}, nil),
		trash:    ui.NewSignal(true),
		running:  ui.NewSignal(false),
		done:     ui.NewSignal(0),
		current:  ui.NewSignal(""),
	}
	s.rescan()
	return s
}

// newFolderSessionFromState reopens a folder session as restoreSession
// saved it: built with empty paths so the constructor does not scan
// before the saved settings are applied, then scanned once.
func newFolderSessionFromState(a *App, t store.TabState) *folderSession {
	s := newFolderSession(a, "", "")
	s.leftPath.Set(t.Left)
	s.rightPath.Set(t.Right)
	if t.Exclude != "" {
		s.exclude.Set(t.Exclude)
	}
	if t.Tolerance > 0 {
		s.tolerance.Set(t.Tolerance)
	}
	if t.ModeIndex >= 0 && t.ModeIndex < len(compareModes) {
		s.modeName.Set(compareModes[t.ModeIndex])
	}
	s.expandArchives.Set(t.ExpandArchives)
	s.reportAll = t.ReportAll
	_ = s.settings.apply(t.Rules, t.Filters, t.Replace)
	s.search.Set(t.Search)
	if t.FilterIndex >= 0 && t.FilterIndex < len(filterNames) {
		s.filter.Set(t.FilterIndex)
	}
	s.sort.Set(ui.SortOrder{Column: t.SortColumn, Descending: t.SortDescending})
	s.rescan()
	return s
}

func (s *folderSession) State() store.TabState {
	sort := s.sort.Peek()
	return store.TabState{
		Kind: "folder", Left: absPath(s.leftPath.Peek()), Right: absPath(s.rightPath.Peek()),
		ModeIndex: modeIndexOf(s.modeName.Peek()), Exclude: s.exclude.Peek(), Tolerance: s.tolerance.Peek(),
		Rules: s.settings.r.Peek(), Filters: s.settings.filters.Peek(), Replace: s.settings.replace.Peek(), ReportAll: s.reportAll,
		ExpandArchives: s.expandArchives.Peek(),
		Search:         s.search.Peek(),
		FilterIndex:    s.filter.Peek(),
		SortColumn:     sort.Column,
		SortDescending: sort.Descending,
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

func (s *folderSession) Title() string {
	return "文件夹 " + shortPair(s.leftPath.Peek(), s.rightPath.Peek())
}
func (s *folderSession) Dirty() bool { return s.running.Peek() }
func (s *folderSession) Close() {
	s.gen++
	if s.cancel != nil {
		s.cancel()
	}
	s.res.Peek().Cleanup()
}

// mode reads modeName with Get, not Peek: called both from a plain
// handler (rescan) and from a ui.Show cond (deciding whether to show
// the rules toolbar) that must re-evaluate when the mode changes. Get
// is safe in both: it only subscribes where something is already
// tracking the read, same as Peek would behave in rescan's handler
// context, but unlike Peek it lets the cond track modeName too — a
// real run caught the gap, the rules toolbar never appearing after
// switching to content mode, since Peek there established no
// subscription for the cond to react to.
func (s *folderSession) mode() dircmp.Mode {
	switch s.modeName.Get() {
	case compareModes[1]:
		return dircmp.SizeOnly
	case compareModes[2]:
		return dircmp.Content
	}
	return dircmp.Quick
}

func (s *folderSession) rescan() {
	left, right := s.leftPath.Peek(), s.rightPath.Peek()
	if left == "" || right == "" {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.gen++
	gen := s.gen
	s.scanning.Set(true)
	s.progress.Set(dircmp.Progress{})
	s.err.Set("")
	s.started = time.Now()
	opt := dircmp.Options{
		Mode:           s.mode(),
		Exclude:        dircmp.ParseExclude(s.exclude.Peek()),
		TimeTolerance:  time.Duration(s.tolerance.Peek() * float64(time.Second)),
		ExpandArchives: s.expandArchives.Peek(),
	}
	if s.tolerance.Peek() <= 0 {
		opt.TimeTolerance = -1
	}
	if opt.Mode == dircmp.Content && s.settings.r.Peek().Active() {
		opt.Rules = s.settings.compiled.Peek()
	}
	go func() {
		var mu sync.Mutex
		var last time.Time
		res, err := dircmp.Compare(ctx, left, right, opt, func(p dircmp.Progress) {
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
					s.progress.Set(p)
				}
			})
		})
		s.app.update(func() {
			if gen != s.gen {
				return
			}
			s.scanning.Set(false)
			if err != nil {
				if ctx.Err() == nil {
					s.err.Set(err.Error())
				}
				return
			}
			old := s.res.Peek()
			s.res.Set(res)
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
	s.scanning.Set(false)
}

func (s *folderSession) matches(n *dircmp.Node) bool {
	if q := strings.TrimSpace(s.search.Peek()); q != "" && !nameMatches(n.Name, q) {
		return false
	}
	switch s.filter.Peek() {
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
	return s.filter.Peek() != 0 || strings.TrimSpace(s.search.Peek()) != ""
}

// refilter works out which items show: those matching the filter and the
// search, and the folders holding them.
func (s *folderSession) refilter() {
	s.visible = map[string]bool{}
	if res := s.res.Peek(); res != nil {
		s.markVisible(res, "")
		if s.filtering() {
			// Open the folders holding what was found.
			for rel, vis := range s.visible {
				if vis && rel != "" && res.Nodes[rel].IsDir {
					s.openFolders.Add(rel)
				}
			}
		}
	}
	s.filterGen.Update(func(n int) int { return n + 1 })
}

func (s *folderSession) markVisible(res *dircmp.Result, rel string) bool {
	n := res.Nodes[rel]
	hit := false
	for _, ch := range n.Children {
		if s.markVisible(res, ch) {
			hit = true
		}
	}
	vis := !s.filtering() || hit || (rel != "" && s.matches(n) && (!n.IsDir || len(n.Children) == 0 || strings.TrimSpace(s.search.Peek()) != ""))
	s.visible[rel] = vis
	return vis
}

// less compares two items by the column sorted by.
func (s *folderSession) less(a, b *dircmp.Node, order ui.SortOrder) bool {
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
	switch order.Column {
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
	if order.Descending {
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

// children subscribes to filterGen (bumped by refilter whenever a scan
// lands or the search/filter changes) so that OutlineTable's roots and
// children callbacks, which call it, re-fetch when what it returns
// should change.
func (s *folderSession) children(rel string) []string {
	s.filterGen.Get()
	res := s.res.Peek()
	if res == nil {
		return nil
	}
	n := res.Nodes[rel]
	if n == nil || !n.IsDir {
		return nil
	}
	var out []string
	for _, ch := range n.Children {
		if s.visible[ch] {
			out = append(out, ch)
		}
	}
	order := s.sort.Get()
	if order.Column != "" && order.Column != "name" || order.Descending {
		nodes := res.Nodes
		sort.SliceStable(out, func(i, j int) bool { return s.less(nodes[out[i]], nodes[out[j]], order) })
	}
	return out
}

func (s *folderSession) fullPath(rel string, left bool) string {
	return s.res.Peek().RealPath(rel, left)
}

// open opens a folder, or a comparison of a file.
func (s *folderSession) open(rel string) {
	res := s.res.Peek()
	n := res.Nodes[rel]
	if n == nil {
		return
	}
	if n.IsDir {
		s.openFolders.Toggle(rel)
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
	res := s.res.Peek()
	if res == nil {
		return
	}
	for rel, n := range res.Nodes {
		if n.IsDir && rel != "" {
			s.openFolders.Add(rel)
		}
	}
}

// targets are the items an action from the menu or the toolbar acts on:
// the rows chosen, without those inside a folder chosen too.
func (s *folderSession) targets() []string {
	res := s.res.Peek()
	var out []string
	for _, rel := range s.chosen.PeekKeys() {
		if res.Nodes[rel] == nil {
			continue
		}
		inside := false
		for p := path.Dir(rel); p != "." && p != ""; p = path.Dir(p) {
			if s.chosen.PeekHas(p) {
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
	res := s.res.Peek()
	var plan []dircmp.Action
	skipped := 0
	for _, rel := range s.targets() {
		n := res.Nodes[rel]
		inLeft := kind == dircmp.CopyToRight || kind == dircmp.DeleteLeft
		inRight := kind == dircmp.CopyToLeft || kind == dircmp.DeleteRight
		if (inLeft && res.InArchive(rel, true)) || (inRight && res.InArchive(rel, false)) {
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
			plan = append(plan, dircmp.ActionFor(res, rel, kind))
		}
	}
	if skipped > 0 {
		s.app.toast(fmt.Sprintf("已跳过 %d 项压缩包内部的文件，不支持同步或删除", skipped))
	}
	s.propose(fmt.Sprintf("%s（选中的 %d 项）", kind, s.chosen.PeekLen()), plan)
}

// chooseByStatus chooses every file shown with a status: the batch
// actions then act on them.
func (s *folderSession) chooseByStatus(match func(n *dircmp.Node) bool) {
	s.chosen.Clear()
	res := s.res.Peek()
	for rel, n := range res.Nodes {
		if rel != "" && !n.IsDir && s.visible[rel] && match(n) {
			s.chosen.Add(rel)
		}
	}
	if s.chosen.PeekLen() == 0 {
		s.app.toast("当前视图里没有这类文件")
	}
}

func (s *folderSession) propose(title string, plan []dircmp.Action) {
	s.planInfo.Set(planInfo{title: title, actions: plan})
	s.syncOpen.Set(false)
	s.planOpen.Set(true)
}

func (s *folderSession) execute() {
	info := s.planInfo.Peek()
	plan := info.actions
	res := s.res.Peek()
	l, r := res.LeftRoot, res.RightRoot
	var remove dircmp.Remover // nil deletes for good
	if s.trash.Peek() {
		remove = mygo.Shell.TrashItem
	}
	s.running.Set(true)
	s.done.Set(0)
	s.current.Set("")
	s.planInfo.Set(planInfo{title: info.title, actions: plan})
	go func() {
		errs := dircmp.Execute(context.Background(), l, r, plan, remove, func(done int, cur string) {
			s.app.update(func() { s.done.Set(done); s.current.Set(cur) })
		})
		s.app.update(func() {
			s.running.Set(false)
			var errStrs []string
			for _, e := range errs {
				errStrs = append(errStrs, e.Error())
			}
			s.planInfo.Set(planInfo{title: info.title, actions: plan, errs: errStrs})
			if len(errs) == 0 {
				s.planOpen.Set(false)
				s.app.toast(fmt.Sprintf("已完成 %d 项操作", len(plan)))
			}
			s.rescan()
		})
	}()
}

func (s *folderSession) exportReport() {
	res, all := s.res.Peek(), s.reportAll
	near := filepath.Join(s.leftPath.Peek(), "..", "文件夹对比报告.html")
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

func statusColor(t *ui.Theme, n *dircmp.Node) style.Color {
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

// progressText describes the scan under way. Its elapsed time advances
// with each progress update (frequent during a real scan) rather than a
// dedicated once-a-second clock: simpler, and close enough for a label
// that only shows while scanning.
func (s *folderSession) progressText() string {
	p := s.progress.Get()
	elapsed := time.Since(s.started).Round(time.Second)
	if p.ToCompare > 0 {
		return fmt.Sprintf("正在对比内容… %d / %d 个文件（已用 %s）", p.Compared, p.ToCompare, elapsed)
	}
	return fmt.Sprintf("正在扫描… 已找到 %d 个文件（已用 %s）", p.Listed, elapsed)
}

func (s *folderSession) View() {
	ui.Shortcut(ui.Cmd, ui.KeyR, s.rescan)

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(8), style.Align(style.Center)).Children(func() {
			pathField(s.app, s.leftPath, "左侧文件夹", true, s.rescan)
			iconButton(icons.Swap, "交换左右", "交换左右").OnClick(func() {
				l, r := s.leftPath.Peek(), s.rightPath.Peek()
				s.leftPath.Set(r)
				s.rightPath.Set(l)
				s.rescan()
			})
			pathField(s.app, s.rightPath, "右侧文件夹", true, s.rescan)
		})
		toolbar(func() {
			ui.Select(s.modeName, compareModes).OnChange(s.rescan)
			ui.Show(func() bool { return s.mode() == dircmp.Content }, func() {
				s.settings.toolbar(s.rescan)
			})
			ui.Text("时间容差").Style(style.TextColor(style.Palette.TextMuted))
			ui.NumberInput(s.tolerance, 0, 7200, 1).Style(style.Width(90)).
				Tooltip("修改时间相差不超过这么多秒算作相同；FAT/exFAT 盘建议 2 秒，跨时区或夏令时可设 3600").
				OnChange(s.rescan)
			ui.Text("秒").Style(style.TextColor(style.Palette.TextMuted))
			ui.Text("排除").Style(style.TextColor(style.Palette.TextMuted))
			ui.TextInput(s.exclude).Placeholder(".git;*.tmp").
				OnSubmit(s.rescan).Style(style.Width(200)).
				Tooltip("按名称匹配的通配符，用分号分隔；回车后重新扫描")

			ui.Checkbox(s.expandArchives, "压缩包当文件夹展开").
				Tooltip("把 .zip、.tar.gz、.tgz 文件当作文件夹浏览和对比，只读；同步和删除不作用于压缩包内部").
				OnChange(s.rescan)
			ui.Spacer()
			iconButton(icons.RefreshCW, "重新扫描", "重新扫描（Cmd/Ctrl+R）").OnClick(s.rescan)
		})
		toolbar(func() {
			ui.SearchField(s.search).Placeholder("按文件名搜索（支持 * ?）").Key("folder-search").Style(style.Width(220)).
				OnChange(s.refilter)
			ui.Segmented(s.filter, filterNames...).Label("显示").OnChange(s.refilter)
			ui.Spacer()
			noRes := func() bool { return s.res.Get() == nil }
			iconButton(icons.ChevronsDown, "全部展开", "全部展开").Disabled(noRes).OnClick(s.expandAll)
			iconButton(icons.ChevronsUp, "全部折叠", "全部折叠").Disabled(noRes).OnClick(func() { s.openFolders.Clear() })
			ui.MenuButton("导出报告", func(m *ui.Menu) {
				m.Item("只列出差异").Disabled(noRes()).OnClick(func() {
					s.reportAll = false
					s.exportReport()
				})
				m.Item("列出全部文件").Disabled(noRes()).OnClick(func() {
					s.reportAll = true
					s.exportReport()
				})
			})
			primaryIconTextButton(icons.FolderSync, "同步…").Disabled(func() bool { return noRes() || s.running.Get() || s.scanning.Get() }).
				OnClick(func() { s.syncOpen.Set(true) })
		})
		ui.Show(func() bool { return s.chosen.Len() > 0 }, func() {
			// Show's own branch body is untracked (runs once on
			// mount), so batchBar's own "已选中 N 项" read of
			// chosen.Len() needs this Dynamic around it to update
			// while more rows get picked without the count ever
			// crossing zero (the only time this Show's own cond would
			// remount the branch itself).
			ui.Dynamic(func() { s.batchBar() })
		}, func() {
			ui.Show(func() bool { return s.res.Get() != nil }, func() {
				ui.Row().Style(style.Gap(6), style.Padding(4, 10, 4, 10), style.Align(style.Center)).Children(func() {
					ui.Text("按状态选中：").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					ui.Button("左侧较新").OnClick(func() {
						s.chooseByStatus(func(n *dircmp.Node) bool { return n.Status == dircmp.Different && n.Newer < 0 })
					})
					ui.Button("右侧较新").OnClick(func() {
						s.chooseByStatus(func(n *dircmp.Node) bool { return n.Status == dircmp.Different && n.Newer > 0 })
					})
					ui.Button("全部不同").OnClick(func() {
						s.chooseByStatus(func(n *dircmp.Node) bool { return n.Status == dircmp.Different })
					})
					ui.Button("仅左侧").OnClick(func() {
						s.chooseByStatus(func(n *dircmp.Node) bool { return n.Status == dircmp.LeftOnly })
					})
					ui.Button("仅右侧").OnClick(func() {
						s.chooseByStatus(func(n *dircmp.Node) bool { return n.Status == dircmp.RightOnly })
					})
					ui.Text("也可以 Cmd/Ctrl 或 Shift 点选多行").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
			})
		})
		ui.Show(func() bool { return s.scanning.Get() }, func() {
			ui.Row().Style(style.Gap(8), style.Padding(6, 12, 6, 12), style.Align(style.Center)).Children(func() {
				ui.Spinner()
				ui.Text(func() string { return s.progressText() }).Style(style.TextColor(style.Palette.TextMuted), style.Grow(1))
				iconButton(icons.SquareX, "停止", "停止").OnClick(s.stop)
			})
		})
		ui.Show(func() bool { return s.err.Get() != "" }, func() {
			banner(s.err.Get(), style.Palette.Danger, "", nil)
		})
		ui.Show(func() bool { return s.res.Get() == nil }, func() {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text("选择或拖入左右两个文件夹开始对比").Style(style.TextColor(style.Palette.TextMuted))
			})
		}, func() {
			ui.Dynamic(func() {
				// Subscribing here (rather than inside table() itself)
				// remounts the whole dual-tree and the stats row
				// together on every rescan (a new *dircmp.Result) and
				// every refilter (filterGen bump): a full rebuild is
				// simple to reason about and correct, where the finer-
				// grained alternative — binding every cell's text to
				// its own signal — would need the cell callbacks
				// OutlineTable itself owns the reactivity of, which
				// 1.0's docs do not promise refresh the same way a
				// List row's own bindings do.
				res := s.res.Get()
				s.filterGen.Get()
				if res == nil {
					return
				}
				s.table()
				st := res.Stats
				ui.Row().Style(style.Gap(16), style.Padding(6, 12, 6, 12), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Textf("相同 %d", st.Same).Style(style.TextColor(style.Palette.TextMuted))
					if st.Minor > 0 {
						ui.Textf("次要差异 %d", st.Minor).Style(style.TextColor(style.Palette.TextMuted)).
							Tooltip("字节不同，但按对比规则相同")
					}
					ui.Textf("不同 %d", st.Different).Style(style.TextColor(style.Palette.Danger))
					ui.Textf("仅左侧 %d", st.LeftOnly).Style(style.TextColor(colorLeftOnly()))
					ui.Textf("仅右侧 %d", st.RightOnly).Style(style.TextColor(colorRightOnly()))
					if st.Errors > 0 {
						ui.Textf("错误 %d", st.Errors).Style(style.TextColor(style.Palette.Warning))
					}
					ui.Spacer()
					ui.Textf("共 %d 个文件 · 双击打开对比 · 点列头排序", st.Files).Style(style.TextColor(style.Palette.TextMuted))
				})
			})
		})
	})
	s.syncDialog()
	s.planDialog()
}

func (s *folderSession) batchBar() {
	ui.Row().Style(style.Gap(6), style.Padding(4, 10, 4, 10), style.Align(style.Center),
		style.Background(style.Palette.Accent.Alpha(0.10))).Children(func() {
		ui.Textf("已选中 %d 项", s.chosen.Len()).Style(style.FontWeight(style.Bold))
		iconTextButton(icons.ArrowRight, "复制到右侧").OnClick(func() { s.batch(dircmp.CopyToRight) })
		iconTextButton(icons.ArrowLeft, "复制到左侧").OnClick(func() { s.batch(dircmp.CopyToLeft) })
		iconTextButton(icons.Trash, "删除左侧").OnClick(func() { s.batch(dircmp.DeleteLeft) })
		iconTextButton(icons.Trash, "删除右侧").OnClick(func() { s.batch(dircmp.DeleteRight) })
		ui.Spacer()
		iconButton(icons.SquareX, "取消选择", "取消选择").OnClick(func() { s.chosen.Clear() })
	})
}

func (s *folderSession) table() {
	c := ui.Current()
	t := c.Theme()

	leftCols := []ui.TableColumn{
		{Title: "名称", ID: "name", MinWidth: 200, Sortable: true},
		{Title: "大小", ID: "lsize", Width: 90, Align: style.End, Sortable: true},
		{Title: "修改时间", ID: "ltime", Width: 150, Sortable: true},
	}
	rightCols := []ui.TableColumn{
		{Title: "名称", ID: "name", MinWidth: 200, Sortable: true},
		{Title: "大小", ID: "rsize", Width: 90, Align: style.End, Sortable: true},
		{Title: "修改时间", ID: "rtime", Width: 150, Sortable: true},
	}

	timeColorFor := func(n *dircmp.Node, left bool) style.Color {
		if n.Status != dircmp.Different || n.IsDir || n.Newer == 0 {
			return style.Palette.TextMuted
		}
		if (n.Newer < 0) == left {
			return style.Palette.Danger // the newer side
		}
		return style.Palette.TextMuted
	}

	roots := func() []string { return s.children("") }

	ui.Row().Style(style.Grow(1), style.Gap(1)).Children(func() {
		ui.Column().Key("left-tree").Style(style.Grow(1), style.Height(style.Fill)).Children(func() {
			ui.OutlineTable(roots, func(rel string) string { return rel }, s.children, leftCols, func(rel string, col int) {
				res := s.res.Peek()
				n := res.Nodes[rel]
				if n == nil {
					return
				}
				color := statusColor(t, n)
				var el ui.Element
				switch col {
				case 0:
					el = nodeNameCell(n, color, true)
				case 1:
					el = ui.Text(sizeText(n, n.Left)).Style(style.TextColor(color), style.SingleLine(true))
				case 2:
					el = ui.Text(timeText(n.Left)).Style(style.TextColor(timeColorFor(n, true)), style.SingleLine(true))
				}
				el.ContextMenu(func(m *ui.Menu) { s.rowMenu(m, rel) })
			}).Style(style.Grow(1)).Expanded(s.openFolders).Select(s.selected).SelectMany(s.chosen).Sort(s.sort).
				OnActivate(func(rel string) { s.open(rel) })
		})
		ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(style.Palette.Border))
		ui.Column().Key("right-tree").Style(style.Grow(1), style.Height(style.Fill)).Children(func() {
			ui.OutlineTable(roots, func(rel string) string { return rel }, s.children, rightCols, func(rel string, col int) {
				res := s.res.Peek()
				n := res.Nodes[rel]
				if n == nil {
					return
				}
				color := statusColor(t, n)
				var el ui.Element
				switch col {
				case 0:
					el = nodeNameCell(n, color, false)
				case 1:
					el = ui.Text(sizeText(n, n.Right)).Style(style.TextColor(color), style.SingleLine(true))
				case 2:
					el = ui.Text(timeText(n.Right)).Style(style.TextColor(timeColorFor(n, false)), style.SingleLine(true))
				}
				el.ContextMenu(func(m *ui.Menu) { s.rowMenu(m, rel) })
			}).Style(style.Grow(1)).Expanded(s.openFolders).Select(s.selected).SelectMany(s.chosen).Sort(s.sort).
				OnActivate(func(rel string) { s.open(rel) })
		})
	})
}

// nodeNameCell renders a tree's name cell: the archive marker and the
// directory slash as before, a tooltip for a problem reading the file,
// and a parenthesized name (instead of a blank row) where this side has
// no entry for it, so a left-only or right-only file still shows where
// it would sit in the other tree's order without claiming the other
// side also has it. It also carries the row's context menu, since 1.0
// has no per-row menu hook on OutlineTable itself — only an element's
// own ContextMenu, so each cell that should offer it attaches its own
// (see table(), which calls this for column 0 on both trees).
func nodeNameCell(n *dircmp.Node, color style.Color, left bool) ui.Element {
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
	txt := ui.Text(name).Style(style.TextColor(color), style.SingleLine(true)).TruncateMiddle()
	switch {
	case archiveHere:
		txt.Tooltip("压缩包，当文件夹浏览和对比；只读，不支持同步或删除内部文件")
	case n.Err != "":
		txt.Tooltip(n.Err)
	case !present && !n.IsDir:
		txt.Tooltip("这一侧没有这个文件")
	}
	return txt
}

func (s *folderSession) rowMenu(m *ui.Menu, rel string) {
	res := s.res.Peek()
	if res == nil {
		return
	}
	n := res.Nodes[rel]
	if n == nil || rel == "" {
		return
	}
	if s.chosen.PeekLen() > 1 && s.chosen.PeekHas(rel) {
		label := fmt.Sprintf("（%d 项）", s.chosen.PeekLen())
		m.Item("复制到右侧 →" + label).OnClick(func() { s.batch(dircmp.CopyToRight) })
		m.Item("← 复制到左侧" + label).OnClick(func() { s.batch(dircmp.CopyToLeft) })
		m.Separator()
		m.Item("删除左侧" + label).OnClick(func() { s.batch(dircmp.DeleteLeft) })
		m.Item("删除右侧" + label).OnClick(func() { s.batch(dircmp.DeleteRight) })
		return
	}
	mismatch := n.Status == dircmp.TypeMismatch
	m.Item("打开对比").Disabled(n.IsDir).OnClick(func() { s.open(rel) })
	m.Item("在文件管理器中显示").OnClick(func() {
		p := s.fullPath(rel, n.Left != nil)
		go mygo.Shell.ShowItemInFolder(p)
	})
	m.Separator()
	m.Item("复制到右侧 →").Disabled(n.Left == nil || mismatch).OnClick(func() {
		s.propose("复制到右侧", []dircmp.Action{dircmp.ActionFor(res, rel, dircmp.CopyToRight)})
	})
	m.Item("← 复制到左侧").Disabled(n.Right == nil || mismatch).OnClick(func() {
		s.propose("复制到左侧", []dircmp.Action{dircmp.ActionFor(res, rel, dircmp.CopyToLeft)})
	})
	m.Separator()
	m.Item("删除左侧").Disabled(n.Left == nil).OnClick(func() {
		s.propose("删除左侧", []dircmp.Action{dircmp.ActionFor(res, rel, dircmp.DeleteLeft)})
	})
	m.Item("删除右侧").Disabled(n.Right == nil).OnClick(func() {
		s.propose("删除右侧", []dircmp.Action{dircmp.ActionFor(res, rel, dircmp.DeleteRight)})
	})
}

func (s *folderSession) syncDialog() {
	ui.Dialog(s.syncOpen, func(panel ui.Element) {
		panel.Style(style.Width(520), style.Padding(20))
		ui.Column().Style(style.Gap(14)).Children(func() {
			ui.Text("同步文件夹").Style(style.FontSize(18), style.FontWeight(style.Bold))
			ui.Text("先生成操作预览，确认后才会真正修改文件。只做部分文件时，可以在列表里按状态选中或多选后用批量操作。").
				Style(style.TextColor(style.Palette.TextMuted))
			ui.RadioGroup(func() {
				for _, name := range dircmp.SyncModeNames {
					ui.Radio(s.syncMode, name, name)
				}
			})
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				ui.Button("取消").OnClick(func() { s.syncOpen.Set(false) })
				primaryIconTextButton(icons.Eye, "预览操作").OnClick(func() {
					syncMode := s.syncMode.Peek()
					mode := dircmp.UpdateRight
					for i, name := range dircmp.SyncModeNames {
						if name == syncMode {
							mode = dircmp.SyncMode(i)
						}
					}
					s.propose("同步："+syncMode, dircmp.Plan(s.res.Peek(), mode))
				})
			})
		})
	})
}

func (s *folderSession) planDialog() {
	ui.Dialog(s.planOpen, func(panel ui.Element) {
		panel.Style(style.Width(680), style.Height(540), style.Padding(20))
		ui.Column().Style(style.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				info := s.planInfo.Get()
				ui.Text(info.title).Style(style.FontSize(18), style.FontWeight(style.Bold))
				var copies, deletes int
				var totalBytes int64
				for _, a := range info.actions {
					if a.Kind.IsDelete() {
						deletes++
					} else {
						copies++
						totalBytes += a.Size
					}
				}
				ui.Textf("共 %d 项：复制 %d 项（%s），删除 %d 项", len(info.actions), copies, fileutil.HumanSize(totalBytes), deletes).
					Style(style.TextColor(style.Palette.TextMuted))
				if deletes > 0 {
					ui.Checkbox(s.trash, "删除时移到回收站 / 废纸篓（推荐）")
					ui.Show(func() bool { return !s.trash.Get() }, func() {
						ui.Text("注意：直接删除不经过回收站，无法撤销。").Style(style.TextColor(style.Palette.Danger))
					})
				}
				el := ui.List(info.actions, func(a dircmp.Action) string { return a.Kind.String() + ":" + a.Rel }, func(a dircmp.Action, r ui.ListRow) {
					color := style.Palette.Text
					if a.Kind.IsDelete() {
						color = style.Palette.Danger
					}
					ui.Row().Style(style.Gap(10), style.Padding(3, 8, 3, 8)).Children(func() {
						ui.Text(a.Kind.String()).Style(style.TextColor(color), style.Width(80), style.SingleLine(true))
						name := a.Rel
						if a.IsDir {
							name += "/"
						}
						ui.Text(name).Style(style.SingleLine(true), style.Grow(1)).TruncateMiddle()
						ui.Text(fileutil.HumanSize(a.Size)).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					})
				}).Style(style.Grow(1), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6))
				if len(info.actions) == 0 {
					el.Children(func() {
						ui.Text("没有需要执行的操作。").Style(style.TextColor(style.Palette.TextMuted), style.Padding(12))
					})
				}
				ui.Show(func() bool { return s.running.Get() }, func() {
					ui.ProgressBar(float64(s.done.Get()) / float64(max(len(info.actions), 1)))
					ui.Text(func() string { return s.current.Get() }).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).TruncateMiddle()
				})
				for _, e := range info.errs {
					ui.Text(e).Style(style.TextColor(style.Palette.Danger))
				}
				ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
					ui.Button("关闭").Disabled(func() bool { return s.running.Get() }).OnClick(func() { s.planOpen.Set(false) })
					primaryIconTextButton(icons.Play, "执行").
						Disabled(func() bool { return s.running.Get() || len(info.actions) == 0 || len(info.errs) > 0 }).
						OnClick(s.execute)
				})
			})
		})
	})
}

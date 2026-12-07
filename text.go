package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mycompare/internal/fileutil"
	"mycompare/internal/report"
	"mycompare/internal/rules"
	"mycompare/internal/store"
)

var inlineModes = []string{"按单词（合并相邻）", "按单词", "整段", "按字符", "不高亮"}

func inlineMode(name string) editor.DiffInline {
	switch name {
	case inlineModes[1]:
		return editor.DiffInlineWord
	case inlineModes[2]:
		return editor.DiffInlineWordLine
	case inlineModes[3]:
		return editor.DiffInlineChar
	case inlineModes[4]:
		return editor.DiffInlineNone
	}
	return editor.DiffInlineWordAlt
}

// textSession compares two text files side by side; the right one is
// editable. With a rule on (ignoring spaces or case) it shows a rules
// view of its own in place of MyGo's diff viewer, which has no rules.
//
// diff holds the *editor.DiffState itself: the editor package keeps its
// own retained state (fields read once at mount, Refresh() applies later
// field changes), so the signal's job is only to let the view notice
// when reload() replaces the whole object with a freshly loaded one —
// not to carry every one of its fields. layout, inline, wrap and
// expandUnchanged are this session's own signals, read by their toolbar
// controls and carried onto each new DiffState reload() builds, so the
// user's choice of layout etc. survives reloading the files (as it did
// before 1.0); only layout needs the diff view itself remounted when it
// changes (editor's own rule), which is why it, and not Wrap or
// ExpandUnchanged, is read inside the ui.Dynamic around the diff view.
type textSession struct {
	app                 *App
	leftPath, rightPath *ui.Signal[string]
	rightEnc            *ui.Signal[fileutil.Encoding]
	diff                *ui.Signal[*editor.DiffState]
	layout              *ui.Signal[int]
	inline              *ui.Signal[string]
	wrap                *ui.Signal[bool]
	expandUnchanged     *ui.Signal[bool]
	lineDetail          *ui.Signal[*lineDetailPanel]
	settings            *ruleSettings
	rules               *ruleView
	loading             *ui.Signal[bool]
	binary              *ui.Signal[bool]
	err                 *ui.Signal[string]
	gen                 int
}

func newTextSession(a *App, left, right string) *textSession {
	s := &textSession{
		app: a, leftPath: ui.NewSignal(left), rightPath: ui.NewSignal(right),
		inline: ui.NewSignal(inlineModes[0]), layout: ui.NewSignal(int(editor.DiffSplit)),
		wrap: ui.NewSignal(false), expandUnchanged: ui.NewSignal(false),
		rightEnc: ui.NewSignal(fileutil.UTF8), rules: newRuleView(), settings: newRuleSettings(a.store),
		lineDetail: ui.NewSignal[*lineDetailPanel](nil),
		loading:    ui.NewSignal(false), binary: ui.NewSignal(false), err: ui.NewSignal(""),
	}
	s.diff = ui.NewSignalFunc[*editor.DiffState](s.newDiff(editor.NewBuffer(""), editor.NewBuffer("")), nil)
	if left != "" || right != "" {
		s.reload()
	}
	return s
}

// newTextSessionFromState reopens a text session as restoreSession saved
// it, with the saved layout/split/wrap/inline settings in place before
// the first reload, so that read (async) has no race with them.
func newTextSessionFromState(a *App, t store.TabState) *textSession {
	inline := t.Inline
	if inline == "" {
		inline = inlineModes[0]
	}
	s := &textSession{
		app: a, leftPath: ui.NewSignal(t.Left), rightPath: ui.NewSignal(t.Right),
		inline: ui.NewSignal(inline), layout: ui.NewSignal(t.Layout),
		wrap: ui.NewSignal(t.Wrap), expandUnchanged: ui.NewSignal(t.ExpandUnchanged),
		rightEnc: ui.NewSignal(fileutil.UTF8), rules: newRuleView(), settings: newRuleSettings(a.store),
		lineDetail: ui.NewSignal[*lineDetailPanel](nil),
		loading:    ui.NewSignal(false), binary: ui.NewSignal(false), err: ui.NewSignal(""),
	}
	d0 := s.newDiff(editor.NewBuffer(""), editor.NewBuffer(""))
	d0.SplitPercent = t.SplitPercent
	s.diff = ui.NewSignalFunc[*editor.DiffState](d0, nil)
	_ = s.settings.apply(t.Rules, t.Filters, t.Replace)
	if t.Left != "" || t.Right != "" {
		s.reload()
	}
	return s
}

func (s *textSession) State() store.TabState {
	return store.TabState{
		Kind: "text", Left: absPath(s.leftPath.Peek()), Right: absPath(s.rightPath.Peek()),
		Rules: s.settings.r.Peek(), Filters: s.settings.filters.Peek(), Replace: s.settings.replace.Peek(),
		Layout: s.layout.Peek(), SplitPercent: s.diff.Peek().SplitPercent,
		Wrap: s.wrap.Peek(), ExpandUnchanged: s.expandUnchanged.Peek(), Inline: s.inline.Peek(),
	}
}

func (s *textSession) newDiff(old, nw *editor.Buffer) *editor.DiffState {
	d := &editor.DiffState{
		Old: old, New: nw,
		Editable:        true,
		HunkActions:     true,
		ScrollPastEnd:   true,
		KeepScrollbars:  true,
		Inline:          inlineMode(s.inline.Peek()),
		Wrap:            s.wrap.Peek(),
		ExpandUnchanged: s.expandUnchanged.Peek(),
		Layout:          editor.DiffLayout(s.layout.Peek()),
		LineSelection:   true,
		OnLineSelection: s.openLineDetail,
	}
	if s.diff != nil {
		if p := s.diff.Peek(); p != nil {
			d.SplitPercent = p.SplitPercent
		}
	}
	return d
}

func (s *textSession) syntax() *rules.Syntax {
	return rules.SyntaxFor(filepath.Base(firstNonEmpty(s.rightPath.Peek(), s.leftPath.Peek())))
}

// exportReport writes an HTML report of the comparison, under the rules
// that are on, and opens it in the browser.
func (s *textSession) exportReport() {
	rightPath := s.rightPath.Peek()
	near := "对比报告.html"
	if rightPath != "" {
		near = strings.TrimSuffix(rightPath, filepath.Ext(rightPath)) + "-对比报告.html"
	}
	d := s.diff.Peek()
	left, right := d.Old.String(), d.New.String()
	opts := report.TextOptions{
		LeftName:  firstNonEmpty(s.leftPath.Peek(), "左侧"),
		RightName: firstNonEmpty(rightPath, "右侧"),
		Rules:     s.settings.r.Peek(),
	}
	s.app.saveAs("导出 HTML 对比报告", near, func(p string) {
		go func() {
			var buf bytes.Buffer
			err := report.TextReport(&buf, left, right, opts)
			if err == nil {
				err = os.WriteFile(p, buf.Bytes(), 0o644)
			}
			s.app.update(func() { s.app.reportDone(p, err) })
		}()
	})
}

func (s *textSession) Title() string {
	return "文本 " + shortPair(s.leftPath.Peek(), s.rightPath.Peek())
}
func (s *textSession) Dirty() bool { return s.diff.Peek().New.Modified() }
func (s *textSession) Close()      { s.gen++ }

func (s *textSession) reload() {
	s.gen++
	gen := s.gen
	left, right := s.leftPath.Peek(), s.rightPath.Peek()
	s.loading.Set(true)
	s.err.Set("")
	go func() {
		lb, lberr := fileutil.IsBinary(left)
		rb, rberr := fileutil.IsBinary(right)
		var lt, rt string
		_, re := fileutil.UTF8, fileutil.UTF8
		var lerr, rerr error
		if !lb && !rb {
			lt, _, lerr = fileutil.ReadText(left)
			rt, re, rerr = fileutil.ReadText(right)
		}
		s.app.update(func() {
			if gen != s.gen {
				return
			}
			s.loading.Set(false)
			s.binary.Set(lb || rb)
			if err := firstErr(lberr, rberr, lerr, rerr); err != nil {
				s.err.Set(err.Error())
				return
			}
			lang := editor.LanguageFor(filepath.Base(firstNonEmpty(right, left)))
			old, nw := editor.NewBuffer(lt), editor.NewBuffer(rt)
			old.SetLanguage(lang)
			nw.SetLanguage(lang)
			s.rightEnc.Set(re)
			s.diff.Set(s.newDiff(old, nw))
		})
	}()
	s.lineDetail.Set(nil)
}

func (s *textSession) swap() {
	do := func() {
		l, r := s.leftPath.Peek(), s.rightPath.Peek()
		s.leftPath.Set(r)
		s.rightPath.Set(l)
		s.reload()
	}
	if s.Dirty() {
		s.app.confirm("交换左右", "右侧有未保存的修改，交换后会重新读取文件，修改会丢失。", "交换", do)
		return
	}
	do()
}

func (s *textSession) save() {
	if !s.Dirty() {
		return
	}
	if s.rightPath.Peek() == "" {
		s.app.saveAs("保存右侧文本", s.leftPath.Peek(), func(p string) {
			s.rightPath.Set(p)
			s.write()
		})
		return
	}
	s.write()
}

func (s *textSession) write() {
	d := s.diff.Peek()
	var buf bytes.Buffer
	if _, err := d.New.WriteTo(&buf); err != nil {
		s.app.toast("保存失败：" + err.Error())
		return
	}
	data, err := fileutil.Encode(buf.Bytes(), s.rightEnc.Peek())
	rightPath := s.rightPath.Peek()
	if err == nil {
		err = fileutil.WriteFile(rightPath, data)
	}
	if err != nil {
		s.app.toast("保存失败：" + err.Error())
		return
	}
	d.New.MarkSaved()
	s.app.toast("已保存 " + filepath.Base(rightPath))
}

func (s *textSession) View() {
	ui.Shortcut(ui.Cmd, ui.KeyS, s.save)
	ui.Shortcut(ui.Cmd, ui.KeyR, s.reload)

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(8), style.Align(style.Center)).Children(func() {
			pathField(s.app, s.leftPath, "左侧文件", false, s.reload)
			iconButton(icons.Swap, "交换左右", "交换左右").OnClick(s.swap)
			pathField(s.app, s.rightPath, "右侧文件（可编辑）", false, s.reload)
		})
		toolbar(func() {
			ui.Segmented(s.layout, "左右并排", "上下合并").Label("布局")
			ui.Show(func() bool { return !s.settings.r.Get().Active() }, func() {
				ui.Select(s.inline, inlineModes).OnChange(func() {
					d := s.diff.Peek()
					d.Inline = inlineMode(s.inline.Peek())
					d.Refresh()
				})
				ui.Checkbox(s.wrap, "自动换行").OnChange(func() {
					d := s.diff.Peek()
					d.Wrap = s.wrap.Peek()
					d.Refresh()
				})
			})
			s.settings.toolbar(func() {})
			ui.Checkbox(s.expandUnchanged, "显示全部行").OnChange(func() {
				d := s.diff.Peek()
				d.ExpandUnchanged = s.expandUnchanged.Peek()
				d.Refresh()
			})
			ui.Spacer()

			ui.Dynamic(func() {
				useRules := s.settings.r.Get().Active()
				d := s.diff.Get()
				if useRules {
					s.rules.refresh(d.Old, d.New, s.settings.compiled.Get(), s.syntax(), s.expandUnchanged.Get())
				}
				var hunks, i, added, deleted int
				var inside bool
				if useRules {
					hunks, i, inside = len(s.rules.hunks), s.rules.cur, s.rules.cur >= 0
					added, deleted = s.rules.added, s.rules.deleted
				} else {
					hunks = len(d.Hunks())
					i, inside = d.CurrentHunk()
					added, deleted = d.Stats()
				}
				goTo := func(k int) {
					if useRules {
						s.rules.goTo(k)
					} else {
						d.GoToHunk(k)
					}
				}
				label := fmt.Sprintf("%d 处差异", hunks)
				switch {
				case s.loading.Get():
					label = "加载中…"
				case !useRules && d.Comparing():
					label = "对比中…"
				case hunks == 0 && useRules:
					label = "按当前规则内容相同"
				case hunks == 0 && (s.leftPath.Peek() != "" || s.rightPath.Peek() != ""):
					label = "内容完全相同"
				case i >= 0 && inside:
					label = fmt.Sprintf("第 %d / %d 处", i+1, hunks)
				}
				ui.Text(label).Style(style.TextColor(style.Palette.TextMuted))
				if useRules && s.rules.minor > 0 {
					ui.Textf("另有 %d 行次要差异（≈）", s.rules.minor).Style(style.TextColor(style.Palette.Accent)).
						Tooltip("这些行按当前规则视为相同，或被规则忽略，不计入差异")
				}
				prev := i
				if inside {
					prev = i - 1
				}
				iconButton(icons.ChevronUp, "上一处差异", "上一处差异").Disabled(prev < 0).OnClick(func() { goTo(prev) })
				iconButton(icons.ChevronDown, "下一处差异", "下一处差异").Disabled(i+1 >= hunks).OnClick(func() { goTo(i + 1) })
				ui.Textf("+%d  −%d", added, deleted).Style(style.TextColor(style.Palette.TextMuted))
			})
			ui.Text(func() string { return string(s.rightEnc.Get()) }).Style(style.TextColor(style.Palette.TextMuted)).Tooltip("右侧文件的编码，保存时沿用")
			iconButton(icons.FileOutput, "导出报告", "按当前规则导出 HTML 对比报告").OnClick(s.exportReport)
			iconButton(icons.RefreshCW, "重新加载", "重新加载（Cmd/Ctrl+R）").OnClick(s.reload)
			primaryIconTextButton(icons.Save, "保存右侧").Tooltip("Cmd/Ctrl+S").Disabled(func() bool { return !s.Dirty() }).OnClick(s.save)
		})
		ui.Show(func() bool { return s.binary.Get() }, func() {
			banner("其中有二进制文件，文本对比不适用。", style.Palette.Warning, "改用十六进制对比", func() {
				s.app.replace(s, newHexSession(s.app, s.leftPath.Peek(), s.rightPath.Peek()))
			})
		})
		ui.Show(func() bool { return s.err.Get() != "" }, func() {
			banner(s.err.Get(), style.Palette.Danger, "", nil)
		})
		ui.Dynamic(func() {
			r := s.settings.r.Get()
			useRules := r.Active()
			d := s.diff.Get()
			layout := s.layout.Get()
			if useRules {
				banner("按规则对比："+strings.Join(r.Summary(), "、")+"。这个视图只读，可以用「用左侧覆盖右侧」改右侧；清除规则后可以直接编辑。",
					style.Palette.Accent, "清除规则", func() { _ = s.settings.apply(rules.Rules{}, "", "") })
				s.rules.view(editor.DiffLayout(layout) == editor.DiffSplit).Style(style.Grow(1), style.Width(style.Fill))
				return
			}
			// A Dynamic, not a Show: Show's branch body runs once and
			// stays, so swapping to a different selected line while a
			// panel is already open (lineDetail going from one non-nil
			// panel to another, the cond's bool never changing) would
			// leave the old panel on screen — a real gap a selection
			// change surfaced. Dynamic's body is itself the tracked
			// read, so it remakes the panel each time the signal's
			// value changes, nil or not.
			ui.Dynamic(func() {
				p := s.lineDetail.Get()
				if p == nil {
					return
				}
				p.view(s)
			})
			d.Layout = editor.DiffLayout(layout)
			editor.DiffView(d).Style(style.Grow(1), style.Width(style.Fill))
		})
	})
}

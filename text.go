package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
type textSession struct {
	app                     *App
	leftPath, rightPath     string
	leftEnc, rightEnc       fileutil.Encoding
	diff                    *editor.DiffState
	inline                  string
	lineDetail              *lineDetailPanel
	settings                *ruleSettings
	rules                   *ruleView
	loading, binary         bool
	err                     string
	gen                     int
}

func newTextSession(a *App, left, right string) *textSession {
	s := &textSession{app: a, leftPath: left, rightPath: right, inline: inlineModes[0], rightEnc: fileutil.UTF8, rules: newRuleView(), settings: newRuleSettings(a.store)}
	s.diff = s.newDiff(editor.NewBuffer(""), editor.NewBuffer(""))
	if left != "" || right != "" {
		s.reload()
	}
	return s
}

// newTextSessionFromState reopens a text session as restoreSession saved
// it. It does not call newTextSession: that would call reload (an async
// read) before the saved layout/split/wrap/inline settings below are
// written into s.diff, racing the read's completion to decide whether
// they or the defaults end up applied. Setting them first, synchronously,
// then calling reload once, has no such race.
func newTextSessionFromState(a *App, t store.TabState) *textSession {
	inline := t.Inline
	if inline == "" {
		inline = inlineModes[0]
	}
	s := &textSession{
		app: a, leftPath: t.Left, rightPath: t.Right, inline: inline,
		rightEnc: fileutil.UTF8, rules: newRuleView(), settings: newRuleSettings(a.store),
	}
	s.diff = s.newDiff(editor.NewBuffer(""), editor.NewBuffer(""))
	s.diff.Layout = editor.DiffLayout(t.Layout)
	s.diff.SplitPercent = t.SplitPercent
	s.diff.Wrap = t.Wrap
	s.diff.ExpandUnchanged = t.ExpandUnchanged
	_ = s.settings.apply(t.Rules, t.Filters, t.Replace)
	if s.leftPath != "" || s.rightPath != "" {
		s.reload()
	}
	return s
}

func (s *textSession) State() store.TabState {
	return store.TabState{
		Kind: "text", Left: absPath(s.leftPath), Right: absPath(s.rightPath),
		Rules: s.settings.r, Filters: s.settings.filters, Replace: s.settings.replace,
		Layout: int(s.diff.Layout), SplitPercent: s.diff.SplitPercent,
		Wrap: s.diff.Wrap, ExpandUnchanged: s.diff.ExpandUnchanged, Inline: s.inline,
	}
}

func (s *textSession) newDiff(old, nw *editor.Buffer) *editor.DiffState {
	d := &editor.DiffState{
		Old: old, New: nw,
		Editable:        true,
		HunkActions:     true,
		ScrollPastEnd:   true,
		KeepScrollbars:  true,
		Inline:          inlineMode(s.inline),
		LineSelection:   true,
		OnLineSelection: s.openLineDetail,
	}
	if p := s.diff; p != nil {
		d.Layout, d.SplitPercent, d.Wrap, d.ExpandUnchanged = p.Layout, p.SplitPercent, p.Wrap, p.ExpandUnchanged
	}
	return d
}

func (s *textSession) syntax() *rules.Syntax {
	return rules.SyntaxFor(filepath.Base(firstNonEmpty(s.rightPath, s.leftPath)))
}

// exportReport writes an HTML report of the comparison, under the rules
// that are on, and opens it in the browser.
func (s *textSession) exportReport() {
	near := "对比报告.html"
	if s.rightPath != "" {
		near = strings.TrimSuffix(s.rightPath, filepath.Ext(s.rightPath)) + "-对比报告.html"
	}
	left, right := s.diff.Old.String(), s.diff.New.String()
	opts := report.TextOptions{
		LeftName:  firstNonEmpty(s.leftPath, "左侧"),
		RightName: firstNonEmpty(s.rightPath, "右侧"),
		Rules:     s.settings.r,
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

func (s *textSession) Title() string { return "文本 " + shortPair(s.leftPath, s.rightPath) }
func (s *textSession) Dirty() bool   { return s.diff.New.Modified() }
func (s *textSession) Close()        { s.gen++ }

func (s *textSession) reload() {
	s.gen++
	gen := s.gen
	left, right := s.leftPath, s.rightPath
	s.loading, s.err = true, ""
	go func() {
		lb, lberr := fileutil.IsBinary(left)
		rb, rberr := fileutil.IsBinary(right)
		var lt, rt string
		le, re := fileutil.UTF8, fileutil.UTF8
		var lerr, rerr error
		if !lb && !rb {
			lt, le, lerr = fileutil.ReadText(left)
			rt, re, rerr = fileutil.ReadText(right)
		}
		s.app.update(func() {
			if gen != s.gen {
				return
			}
			s.loading = false
			s.binary = lb || rb
			if err := firstErr(lberr, rberr, lerr, rerr); err != nil {
				s.err = err.Error()
				return
			}
			lang := editor.LanguageFor(filepath.Base(firstNonEmpty(right, left)))
			old, nw := editor.NewBuffer(lt), editor.NewBuffer(rt)
			old.SetLanguage(lang)
			nw.SetLanguage(lang)
			s.leftEnc, s.rightEnc = le, re
			s.diff = s.newDiff(old, nw)
		})
	}()
	s.lineDetail = nil
}

func (s *textSession) swap() {
	do := func() {
		s.leftPath, s.rightPath = s.rightPath, s.leftPath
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
	if s.rightPath == "" {
		s.app.saveAs("保存右侧文本", s.leftPath, func(p string) {
			s.rightPath = p
			s.write()
		})
		return
	}
	s.write()
}

func (s *textSession) write() {
	var buf bytes.Buffer
	if _, err := s.diff.New.WriteTo(&buf); err != nil {
		s.app.toast("保存失败：" + err.Error())
		return
	}
	data, err := fileutil.Encode(buf.Bytes(), s.rightEnc)
	if err == nil {
		err = fileutil.WriteFile(s.rightPath, data)
	}
	if err != nil {
		s.app.toast("保存失败：" + err.Error())
		return
	}
	s.diff.New.MarkSaved()
	s.app.toast("已保存 " + filepath.Base(s.rightPath))
}

func (s *textSession) View(c *ui.Context) {
	t := c.Theme()
	d := s.diff
	c.OnWindowShortcut(ui.Cmd, ui.KeyS, s.save)
	c.OnWindowShortcut(ui.Cmd, ui.KeyR, s.reload)
	useRules := s.settings.r.Active()
	if useRules {
		s.rules.refresh(d.Old, d.New, s.settings.compiled, s.syntax(), d.ExpandUnchanged)
	}

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Gap(8).Padding(8).AlignItems(ui.Center).Children(func() {
			pathField(c, s.app, &s.leftPath, "左侧文件", false, s.reload)
			iconButton(c, icons.Swap, "交换左右", "交换左右").OnClick(s.swap)
			pathField(c, s.app, &s.rightPath, "右侧文件（可编辑）", false, s.reload)
		})
		toolbar(c, func() {
			layout := int(d.Layout)
			ui.Segmented(c, &layout, "左右并排", "上下合并").Label("布局")
			if layout != int(d.Layout) {
				d.Layout = editor.DiffLayout(layout)
			}
			if !useRules {
				if ui.Select(c, &s.inline, inlineModes).Changed() {
					d.Inline = inlineMode(s.inline)
				}
				ui.Checkbox(c, &d.Wrap, "自动换行")
			}
			s.settings.toolbar(c, func() {})
			ui.Checkbox(c, &d.ExpandUnchanged, "显示全部行")
			ui.Spacer(c)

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
			case s.loading:
				label = "加载中…"
			case !useRules && d.Comparing():
				label = "对比中…"
			case hunks == 0 && useRules:
				label = "按当前规则内容相同"
			case hunks == 0 && (s.leftPath != "" || s.rightPath != ""):
				label = "内容完全相同"
			case i >= 0 && inside:
				label = fmt.Sprintf("第 %d / %d 处", i+1, hunks)
			}
			ui.Text(c, label).TextColor(t.TextMuted)
			if useRules && s.rules.minor > 0 {
				ui.Text(c, fmt.Sprintf("另有 %d 行次要差异（≈）", s.rules.minor)).TextColor(t.Accent).
					Tooltip("这些行按当前规则视为相同，或被规则忽略，不计入差异")
			}
			prev := i
			if inside {
				prev = i - 1
			}
			iconButton(c, icons.ChevronUp, "上一处差异", "上一处差异").Disabled(prev < 0).OnClick(func() { goTo(prev) })
			iconButton(c, icons.ChevronDown, "下一处差异", "下一处差异").Disabled(i+1 >= hunks).OnClick(func() { goTo(i + 1) })
			ui.Text(c, fmt.Sprintf("+%d  −%d", added, deleted)).TextColor(t.TextMuted)
			ui.Text(c, string(s.rightEnc)).TextColor(t.TextMuted).Tooltip("右侧文件的编码，保存时沿用")
			iconButton(c, icons.FileOutput, "导出报告", "按当前规则导出 HTML 对比报告").OnClick(s.exportReport)
			iconButton(c, icons.RefreshCW, "重新加载", "重新加载（Cmd/Ctrl+R）").OnClick(s.reload)
			primaryIconTextButton(c, icons.Save, "保存右侧").Tooltip("Cmd/Ctrl+S").Disabled(!s.Dirty()).OnClick(s.save)
		})
		if s.binary {
			banner(c, "其中有二进制文件，文本对比不适用。", t.Warning, "改用十六进制对比", func() {
				s.app.replace(s, newHexSession(s.app, s.leftPath, s.rightPath))
			})
		}
		if s.err != "" {
			banner(c, s.err, t.Danger, "", nil)
		}
		if useRules {
			banner(c, "按规则对比："+strings.Join(s.settings.r.Summary(), "、")+"。这个视图只读，可以用「用左侧覆盖右侧」改右侧；清除规则后可以直接编辑。",
				t.Accent, "清除规则", func() { _ = s.settings.apply(rules.Rules{}, "", "") })
			s.rules.view(c, d.Layout == editor.DiffSplit).Grow(1).FillWidth()
		} else {
			if s.lineDetail != nil {
				s.lineDetail.view(c, s)
			}
			editor.DiffView(c, d).Grow(1).FillWidth()
		}
	})
}

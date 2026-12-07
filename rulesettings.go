package main

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mycompare/internal/rules"
	"mycompare/internal/store"
)

// ruleSettings is the rules a session compares under, with the text of
// its filters and replacements as the user types them, and the named
// rule sets saved for reuse across sessions. r, filters, replace,
// compiled and err are signals (not plain fields) so that the sessions
// reading them — a text session's diff view, a folder session's content
// comparison — notice the moment apply() changes them, without needing
// their own view to run again.
type ruleSettings struct {
	r        *ui.Signal[rules.Rules]
	filters  *ui.Signal[string] // a regular expression a line
	replace  *ui.Signal[string] // "from => to" a line
	compiled *ui.Signal[*rules.Compiled]
	err      *ui.Signal[string]

	store *store.Store // nil: no saved rule sets, nothing persists

	open *ui.Signal[bool] // the dialog

	// draft is a working copy edited while the dialog is open. It stays
	// a plain field, not a signal: ui.Dialog remounts its content fresh
	// each time it opens, and edit() reseeds draft from r/filters/replace
	// right before opening it, so the dialog's own locally made signals
	// (seeded from draft when its content is built) are all that ever
	// needs to carry a value across one frame to the next while it is
	// open.
	draft        rules.Rules
	draftFilters string
	draftRe      string
}

func newRuleSettings(st *store.Store) *ruleSettings {
	s := &ruleSettings{
		r:       ui.NewSignalFunc(rules.Rules{}, nil),
		filters: ui.NewSignal(""),
		replace: ui.NewSignal(""),
		err:     ui.NewSignal(""),
		open:    ui.NewSignal(false),
		store:   st,
	}
	s.compiled = ui.NewSignalFunc(s.r.Peek().MustCompile(), nil)
	return s
}

// apply compiles rules r with the filters and replacements given as text.
func (s *ruleSettings) apply(r rules.Rules, filters, replace string) error {
	r.LineFilters = rules.ParseFilters(filters)
	reps, err := rules.ParseReplacements(replace)
	if err != nil {
		return err
	}
	r.Replacements = reps
	c, err := r.Compile()
	if err != nil {
		return err
	}
	s.r.Set(r)
	s.filters.Set(filters)
	s.replace.Set(replace)
	s.compiled.Set(c)
	s.err.Set("")
	return nil
}

// quick sets one of the rules shown on the toolbar.
func (s *ruleSettings) quick(set func(r *rules.Rules)) {
	r := s.r.Peek()
	set(&r)
	_ = s.apply(r, s.filters.Peek(), s.replace.Peek())
}

func (s *ruleSettings) edit() {
	s.draft, s.draftFilters, s.draftRe = s.r.Peek(), s.filters.Peek(), s.replace.Peek()
	s.open.Set(true)
}

// toolbar puts the common rules on a toolbar, and a button for the rest.
// changed runs when the rules change.
func (s *ruleSettings) toolbar(changed func()) {
	space := ui.NewSignal(s.r.Peek().IgnoreSpace)
	ui.Checkbox(space, "忽略空白").
		Tooltip("连续的空格、制表符算作一个空格，行首行尾的空白和换行符（CRLF / LF）不算差异").
		OnChange(func() {
			s.quick(func(r *rules.Rules) { r.IgnoreSpace = space.Peek() })
			changed()
		})
	cs := ui.NewSignal(s.r.Peek().IgnoreCase)
	ui.Checkbox(cs, "忽略大小写").OnChange(func() {
		s.quick(func(r *rules.Rules) { r.IgnoreCase = cs.Peek() })
		changed()
	})
	comments := ui.NewSignal(s.r.Peek().IgnoreComments)
	ui.Checkbox(comments, "忽略注释").Tooltip("按文件类型识别 //、/* */、#、-- 等注释").OnChange(func() {
		s.quick(func(r *rules.Rules) { r.IgnoreComments = comments.Peek() })
		changed()
	})
	ui.Dynamic(func() {
		r := s.r.Get()
		more := 0
		if r.IgnoreBlankLines {
			more++
		}
		if r.IgnoreStrings {
			more++
		}
		more += len(r.LineFilters) + len(r.Replacements)
		label := "更多规则…"
		if more > 0 {
			label = "更多规则（" + itoa(more) + "）…"
		}
		iconTextButton(icons.Settings2, label).OnClick(s.edit)
	})
	ui.Show(func() bool { return s.err.Get() != "" }, func() {
		ui.Text(s.err.Get()).Style(style.TextColor(style.Palette.Danger))
	})
	s.dialog(changed)
}

func (s *ruleSettings) dialog(changed func()) {
	ui.Dialog(s.open, func(panel ui.Element) {
		panel.Style(style.Width(560), style.Padding(20))

		ignoreSpace := ui.NewSignal(s.draft.IgnoreSpace)
		ignoreCase := ui.NewSignal(s.draft.IgnoreCase)
		ignoreBlank := ui.NewSignal(s.draft.IgnoreBlankLines)
		ignoreComments := ui.NewSignal(s.draft.IgnoreComments)
		ignoreStrings := ui.NewSignal(s.draft.IgnoreStrings)
		filters := ui.NewSignal(s.draftFilters)
		replace := ui.NewSignal(s.draftRe)
		draftErr := ui.NewSignal("")
		saveAsName := ui.NewSignal("")

		clearAll := func() {
			ignoreSpace.Set(false)
			ignoreCase.Set(false)
			ignoreBlank.Set(false)
			ignoreComments.Set(false)
			ignoreStrings.Set(false)
			filters.Set("")
			replace.Set("")
		}
		loadSet := func(rs store.RuleSet) {
			ignoreSpace.Set(rs.Rules.IgnoreSpace)
			ignoreCase.Set(rs.Rules.IgnoreCase)
			ignoreBlank.Set(rs.Rules.IgnoreBlankLines)
			ignoreComments.Set(rs.Rules.IgnoreComments)
			ignoreStrings.Set(rs.Rules.IgnoreStrings)
			filters.Set(rs.Filters)
			replace.Set(rs.Replace)
		}

		ui.Column().Style(style.Gap(12)).Children(func() {
			ui.Text("对比规则").Style(style.FontSize(18), style.FontWeight(style.Bold))
			ui.Text("规则作用于文本对比，以及文件夹对比的「内容」方式。被规则忽略的行仍然显示，标 ≈，不计入差异。").
				Style(style.TextColor(style.Palette.TextMuted))
			ui.Row().Style(style.Gap(16), style.Wrap(true)).Children(func() {
				ui.Checkbox(ignoreSpace, "忽略空白")
				ui.Checkbox(ignoreCase, "忽略大小写")
				ui.Checkbox(ignoreBlank, "忽略空行")
				ui.Checkbox(ignoreComments, "忽略注释")
				ui.Checkbox(ignoreStrings, "忽略字符串内容")
			})
			ui.Field("行过滤器", func() {
				ui.TextArea(filters).Placeholder("每行一个正则表达式，匹配的行不参与对比\n例如：^\\s*import \n      ^// Code generated").
					Style(style.Font("monospace"), style.Height(84))
			})
			ui.Field("替换", func() {
				ui.TextArea(replace).Placeholder("每行一条「正则 => 替换为」，两边都先替换再对比\n例如：\\d{4}-\\d{2}-\\d{2} => <日期>\n      oldName => newName").
					Style(style.Font("monospace"), style.Height(84))
			})
			ui.Show(func() bool { return draftErr.Get() != "" }, func() {
				ui.Text(draftErr.Get()).Style(style.TextColor(style.Palette.Danger))
			})
			snapshot := func() (rules.Rules, string, string) {
				return rules.Rules{
					IgnoreSpace: ignoreSpace.Peek(), IgnoreCase: ignoreCase.Peek(),
					IgnoreBlankLines: ignoreBlank.Peek(), IgnoreComments: ignoreComments.Peek(),
					IgnoreStrings: ignoreStrings.Peek(),
				}, filters.Peek(), replace.Peek()
			}
			s.ruleSetPicker(saveAsName, loadSet, snapshot)
			ui.Row().Style(style.Gap(8)).Children(func() {
				iconTextButton(icons.Trash, "全部清除").OnClick(clearAll)
				ui.Spacer()
				ui.Button("取消").OnClick(func() { s.open.Set(false) })
				primaryIconTextButton(icons.Check, "应用").OnClick(func() {
					draft := rules.Rules{
						IgnoreSpace: ignoreSpace.Peek(), IgnoreCase: ignoreCase.Peek(),
						IgnoreBlankLines: ignoreBlank.Peek(), IgnoreComments: ignoreComments.Peek(),
						IgnoreStrings: ignoreStrings.Peek(),
					}
					if err := s.apply(draft, filters.Peek(), replace.Peek()); err != nil {
						draftErr.Set(err.Error())
						return
					}
					s.open.Set(false)
					changed()
				})
			})
		})
	})
}

// ruleSetPicker lets the user save the rules being edited under a name,
// and load or delete a rule set saved before, shared across sessions.
// saveAsName is the dialog's own signal for the name field; load calls
// back into the dialog's per-field signals when a saved set is chosen.
func (s *ruleSettings) ruleSetPicker(saveAsName *ui.Signal[string], load func(store.RuleSet), snapshot func() (rules.Rules, string, string)) {
	if s.store == nil {
		return
	}

	ui.Column().Style(style.Gap(8), style.Padding(0, 8)).Children(func() {
		ui.Divider()
		ui.Text("规则组合").Style(style.FontWeight(style.Bold))
		sets := s.store.Data.RuleSets
		if len(sets) == 0 {
			ui.Text("还没有保存的组合").Style(style.TextColor(style.Palette.TextMuted))
		} else {
			for _, rs := range sets {
				rs := rs
				ui.Row().Key(rs.Name).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(rs.Name).Style(style.Grow(1))
					iconButton(icons.Download, "加载", "加载此规则组合").OnClick(func() { load(rs) })
					iconButton(icons.Trash, "删除", "删除此规则组合").OnClick(func() {
						s.store.DeleteRuleSet(rs.Name)
						_ = s.store.Save()
					})
				})
			}
		}
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.TextInput(saveAsName).Placeholder("组合名称").Style(style.Grow(1))
			iconTextButton(icons.Save, "保存当前为组合").Disabled(func() bool { return strings.TrimSpace(saveAsName.Get()) == "" }).OnClick(func() {
				name := strings.TrimSpace(saveAsName.Peek())
				r, f, rep := snapshot()
				s.store.SaveRuleSet(store.RuleSet{Name: name, Rules: r, Filters: f, Replace: rep})
				_ = s.store.Save()
				saveAsName.Set("")
			})
		})
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

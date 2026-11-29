package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"mycompare/internal/rules"
	"mycompare/internal/store"
)

// ruleSettings is the rules a session compares under, with the text of
// its filters and replacements as the user types them, and the named
// rule sets saved for reuse across sessions.
type ruleSettings struct {
	r        rules.Rules
	filters  string // a regular expression a line
	replace  string // "from => to" a line
	compiled *rules.Compiled
	err      string

	store *store.Store // nil: no saved rule sets, nothing persists

	open bool // the dialog

	// The dialog edits copies, applied on OK.
	draft                 rules.Rules
	draftFilters, draftRe string
	draftErr              string
	saveAsName            string
}

func newRuleSettings(st *store.Store) *ruleSettings {
	s := &ruleSettings{store: st}
	s.compiled = s.r.MustCompile()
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
	s.r, s.filters, s.replace, s.compiled, s.err = r, filters, replace, c, ""
	return nil
}

// quick sets one of the rules shown on the toolbar.
func (s *ruleSettings) quick(set func(r *rules.Rules)) {
	r := s.r
	set(&r)
	_ = s.apply(r, s.filters, s.replace)
}

func (s *ruleSettings) edit() {
	s.draft, s.draftFilters, s.draftRe, s.draftErr, s.saveAsName = s.r, s.filters, s.replace, "", ""
	s.open = true
}

// toolbar puts the common rules on a toolbar, and a button for the rest.
// changed runs when the rules change.
func (s *ruleSettings) toolbar(c *ui.Context, changed func()) {
	t := c.Theme()
	space, cs, comments := s.r.IgnoreSpace, s.r.IgnoreCase, s.r.IgnoreComments
	if ui.Checkbox(c, &space, "忽略空白").
		Tooltip("连续的空格、制表符算作一个空格，行首行尾的空白和换行符（CRLF / LF）不算差异").Changed() {
		s.quick(func(r *rules.Rules) { r.IgnoreSpace = space })
		changed()
	}
	if ui.Checkbox(c, &cs, "忽略大小写").Changed() {
		s.quick(func(r *rules.Rules) { r.IgnoreCase = cs })
		changed()
	}
	if ui.Checkbox(c, &comments, "忽略注释").Tooltip("按文件类型识别 //、/* */、#、-- 等注释").Changed() {
		s.quick(func(r *rules.Rules) { r.IgnoreComments = comments })
		changed()
	}
	more := 0
	if s.r.IgnoreBlankLines {
		more++
	}
	if s.r.IgnoreStrings {
		more++
	}
	more += len(s.r.LineFilters) + len(s.r.Replacements)
	label := "更多规则…"
	if more > 0 {
		label = "更多规则（" + itoa(more) + "）…"
	}
	iconTextButton(c, icons.Settings2, label).OnClick(s.edit)
	if s.err != "" {
		ui.Text(c, s.err).TextColor(t.Danger)
	}
	s.dialog(c, changed)
}

func (s *ruleSettings) dialog(c *ui.Context, changed func()) {
	t := c.Theme()
	ui.Modal(c, &s.open, func() {
		ui.Column(c).Width(560).Padding(20).Gap(12).Children(func() {
			ui.Text(c, "对比规则").FontSize(18).Bold()
			ui.Text(c, "规则作用于文本对比，以及文件夹对比的「内容」方式。被规则忽略的行仍然显示，标 ≈，不计入差异。").
				TextColor(t.TextMuted)
			ui.Row(c).Gap(16).Wrap().Children(func() {
				ui.Checkbox(c, &s.draft.IgnoreSpace, "忽略空白")
				ui.Checkbox(c, &s.draft.IgnoreCase, "忽略大小写")
				ui.Checkbox(c, &s.draft.IgnoreBlankLines, "忽略空行")
				ui.Checkbox(c, &s.draft.IgnoreComments, "忽略注释")
				ui.Checkbox(c, &s.draft.IgnoreStrings, "忽略字符串内容")
			})
			ui.Field(c, "行过滤器", func() {
				ui.TextArea(c, &s.draftFilters).Placeholder("每行一个正则表达式，匹配的行不参与对比\n例如：^\\s*import \n      ^// Code generated").
					Font("monospace").Height(84)
			})
			ui.Field(c, "替换", func() {
				ui.TextArea(c, &s.draftRe).Placeholder("每行一条「正则 => 替换为」，两边都先替换再对比\n例如：\\d{4}-\\d{2}-\\d{2} => <日期>\n      oldName => newName").
					Font("monospace").Height(84)
			})
			if s.draftErr != "" {
				ui.Text(c, s.draftErr).TextColor(t.Danger)
			}
			s.ruleSetPicker(c)
			ui.Row(c).Gap(8).Children(func() {
				iconTextButton(c, icons.Trash, "全部清除").OnClick(func() {
					s.draft, s.draftFilters, s.draftRe = rules.Rules{}, "", ""
				})
				ui.Spacer(c)
				ui.Button(c, "取消").OnClick(func() { s.open = false })
				primaryIconTextButton(c, icons.Check, "应用").OnClick(func() {
					if err := s.apply(s.draft, s.draftFilters, s.draftRe); err != nil {
						s.draftErr = err.Error()
						return
					}
					s.open = false
					changed()
				})
			})
		})
	})
}

// ruleSetPicker lets the user save the rules being edited under a name,
// and load or delete a rule set saved before, shared across sessions.
func (s *ruleSettings) ruleSetPicker(c *ui.Context) {
	if s.store == nil {
		return
	}
	t := c.Theme()
	ui.Column(c).Gap(8).Padding(0, 8).Children(func() {
		ui.Divider(c)
		ui.Text(c, "规则组合").Bold()
		sets := s.store.Data.RuleSets
		if len(sets) == 0 {
			ui.Text(c, "还没有保存的组合").TextColor(t.TextMuted)
		} else {
			for _, rs := range sets {
				rs := rs
				ui.Row(c.Key(rs.Name)).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, rs.Name).Grow(1)
					iconButton(c, icons.Download, "加载", "加载此规则组合").OnClick(func() {
						s.draft, s.draftFilters, s.draftRe = rs.Rules, rs.Filters, rs.Replace
					})
					iconButton(c, icons.Trash, "删除", "删除此规则组合").OnClick(func() {
						s.store.DeleteRuleSet(rs.Name)
						_ = s.store.Save()
					})
				})
			}
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &s.saveAsName).Placeholder("组合名称").Grow(1)
			iconTextButton(c, icons.Save, "保存当前为组合").Disabled(strings.TrimSpace(s.saveAsName) == "").OnClick(func() {
				name := strings.TrimSpace(s.saveAsName)
				s.store.SaveRuleSet(store.RuleSet{Name: name, Rules: s.draft, Filters: s.draftFilters, Replace: s.draftRe})
				_ = s.store.Save()
				s.saveAsName = ""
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

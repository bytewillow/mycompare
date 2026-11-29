// Package report writes comparisons as HTML reports that open in any
// browser on their own: styles inline, no scripts, nothing to fetch.
package report

import (
	"fmt"
	"html"
	"io"
	"strings"
	"time"

	"mycompare/internal/dircmp"
	"mycompare/internal/fileutil"
	"mycompare/internal/linediff"
	"mycompare/internal/rules"
)

// TextOptions configure TextReport.
type TextOptions struct {
	LeftName, RightName string
	Rules               rules.Rules
	// Context is how many unchanged lines show around each difference: 3
	// when 0, every line when negative.
	Context int
	// Generated is the time the report shows: now when zero.
	Generated time.Time
}

const style = `
:root{color-scheme:light dark;--bg:#fff;--fg:#1f2328;--mut:#6e7781;--bd:#d0d7de;--sub:#f6f8fa;
--del:#ffebe9;--delw:#ffc1bd;--add:#e6ffec;--addw:#abf2bc;--min:#f3f0ff;--acc:#8250df}
@media (prefers-color-scheme:dark){:root{--bg:#0d1117;--fg:#e6edf3;--mut:#8d96a0;--bd:#30363d;--sub:#161b22;
--del:#3c1618;--delw:#8e1519;--add:#12261e;--addw:#1b6a35;--min:#1f1a33;--acc:#a371f7}}
*{box-sizing:border-box}body{margin:0;padding:24px;background:var(--bg);color:var(--fg);
font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif}
h1{font-size:20px;margin:0 0 4px}.meta{color:var(--mut);font-size:13px;margin:0 0 16px}
.sum{display:flex;gap:18px;flex-wrap:wrap;margin:0 0 16px;font-size:13px}.sum b{font-size:18px;display:block}
.rules{font-size:12px;color:var(--mut);margin:-8px 0 16px}
table{border-collapse:collapse;width:100%}
.diff{font:12.5px/1.5 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;table-layout:fixed;border:1px solid var(--bd)}
.diff td{padding:0 6px;vertical-align:top;white-space:pre-wrap;word-break:break-all}
.diff td.n{width:4em;text-align:right;color:var(--mut);background:var(--sub);user-select:none}
.diff td.m{width:1.4em;text-align:center;color:var(--mut)}
.diff td.mid{border-left:1px solid var(--bd)}
.d{background:var(--del)}.a{background:var(--add)}.mi{background:var(--min)}.e{background:var(--sub)}
.d mark{background:var(--delw);color:inherit}.a mark{background:var(--addw);color:inherit}
tr.h td{background:var(--sub);color:var(--mut);font:12px/2 -apple-system,sans-serif;border-top:1px solid var(--bd)}
tr.s td{color:var(--mut);text-align:center;background:var(--sub);font:12px/1.8 -apple-system,sans-serif}
.files td,.files th{padding:5px 10px;border-bottom:1px solid var(--bd);text-align:left;font-size:13px;white-space:nowrap}
.files th{color:var(--mut);font-weight:500}.files .r{text-align:right;font-variant-numeric:tabular-nums}
.st-diff{color:#cf222e}.st-left{color:#8250df}.st-right{color:#0969da}.st-minor{color:var(--mut)}
@media print{body{padding:0}.diff{font-size:10px}}
`

func head(w io.Writer, title string) {
	fmt.Fprintf(w, "<!DOCTYPE html>\n<html lang=\"zh-CN\"><head><meta charset=\"UTF-8\">"+
		"<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>%s</title><style>%s</style></head><body>\n",
		html.EscapeString(title), style)
}

func when(t time.Time) string {
	if t.IsZero() {
		t = time.Now()
	}
	return t.Format("2006-01-02 15:04:05")
}

func esc(s string) string {
	return html.EscapeString(strings.ReplaceAll(s, "\t", "    "))
}

func segs(ss []linediff.Segment) string {
	var b strings.Builder
	for _, s := range ss {
		if s.Changed {
			b.WriteString("<mark>" + esc(s.Text) + "</mark>")
		} else {
			b.WriteString(esc(s.Text))
		}
	}
	return b.String()
}

// TextReport writes the comparison of two texts side by side.
func TextReport(w io.Writer, left, right string, o TextOptions) error {
	c, err := o.Rules.Compile()
	if err != nil {
		return err
	}
	syn := rules.SyntaxFor(firstNonEmpty(o.RightName, o.LeftName))
	res := c.CompareText(left, right, syn)
	ctx := o.Context
	if ctx == 0 {
		ctx = 3
	}

	head(w, "对比报告："+o.LeftName+" ↔ "+o.RightName)
	fmt.Fprintf(w, "<h1>文本对比报告</h1><p class=\"meta\">左侧 %s<br>右侧 %s<br>生成于 %s · MyCompare</p>\n",
		esc(o.LeftName), esc(o.RightName), when(o.Generated))
	fmt.Fprintf(w, "<div class=\"sum\"><span><b>%d</b>处差异</span><span><b>+%d</b>新增行</span><span><b>−%d</b>删除行</span>",
		len(res.Hunks), res.Added, res.Deleted)
	if o.Rules.Active() {
		fmt.Fprintf(w, "<span><b>%d</b>行次要差异</span>", res.Minor)
	}
	fmt.Fprint(w, "</div>\n")
	if s := o.Rules.Summary(); len(s) > 0 {
		fmt.Fprintf(w, "<p class=\"rules\">对比规则：%s</p>\n", esc(strings.Join(s, "；")))
	}
	if len(res.Hunks) == 0 {
		fmt.Fprint(w, "<p>两边内容相同。</p>\n</body></html>\n")
		return nil
	}

	// Which rows show: those of differences, and ctx rows around them.
	show := make([]bool, len(res.Rows))
	for i, r := range res.Rows {
		if r.Hunk >= 0 || ctx < 0 {
			for k := max(0, i-max(ctx, 0)); k <= min(len(res.Rows)-1, i+max(ctx, 0)); k++ {
				show[k] = true
			}
		}
	}
	fmt.Fprint(w, "<table class=\"diff\"><colgroup><col style=\"width:4em\"><col style=\"width:1.4em\"><col>"+
		"<col style=\"width:4em\"><col style=\"width:1.4em\"><col></colgroup>\n")
	hidden := 0
	flush := func() {
		if hidden > 0 {
			fmt.Fprintf(w, "<tr class=\"s\"><td colspan=\"6\">⋯ %d 行未改动</td></tr>\n", hidden)
			hidden = 0
		}
	}
	line := func(lines []string, i int) string {
		if i < 0 {
			return ""
		}
		return linediff.TrimEOL(lines[i])
	}
	num := func(i int) string {
		if i < 0 {
			return ""
		}
		return fmt.Sprint(i + 1)
	}
	for i, r := range res.Rows {
		if !show[i] {
			hidden++
			continue
		}
		flush()
		if r.First {
			fmt.Fprintf(w, "<tr class=\"h\"><td colspan=\"6\">差异 %d / %d · 左侧第 %d 行，右侧第 %d 行</td></tr>\n",
				r.Hunk+1, len(res.Hunks), res.Hunks[r.Hunk].A0+1, res.Hunks[r.Hunk].B0+1)
		}
		l, rt := line(res.A, r.L), line(res.B, r.R)
		lh, rh := esc(l), esc(rt)
		lc, rc, mark := "", "", ""
		switch r.Kind {
		case rules.Minor:
			lc, rc, mark = "mi", "mi", "≈"
		case rules.Changed:
			ls, rs := linediff.Words(l, rt, o.Rules.WordOptions())
			lh, rh, lc, rc = segs(ls), segs(rs), "d", "a"
		case rules.Deleted:
			lc, rc = "d", "e"
		case rules.Added:
			lc, rc = "e", "a"
		}
		fmt.Fprintf(w, "<tr><td class=\"n\">%s</td><td class=\"m %s\">%s</td><td class=\"%s\">%s</td>"+
			"<td class=\"n mid\">%s</td><td class=\"m %s\">%s</td><td class=\"%s\">%s</td></tr>\n",
			num(r.L), lc, mark, lc, lh, num(r.R), rc, mark, rc, rh)
	}
	flush()
	fmt.Fprint(w, "</table>\n</body></html>\n")
	return nil
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// FolderOptions configure FolderReport.
type FolderOptions struct {
	// All lists every file; otherwise only those that differ, as BC's
	// "differences" report.
	All       bool
	Generated time.Time
}

func statusClass(s dircmp.Status) string {
	switch s {
	case dircmp.Different, dircmp.TypeMismatch, dircmp.Error:
		return "st-diff"
	case dircmp.LeftOnly:
		return "st-left"
	case dircmp.RightOnly:
		return "st-right"
	case dircmp.Minor:
		return "st-minor"
	}
	return ""
}

var modeNames = map[dircmp.Mode]string{dircmp.Quick: "快速（大小 + 修改时间）", dircmp.SizeOnly: "仅比较大小", dircmp.Content: "内容"}

// FolderReport writes the files of a folder comparison, in a table.
func FolderReport(w io.Writer, res *dircmp.Result, o FolderOptions) error {
	head(w, "文件夹对比报告")
	st := res.Stats
	fmt.Fprintf(w, "<h1>文件夹对比报告</h1><p class=\"meta\">左侧 %s<br>右侧 %s<br>对比方式：%s · 生成于 %s · MyCompare</p>\n",
		esc(res.LeftRoot), esc(res.RightRoot), modeNames[res.Options.Mode], when(o.Generated))
	fmt.Fprintf(w, "<div class=\"sum\"><span><b>%d</b>个文件</span><span><b>%d</b>相同</span>", st.Files, st.Same)
	if st.Minor > 0 {
		fmt.Fprintf(w, "<span><b>%d</b>次要差异</span>", st.Minor)
	}
	fmt.Fprintf(w, "<span class=\"st-diff\"><b>%d</b>不同</span><span class=\"st-left\"><b>%d</b>仅左侧</span><span class=\"st-right\"><b>%d</b>仅右侧</span>",
		st.Different, st.LeftOnly, st.RightOnly)
	if st.Errors > 0 {
		fmt.Fprintf(w, "<span class=\"st-diff\"><b>%d</b>错误</span>", st.Errors)
	}
	fmt.Fprint(w, "</div>\n")
	if res.Options.Rules != nil {
		if s := res.Options.Rules.Summary(); len(s) > 0 {
			fmt.Fprintf(w, "<p class=\"rules\">文本文件的对比规则：%s</p>\n", esc(strings.Join(s, "；")))
		}
	}
	fmt.Fprint(w, "<table class=\"files\"><tr><th>文件</th><th>状态</th><th class=\"r\">左侧大小</th><th>左侧修改时间</th><th class=\"r\">右侧大小</th><th>右侧修改时间</th></tr>\n")
	rows := 0
	var walk func(rel string)
	walk = func(rel string) {
		for _, cr := range res.Nodes[rel].Children {
			n := res.Nodes[cr]
			if n.IsDir {
				walk(cr)
				// A folder one side lacks shows too, as its files do.
				if n.Status != dircmp.LeftOnly && n.Status != dircmp.RightOnly {
					continue
				}
				if len(n.Children) > 0 {
					continue
				}
			}
			if !o.All && !n.Status.Differs() {
				continue
			}
			rows++
			size := func(e *dircmp.Entry) string {
				if e == nil || n.IsDir {
					return ""
				}
				return fileutil.HumanSize(e.Size)
			}
			tm := func(e *dircmp.Entry) string {
				if e == nil {
					return ""
				}
				return fileutil.ShortTime(e.ModTime)
			}
			name := cr
			if n.IsDir {
				name += "/"
			}
			status := n.Status.String()
			if n.Status == dircmp.Different && n.Newer < 0 {
				status = "左侧较新"
			} else if n.Status == dircmp.Different && n.Newer > 0 {
				status = "右侧较新"
			}
			fmt.Fprintf(w, "<tr class=\"%s\"><td>%s</td><td>%s</td><td class=\"r\">%s</td><td>%s</td><td class=\"r\">%s</td><td>%s</td></tr>\n",
				statusClass(n.Status), esc(name), status, size(n.Left), tm(n.Left), size(n.Right), tm(n.Right))
		}
	}
	walk("")
	if rows == 0 {
		fmt.Fprint(w, "<tr><td colspan=\"6\">没有不同的文件。</td></tr>\n")
	}
	fmt.Fprint(w, "</table>\n</body></html>\n")
	return nil
}

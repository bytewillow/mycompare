package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mycompare/internal/fileutil"
	"mycompare/internal/merge3"
	"mycompare/internal/store"
)

// mergeSession merges two files that changed a common ancestor, showing
// each side's changes above and the editable result below.
type mergeSession struct {
	app                                    *App
	leftPath, rightPath, basePath, outPath string
	enc                                     fileutil.Encoding
	leftDiff, rightDiff                    *editor.DiffState
	out                                     *editor.State
	result                                  merge3.Result
	blocks                                  []merge3.Block
	seenBuf                                 *editor.Buffer
	seenVersion                             uint64
	topHeight, topSplit                     float32
	loading                                 bool
	err                                     string
	gen                                     int
}

func newMergeSession(a *App, left, right, base, out string) *mergeSession {
	s := &mergeSession{
		app: a, leftPath: left, rightPath: right, basePath: base, outPath: out,
		enc: fileutil.UTF8, topHeight: 300, topSplit: 50,
		out:       &editor.State{Buffer: editor.NewBuffer("")},
		leftDiff:  &editor.DiffState{Layout: editor.DiffUnified},
		rightDiff: &editor.DiffState{Layout: editor.DiffUnified},
	}
	if left != "" || right != "" {
		s.reload()
	}
	return s
}

// newMergeSessionFromState reopens a merge session as restoreSession saved it.
func newMergeSessionFromState(a *App, t store.TabState) *mergeSession {
	return newMergeSession(a, t.Left, t.Right, t.Base, t.Out)
}

func (s *mergeSession) State() store.TabState {
	return store.TabState{Kind: "merge", Left: absPath(s.leftPath), Right: absPath(s.rightPath), Base: absPath(s.basePath), Out: absPath(s.outPath)}
}

func (s *mergeSession) Title() string {
	return "合并 " + shortPair(s.leftPath, s.rightPath)
}
func (s *mergeSession) Dirty() bool { return s.out.Buffer.Modified() }
func (s *mergeSession) Close()      { s.gen++ }

// reload reads the three files and merges them afresh.
func (s *mergeSession) reload() {
	s.gen++
	gen := s.gen
	l, r, b := s.leftPath, s.rightPath, s.basePath
	s.loading, s.err = true, ""
	go func() {
		lt, le, lerr := fileutil.ReadText(l)
		rt, _, rerr := fileutil.ReadText(r)
		bt, _, berr := fileutil.ReadText(b)
		res := merge3.Merge(bt, lt, rt)
		s.app.update(func() {
			if gen != s.gen {
				return
			}
			s.loading = false
			if err := firstErr(lerr, rerr, berr); err != nil {
				s.err = err.Error()
				return
			}
			lang := editor.LanguageFor(filepath.Base(firstNonEmpty(s.outPath, l, r, b)))
			mk := func(text string) *editor.Buffer {
				buf := editor.NewBuffer(text)
				buf.SetLanguage(lang)
				return buf
			}
			base := mk(bt)
			s.leftDiff = &editor.DiffState{Old: base, New: mk(lt), Layout: editor.DiffUnified, KeepScrollbars: true}
			s.rightDiff = &editor.DiffState{Old: base, New: mk(rt), Layout: editor.DiffUnified, KeepScrollbars: true}
			s.result, s.enc = res, le
			s.out = &editor.State{Buffer: mk(res.Text()), KeepScrollbars: true}
			s.seenBuf = nil
		})
	}()
}

func (s *mergeSession) remerge() {
	if s.Dirty() {
		s.app.confirm("重新合并", "合并结果中的手动修改会被丢弃。", "重新合并", s.reload)
		return
	}
	s.reload()
}

// refreshBlocks finds the conflict blocks left in the result after each
// edit, and tints their lines.
func (s *mergeSession) refreshBlocks(t *ui.Theme) {
	b := s.out.Buffer
	if b == s.seenBuf && b.Version() == s.seenVersion {
		return
	}
	s.seenBuf, s.seenVersion = b, b.Version()
	s.blocks = merge3.Blocks(b.String())
	bgs := make([]editor.LineBackground, 0, len(s.blocks))
	for _, bl := range s.blocks {
		bgs = append(bgs, editor.LineBackground{First: bl.Start, Last: bl.End - 1, Color: t.Danger.Alpha(0.14)})
	}
	s.out.LineBackgrounds = bgs
}

func (s *mergeSession) resolve(i int, ch merge3.Choice) {
	if text, ok := merge3.Resolve(s.out.Buffer.String(), i, ch); ok {
		s.out.Buffer.Set(text)
	}
}

func (s *mergeSession) resolveAll(ch merge3.Choice) {
	text := s.out.Buffer.String()
	for len(merge3.Blocks(text)) > 0 {
		next, ok := merge3.Resolve(text, 0, ch)
		if !ok {
			break
		}
		text = next
	}
	s.out.Buffer.Set(text)
}

func (s *mergeSession) save() {
	if n := len(s.blocks); n > 0 {
		s.app.confirm("还有冲突", fmt.Sprintf("还有 %d 处冲突没有解决，冲突标记会一起写入文件。仍要保存吗？", n), "仍然保存", s.saveNow)
		return
	}
	s.saveNow()
}

func (s *mergeSession) saveNow() {
	if s.outPath == "" {
		s.app.saveAs("保存合并结果", s.leftPath, func(p string) {
			s.outPath = p
			s.write()
		})
		return
	}
	s.write()
}

func (s *mergeSession) write() {
	var buf bytes.Buffer
	if _, err := s.out.Buffer.WriteTo(&buf); err != nil {
		s.app.toast("保存失败：" + err.Error())
		return
	}
	data, err := fileutil.Encode(buf.Bytes(), s.enc)
	if err == nil {
		err = fileutil.WriteFile(s.outPath, data)
	}
	if err != nil {
		s.app.toast("保存失败：" + err.Error())
		return
	}
	s.out.Buffer.MarkSaved()
	s.app.toast("已保存 " + filepath.Base(s.outPath))
}

func (s *mergeSession) View(c *ui.Context) {
	t := c.Theme()
	s.refreshBlocks(t)
	c.OnWindowShortcut(ui.Cmd, ui.KeyS, s.save)
	c.OnWindowShortcut(ui.Cmd, ui.KeyR, s.remerge)

	ui.Column(c).Fill().Children(func() {
		ui.Column(c).Gap(6).Padding(8).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				pathField(c, s.app, &s.leftPath, "左侧（我的版本）", false, s.reload)
				pathField(c, s.app, &s.basePath, "基准（共同祖先）", false, s.reload)
				pathField(c, s.app, &s.rightPath, "右侧（对方版本）", false, s.reload)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				pathField(c, s.app, &s.outPath, "输出文件（留空则保存时选择）", false, func() {})
				switch {
				case s.loading:
					ui.Spinner(c)
				case s.leftPath != "" || s.rightPath != "":
					ui.Text(c, fmt.Sprintf("自动合并 %d 处 · 冲突 %d 处", s.result.AutoMerged, s.result.Conflicts)).TextColor(t.TextMuted)
				}
				iconButton(c, icons.RefreshCW, "重新合并", "按三个输入文件重新自动合并（Cmd/Ctrl+R）").OnClick(s.remerge)
				primaryIconTextButton(c, icons.Save, "保存结果").Tooltip("Cmd/Ctrl+S").OnClick(s.save)
			})
		})
		if s.basePath == "" && (s.leftPath != "" || s.rightPath != "") {
			banner(c, "没有选择基准文件：两边所有不同之处都会作为冲突。", t.Warning, "", nil)
		}
		if s.err != "" {
			banner(c, s.err, t.Danger, "", nil)
		}
		ui.SplitVertical(c, &s.topHeight, func() {
			ui.SplitPercent(c, &s.topSplit, func() {
				diffPane(c, "基准 → 左侧", s.leftDiff)
			}, func() {
				diffPane(c, "基准 → 右侧", s.rightDiff)
			}).Fill()
		}, func() {
			ui.Row(c).Fill().Children(func() {
				ui.Column(c).Grow(1).FillHeight().Children(func() {
					ui.Text(c, "合并结果（可直接编辑，Cmd/Ctrl+F 查找）").Bold().Padding(6, 8)
					editor.View(c, s.out).Grow(1)
				})
				s.conflictPanel(c)
			})
		}).Grow(1)
	})
}

func diffPane(c *ui.Context, title string, d *editor.DiffState) {
	t := c.Theme()
	ui.Column(c).Fill().Children(func() {
		added, deleted := d.Stats()
		ui.Row(c).Gap(8).Padding(6, 8).Children(func() {
			ui.Text(c, title).Bold()
			ui.Text(c, fmt.Sprintf("+%d  −%d", added, deleted)).TextColor(t.TextMuted)
		})
		editor.DiffView(c, d).Grow(1)
	})
}

func (s *mergeSession) conflictPanel(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(330).FillHeight().BorderWidth(0, 0, 0, 1).BorderColor(t.Border).Children(func() {
		ui.Column(c).Gap(6).Padding(10).Children(func() {
			n := len(s.blocks)
			if n == 0 {
				ui.Text(c, "没有未解决的冲突").Bold().TextColor(t.Success)
				return
			}
			ui.Text(c, fmt.Sprintf("未解决冲突 %d 处", n)).Bold().TextColor(t.Danger)
			ui.Row(c).Gap(4).Wrap().Children(func() {
				iconTextButton(c, icons.ArrowLeft, "全部用左侧").OnClick(func() { s.resolveAll(merge3.TakeLeft) })
				iconTextButton(c, icons.ArrowRight, "全部用右侧").OnClick(func() { s.resolveAll(merge3.TakeRight) })
			})
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(10).Padding(10).Children(func() {
				for i, b := range s.blocks {
					ui.Column(c.Key(i)).Gap(6).Padding(10).Radius(8).
						Border(1, t.Border).Background(t.Surface).Children(func() {
						ui.Text(c, fmt.Sprintf("冲突 %d · 第 %d 行", i+1, b.Start+1)).Bold()
						excerpt(c, "左侧", b.Left)
						excerpt(c, "右侧", b.Right)
						ui.Row(c).Gap(4).Wrap().Children(func() {
							iconButton(c, icons.ArrowLeft, "用左侧", "用左侧").OnClick(func() { s.resolve(i, merge3.TakeLeft) })
							iconButton(c, icons.ArrowRight, "用右侧", "用右侧").OnClick(func() { s.resolve(i, merge3.TakeRight) })
							iconButton(c, icons.Combine, "左+右", "左+右：先左后右").OnClick(func() { s.resolve(i, merge3.LeftThenRight) })
							iconButton(c, icons.Combine, "右+左", "右+左：先右后左").OnClick(func() { s.resolve(i, merge3.RightThenLeft) })
							if b.HasBase {
								iconButton(c, icons.History, "用基准", "用基准").OnClick(func() { s.resolve(i, merge3.TakeBase) })
							}
						})
					})
				}
			})
		})
	})
}

func excerpt(c *ui.Context, label string, lines []string) {
	t := c.Theme()
	text := "（空）"
	if len(lines) > 0 {
		shown := lines
		if len(shown) > 4 {
			shown = shown[:4]
		}
		text = strings.TrimRight(strings.Join(shown, ""), "\n")
		if len(lines) > 4 {
			text += fmt.Sprintf("\n… 共 %d 行", len(lines))
		}
	}
	ui.Column(c).Gap(2).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, text).Font("monospace").FontSize(12).Padding(6).Radius(4).Background(t.Background)
	})
}

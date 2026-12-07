package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mycompare/internal/fileutil"
	"mycompare/internal/merge3"
	"mycompare/internal/store"
)

// mergeSession merges two files that changed a common ancestor, showing
// each side's changes above and the editable result below.
//
// leftDiff, rightDiff and out hold *editor.DiffState/*editor.State
// themselves: reload() builds fresh ones and assigns them directly
// (plain fields, not signals) because the panes showing them only need
// to remount once per successful reload, which loadGen (bumped there)
// already drives — see View(). Editing out's buffer afterward goes
// through editor's own retained machinery (Refresh()), not through a
// signal: see refreshBlocks.
type mergeSession struct {
	app                                    *App
	leftPath, rightPath, basePath, outPath *ui.Signal[string]
	enc                                    fileutil.Encoding
	leftDiff, rightDiff                    *editor.DiffState
	out                                    *editor.State
	result                                 merge3.Result
	blocks                                 []merge3.Block
	blocksGen                              *ui.Signal[int] // bumped when blocks is recomputed
	seenVersion                            uint64
	topHeight, topSplit                    *ui.Signal[float32]
	loading                                *ui.Signal[bool]
	err                                    *ui.Signal[string]
	loadGen                                *ui.Signal[int] // bumped on each successful reload: remounts the diff/editor panes
	gen                                    int
}

func newMergeSession(a *App, left, right, base, out string) *mergeSession {
	s := &mergeSession{
		app: a, leftPath: ui.NewSignal(left), rightPath: ui.NewSignal(right),
		basePath: ui.NewSignal(base), outPath: ui.NewSignal(out),
		enc: fileutil.UTF8, topHeight: ui.NewSignal[float32](300), topSplit: ui.NewSignal[float32](50),
		out:         &editor.State{Buffer: editor.NewBuffer("")},
		leftDiff:    &editor.DiffState{Layout: editor.DiffUnified},
		rightDiff:   &editor.DiffState{Layout: editor.DiffUnified},
		seenVersion: ^uint64(0),
		blocksGen:   ui.NewSignal(0),
		loading:     ui.NewSignal(false),
		err:         ui.NewSignal(""),
		loadGen:     ui.NewSignal(0),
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
	return store.TabState{
		Kind: "merge", Left: absPath(s.leftPath.Peek()), Right: absPath(s.rightPath.Peek()),
		Base: absPath(s.basePath.Peek()), Out: absPath(s.outPath.Peek()),
	}
}

func (s *mergeSession) Title() string {
	return "合并 " + shortPair(s.leftPath.Peek(), s.rightPath.Peek())
}
func (s *mergeSession) Dirty() bool { return s.out.Buffer.Modified() }
func (s *mergeSession) Close()      { s.gen++ }

// reload reads the three files and merges them afresh.
func (s *mergeSession) reload() {
	s.gen++
	gen := s.gen
	l, r, b := s.leftPath.Peek(), s.rightPath.Peek(), s.basePath.Peek()
	outPath := s.outPath.Peek()
	s.loading.Set(true)
	s.err.Set("")
	go func() {
		lt, le, lerr := fileutil.ReadText(l)
		rt, _, rerr := fileutil.ReadText(r)
		bt, _, berr := fileutil.ReadText(b)
		res := merge3.Merge(bt, lt, rt)
		s.app.update(func() {
			if gen != s.gen {
				return
			}
			s.loading.Set(false)
			if err := firstErr(lerr, rerr, berr); err != nil {
				s.err.Set(err.Error())
				return
			}
			lang := editor.LanguageFor(filepath.Base(firstNonEmpty(outPath, l, r, b)))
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
			// seenVersion must not equal the fresh buffer's own initial
			// Version() (editor.NewBuffer starts it at 0, same as the
			// zero value this field would otherwise have): refreshBlocks
			// compares the two to decide whether to recompute, and a
			// false "unchanged" match on the very first call after a
			// reload left the conflict panel reporting zero conflicts
			// while the merge result still had marker lines in it, a
			// real bug this sentinel (no real Version() can equal it)
			// closes.
			s.seenVersion = ^uint64(0)
			s.blocks = nil
			s.loadGen.Update(func(n int) int { return n + 1 })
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
// edit, and tints their lines. Called from the per-mount ui.Watch set
// up in View() that polls s.out.Buffer.Version() (editor.Buffer has no
// change signal of its own to bind to): it mutates st fields directly
// and calls Refresh(), as editor's retained state wants, rather than
// letting a remount of the editor itself pick them up. It must run as
// a Watch's apply, not inside a ui.Effect: it writes blocksGen, and
// MyGo's dev build panics the moment an Effect writes a signal ("should
// only read ... write it in an event handler or a Watch's apply"),
// caught by a real run under Xvfb, not by the compiler.
func (s *mergeSession) refreshBlocks(t *ui.Theme) {
	b := s.out.Buffer
	if b.Version() == s.seenVersion {
		return
	}
	s.seenVersion = b.Version()
	s.blocks = merge3.Blocks(b.String())
	bgs := make([]editor.LineBackground, 0, len(s.blocks))
	for _, bl := range s.blocks {
		bgs = append(bgs, editor.LineBackground{First: bl.Start, Last: bl.End - 1, Color: t.Danger.Alpha(0.14)})
	}
	s.out.LineBackgrounds = bgs
	s.out.Refresh()
	s.blocksGen.Update(func(n int) int { return n + 1 })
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
	if s.outPath.Peek() == "" {
		s.app.saveAs("保存合并结果", s.leftPath.Peek(), func(p string) {
			s.outPath.Set(p)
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
	outPath := s.outPath.Peek()
	if err == nil {
		err = fileutil.WriteFile(outPath, data)
	}
	if err != nil {
		s.app.toast("保存失败：" + err.Error())
		return
	}
	s.out.Buffer.MarkSaved()
	s.app.toast("已保存 " + filepath.Base(outPath))
}

func (s *mergeSession) View() {
	ui.Shortcut(ui.Cmd, ui.KeyS, s.save)
	ui.Shortcut(ui.Cmd, ui.KeyR, s.remerge)

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Column().Style(style.Gap(6), style.Padding(8)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				pathField(s.app, s.leftPath, "左侧（我的版本）", false, s.reload)
				pathField(s.app, s.basePath, "基准（共同祖先）", false, s.reload)
				pathField(s.app, s.rightPath, "右侧（对方版本）", false, s.reload)
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				pathField(s.app, s.outPath, "输出文件（留空则保存时选择）", false, func() {})
				ui.Dynamic(func() {
					switch {
					case s.loading.Get():
						ui.Spinner()
					case s.leftPath.Get() != "" || s.rightPath.Get() != "":
						s.loadGen.Get()
						ui.Textf("自动合并 %d 处 · 冲突 %d 处", s.result.AutoMerged, s.result.Conflicts).Style(style.TextColor(style.Palette.TextMuted))
					}
				})
				iconButton(icons.RefreshCW, "重新合并", "按三个输入文件重新自动合并（Cmd/Ctrl+R）").OnClick(s.remerge)
				primaryIconTextButton(icons.Save, "保存结果").Tooltip("Cmd/Ctrl+S").OnClick(s.save)
			})
		})
		ui.Show(func() bool { return s.basePath.Get() == "" && (s.leftPath.Get() != "" || s.rightPath.Get() != "") }, func() {
			banner("没有选择基准文件：两边所有不同之处都会作为冲突。", style.Palette.Warning, "", nil)
		})
		ui.Show(func() bool { return s.err.Get() != "" }, func() {
			banner(s.err.Get(), style.Palette.Danger, "", nil)
		})
		ui.Dynamic(func() {
			s.loadGen.Get()
			leftDiff, rightDiff, out := s.leftDiff, s.rightDiff, s.out

			t := ui.Current().Theme()
			bufVersion := ui.NewSignal(out.Buffer.Version())
			ui.OnFrame(func(f ui.Frame) bool {
				v := out.Buffer.Version()
				if v != bufVersion.Peek() {
					bufVersion.Set(v)
				}
				return true
			})
			ui.Watch(bufVersion.Get, func(v, prev uint64) {
				s.refreshBlocks(t)
			})

			ui.SplitVertical(s.topHeight, func() {
				ui.SplitPercent(s.topSplit, func() {
					diffPane("基准 → 左侧", leftDiff)
				}, func() {
					diffPane("基准 → 右侧", rightDiff)
				}).Style(style.Width(style.Fill), style.Height(style.Fill))
			}, func() {
				ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					ui.Column().Style(style.Grow(1), style.Height(style.Fill)).Children(func() {
						ui.Text("合并结果（可直接编辑，Cmd/Ctrl+F 查找）").Style(style.FontWeight(style.Bold), style.Padding(6, 8))
						editor.View(out).Style(style.Grow(1))
					})
					s.conflictPanel()
				})
			}).Style(style.Grow(1))
		})
	})
}

func diffPane(title string, d *editor.DiffState) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		added, deleted := d.Stats()
		ui.Row().Style(style.Gap(8), style.Padding(6, 8)).Children(func() {
			ui.Text(title).Style(style.FontWeight(style.Bold))
			ui.Textf("+%d  −%d", added, deleted).Style(style.TextColor(style.Palette.TextMuted))
		})
		editor.DiffView(d).Style(style.Grow(1))
	})
}

func (s *mergeSession) conflictPanel() {
	ui.Column().Style(style.Width(330), style.Height(style.Fill), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 0, 1)).Children(func() {
		ui.Dynamic(func() {
			s.blocksGen.Get()
			n := len(s.blocks)
			ui.Column().Style(style.Gap(6), style.Padding(10)).Children(func() {
				if n == 0 {
					ui.Text("没有未解决的冲突").Style(style.FontWeight(style.Bold), style.TextColor(style.Palette.Success))
					return
				}
				ui.Textf("未解决冲突 %d 处", n).Style(style.FontWeight(style.Bold), style.TextColor(style.Palette.Danger))
				ui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
					iconTextButton(icons.ArrowLeft, "全部用左侧").OnClick(func() { s.resolveAll(merge3.TakeLeft) })
					iconTextButton(icons.ArrowRight, "全部用右侧").OnClick(func() { s.resolveAll(merge3.TakeRight) })
				})
			})
			ui.ScrollView().Style(style.Grow(1)).Children(func() {
				ui.Column().Style(style.Gap(10), style.Padding(10)).Children(func() {
					for i, b := range s.blocks {
						i, b := i, b
						ui.Column().Key(i).Style(style.Gap(6), style.Padding(10), style.Radius(8), style.BorderWidth(1),
							style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).Children(func() {
							ui.Textf("冲突 %d · 第 %d 行", i+1, b.Start+1).Style(style.FontWeight(style.Bold))
							excerpt("左侧", b.Left)
							excerpt("右侧", b.Right)
							ui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
								iconButton(icons.ArrowLeft, "用左侧", "用左侧").OnClick(func() { s.resolve(i, merge3.TakeLeft) })
								iconButton(icons.ArrowRight, "用右侧", "用右侧").OnClick(func() { s.resolve(i, merge3.TakeRight) })
								iconButton(icons.Combine, "左+右", "左+右：先左后右").OnClick(func() { s.resolve(i, merge3.LeftThenRight) })
								iconButton(icons.Combine, "右+左", "右+左：先右后左").OnClick(func() { s.resolve(i, merge3.RightThenLeft) })
								if b.HasBase {
									iconButton(icons.History, "用基准", "用基准").OnClick(func() { s.resolve(i, merge3.TakeBase) })
								}
							})
						})
					}
				})
			})
		})
	})
}

func excerpt(label string, lines []string) {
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
	ui.Column().Style(style.Gap(2)).Children(func() {
		ui.Text(label).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		ui.Text(text).Style(style.Font("monospace"), style.FontSize(12), style.Padding(6), style.Radius(4), style.Background(style.Palette.Background))
	})
}

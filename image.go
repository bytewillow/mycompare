package main

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mycompare/internal/fileutil"
	"mycompare/internal/store"
)

// imageExts are the formats ui.DecodeBitmap understands.
var imageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true,
}

func isImagePath(p string) bool {
	return imageExts[strings.ToLower(filepath.Ext(p))]
}

// imageSession compares two image files side by side. Read-only: there is
// no notion of editing a picture here, only looking at the two of them
// and a basic sense of how they differ.
type imageSession struct {
	app                 *App
	leftPath, rightPath *ui.Signal[string]

	leftImg, rightImg   *ui.Bitmap
	leftW, leftH        int
	rightW, rightH      int
	leftSize, rightSize int64
	err                 *ui.Signal[string]
	loading             *ui.Signal[bool]
	loadGen             *ui.Signal[int]
	gen                 int

	diffMode     *ui.Signal[bool] // show a pixel-difference image instead of side by side
	diffImg      *ui.Bitmap
	diffPercent  float64
	sizeMismatch bool // dimensions differ: no pixel diff is computed
}

func newImageSession(a *App, left, right string) *imageSession {
	s := &imageSession{
		app: a, leftPath: ui.NewSignal(left), rightPath: ui.NewSignal(right),
		err: ui.NewSignal(""), loading: ui.NewSignal(false), loadGen: ui.NewSignal(0),
		diffMode: ui.NewSignal(false),
	}
	if left != "" || right != "" {
		s.reload()
	}
	return s
}

func newImageSessionFromState(a *App, t store.TabState) *imageSession {
	return newImageSession(a, t.Left, t.Right)
}

func (s *imageSession) State() store.TabState {
	return store.TabState{Kind: "image", Left: absPath(s.leftPath.Peek()), Right: absPath(s.rightPath.Peek())}
}

func (s *imageSession) Title() string {
	return "图片 " + shortPair(s.leftPath.Peek(), s.rightPath.Peek())
}
func (s *imageSession) Dirty() bool { return false }
func (s *imageSession) Close()      { s.gen++ }

func (s *imageSession) reload() {
	s.gen++
	gen := s.gen
	s.loading.Set(true)
	s.err.Set("")
	left, right := s.leftPath.Peek(), s.rightPath.Peek()
	go func() {
		lb, lw, lh, lsz, lerr := decodeImageFile(left)
		rb, rw, rh, rsz, rerr := decodeImageFile(right)
		s.app.update(func() {
			if gen != s.gen {
				return
			}
			s.loading.Set(false)
			if err := firstErr(lerr, rerr); err != nil {
				s.err.Set(err.Error())
				return
			}
			s.leftImg, s.leftW, s.leftH, s.leftSize = lb, lw, lh, lsz
			s.rightImg, s.rightW, s.rightH, s.rightSize = rb, rw, rh, rsz
			s.sizeMismatch = lw != rw || lh != rh
			s.computeDiff()
			s.loadGen.Update(func(n int) int { return n + 1 })
		})
	}()
}

func decodeImageFile(path string) (bmp *ui.Bitmap, w, h int, size int64, err error) {
	if path == "" {
		return nil, 0, 0, 0, nil
	}
	data, sz, rerr := fileutil.ReadBytes(path)
	if rerr != nil {
		return nil, 0, 0, 0, rerr
	}
	b, derr := ui.DecodeBitmap(data)
	if derr != nil {
		return nil, 0, 0, 0, derr
	}
	iw, ih := ui.ImageSize(b)
	return b, int(iw), int(ih), sz, nil
}

// computeDiff builds a pixel-difference preview: red where pixels differ,
// transparent where they match. Only runs when both images are the same
// size — a resize-aware diff is out of scope.
func (s *imageSession) computeDiff() {
	s.diffImg, s.diffPercent = nil, 0
	if s.sizeMismatch || s.leftImg == nil || s.rightImg == nil {
		return
	}
	img, pct, err := fileutil.PixelDiff(s.leftPath.Peek(), s.rightPath.Peek())
	if err != nil {
		return
	}
	s.diffImg = ui.NewBitmap(img)
	s.diffPercent = pct
}

func (s *imageSession) swap() {
	l, r := s.leftPath.Peek(), s.rightPath.Peek()
	s.leftPath.Set(r)
	s.rightPath.Set(l)
	s.reload()
}

func (s *imageSession) View() {
	ui.Shortcut(ui.Cmd, ui.KeyR, s.reload)

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(8), style.Align(style.Center)).Children(func() {
			pathField(s.app, s.leftPath, "左侧图片", false, s.reload)
			iconButton(icons.Swap, "交换左右", "交换左右").OnClick(s.swap)
			pathField(s.app, s.rightPath, "右侧图片", false, s.reload)
		})
		toolbar(func() {
			ui.Dynamic(func() {
				s.loadGen.Get()
				if !s.sizeMismatch && s.diffImg != nil {
					ui.Checkbox(s.diffMode, "像素差异视图").Tooltip("不同的像素标红，相同的透明")
				}
			})
			ui.Spacer()
			ui.Dynamic(func() {
				s.loadGen.Get()
				switch {
				case s.loading.Get():
					ui.Text("加载中…").Style(style.TextColor(style.Palette.TextMuted))
				case s.sizeMismatch:
					ui.Text("尺寸不同，无法计算像素差异").Style(style.TextColor(style.Palette.Warning))
				case s.diffImg != nil:
					ui.Textf("像素差异 %.2f%%", s.diffPercent).Style(style.TextColor(style.Palette.TextMuted))
				}
			})
			iconButton(icons.RefreshCW, "重新加载", "重新加载（Cmd/Ctrl+R）").OnClick(s.reload)
		})
		ui.Show(func() bool { return s.err.Get() != "" }, func() {
			banner(s.err.Get(), style.Palette.Danger, "", nil)
		}, func() {
			ui.Show(func() bool { return s.loading.Get() }, func() {
				ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Spinner()
				})
			}, func() {
				ui.Dynamic(func() {
					s.loadGen.Get()
					if s.diffMode.Get() && s.diffImg != nil {
						ui.Column().Style(style.Grow(1), style.Padding(12), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
							ui.Image(s.diffImg).Fit(ui.Contain).Style(style.MaxWidth(style.Percent(100)), style.MaxHeight(style.Percent(100)))
						})
						return
					}
					ui.Row().Style(style.Grow(1), style.Gap(1)).Children(func() {
						s.pane("左侧", s.leftImg, s.leftW, s.leftH, s.leftSize, s.leftPath.Peek())
						ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(style.Palette.Border))
						s.pane("右侧", s.rightImg, s.rightW, s.rightH, s.rightSize, s.rightPath.Peek())
					})
				})
			})
		})
	})
}

func (s *imageSession) pane(label string, img *ui.Bitmap, w, h int, size int64, path string) {
	ui.Column().Style(style.Grow(1)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Padding(6, 10, 6, 10)).Children(func() {
			ui.Text(label).Style(style.FontWeight(style.Bold))
			if path != "" {
				ui.Textf("%d×%d · %s", w, h, fileutil.HumanSize(size)).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			}
		})
		ui.Column().Style(style.Grow(1), style.Padding(12), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			if img == nil {
				ui.Text("（无文件）").Style(style.TextColor(style.Palette.TextMuted))
				return
			}
			ui.Image(img).Fit(ui.Contain).Style(style.MaxWidth(style.Percent(100)), style.MaxHeight(style.Percent(100)))
		})
	})
}

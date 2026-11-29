package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"mycompare/internal/fileutil"
	"mycompare/internal/store"
)

// imageExts are the formats ui.DecodeBitmap understands (plus SVG via
// ui.ParseSVG, handled separately since it is not a bitmap).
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
	leftPath, rightPath string

	leftImg, rightImg   *ui.Bitmap
	leftW, leftH        int
	rightW, rightH      int
	leftSize, rightSize int64
	err                 string
	loading             bool
	gen                 int

	diffMode     bool // show a pixel-difference image instead of side by side
	diffImg      *ui.Bitmap
	diffPercent  float64
	sizeMismatch bool // dimensions differ: no pixel diff is computed
}

func newImageSession(a *App, left, right string) *imageSession {
	s := &imageSession{app: a, leftPath: left, rightPath: right}
	if left != "" || right != "" {
		s.reload()
	}
	return s
}

func newImageSessionFromState(a *App, t store.TabState) *imageSession {
	return newImageSession(a, t.Left, t.Right)
}

func (s *imageSession) State() store.TabState {
	return store.TabState{Kind: "image", Left: absPath(s.leftPath), Right: absPath(s.rightPath)}
}

func (s *imageSession) Title() string { return "图片 " + shortPair(s.leftPath, s.rightPath) }
func (s *imageSession) Dirty() bool   { return false }
func (s *imageSession) Close()        { s.gen++ }

func (s *imageSession) reload() {
	s.gen++
	gen := s.gen
	s.loading, s.err = true, ""
	left, right := s.leftPath, s.rightPath
	go func() {
		lb, lw, lh, lsz, lerr := decodeImageFile(left)
		rb, rw, rh, rsz, rerr := decodeImageFile(right)
		s.app.update(func() {
			if gen != s.gen {
				return
			}
			s.loading = false
			if err := firstErr(lerr, rerr); err != nil {
				s.err = err.Error()
				return
			}
			s.leftImg, s.leftW, s.leftH, s.leftSize = lb, lw, lh, lsz
			s.rightImg, s.rightW, s.rightH, s.rightSize = rb, rw, rh, rsz
			s.sizeMismatch = lw != rw || lh != rh
			s.computeDiff()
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
	img, pct, err := fileutil.PixelDiff(s.leftPath, s.rightPath)
	if err != nil {
		return
	}
	s.diffImg = ui.NewBitmap(img)
	s.diffPercent = pct
}

func (s *imageSession) swap() {
	s.leftPath, s.rightPath = s.rightPath, s.leftPath
	s.reload()
}

func (s *imageSession) View(c *ui.Context) {
	t := c.Theme()
	c.OnWindowShortcut(ui.Cmd, ui.KeyR, s.reload)

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Gap(8).Padding(8).AlignItems(ui.Center).Children(func() {
			pathField(c, s.app, &s.leftPath, "左侧图片", false, s.reload)
			iconButton(c, icons.Swap, "交换左右", "交换左右").OnClick(s.swap)
			pathField(c, s.app, &s.rightPath, "右侧图片", false, s.reload)
		})
		toolbar(c, func() {
			if !s.sizeMismatch && s.diffImg != nil {
				ui.Checkbox(c, &s.diffMode, "像素差异视图").Tooltip("不同的像素标红，相同的透明")
			}
			ui.Spacer(c)
			switch {
			case s.loading:
				ui.Text(c, "加载中…").TextColor(t.TextMuted)
			case s.sizeMismatch:
				ui.Text(c, "尺寸不同，无法计算像素差异").TextColor(t.Warning)
			case s.diffImg != nil:
				ui.Text(c, fmt.Sprintf("像素差异 %.2f%%", s.diffPercent)).TextColor(t.TextMuted)
			}
			iconButton(c, icons.RefreshCW, "重新加载", "重新加载（Cmd/Ctrl+R）").OnClick(s.reload)
		})
		if s.err != "" {
			banner(c, s.err, t.Danger, "", nil)
			return
		}
		if s.loading {
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Spinner(c)
			})
			return
		}
		if s.diffMode && s.diffImg != nil {
			ui.Column(c).Grow(1).Padding(12).Center().Children(func() {
				ui.Image(c, s.diffImg).Fit(ui.Contain).MaxWidthPercent(100).MaxHeightPercent(100)
			})
			return
		}
		ui.Row(c).Grow(1).Gap(1).Children(func() {
			s.pane(c, "左侧", s.leftImg, s.leftW, s.leftH, s.leftSize, s.leftPath)
			ui.Box(c).Width(1).FillHeight().Background(t.Border)
			s.pane(c, "右侧", s.rightImg, s.rightW, s.rightH, s.rightSize, s.rightPath)
		})
	})
}

func (s *imageSession) pane(c *ui.Context, label string, img *ui.Bitmap, w, h int, size int64, path string) {
	t := c.Theme()
	ui.Column(c).Grow(1).Children(func() {
		ui.Row(c).Gap(10).PaddingX(10).PaddingY(6).Children(func() {
			ui.Text(c, label).Bold()
			if path != "" {
				ui.Text(c, fmt.Sprintf("%d×%d · %s", w, h, fileutil.HumanSize(size))).TextColor(t.TextMuted).SingleLine()
			}
		})
		ui.Column(c).Grow(1).Padding(12).Center().Children(func() {
			if img == nil {
				ui.Text(c, "（无文件）").TextColor(t.TextMuted)
				return
			}
			ui.Image(c, img).Fit(ui.Contain).MaxWidthPercent(100).MaxHeightPercent(100)
		})
	})
}

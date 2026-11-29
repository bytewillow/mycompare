// Package dircmp compares two directory trees and synchronizes them.
package dircmp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mycompare/internal/archive"
	"mycompare/internal/fileutil"
	"mycompare/internal/rules"
)

// Status is how an item of one tree compares with its partner.
type Status int

const (
	Same Status = iota
	Different
	LeftOnly
	RightOnly
	TypeMismatch // a file on one side, a folder on the other
	Error
	// Minor is a text file whose bytes differ, but not under the rules:
	// only in spaces, comments or what else they ignore.
	Minor
)

func (s Status) String() string {
	switch s {
	case Same:
		return "相同"
	case Different:
		return "不同"
	case LeftOnly:
		return "仅左侧"
	case RightOnly:
		return "仅右侧"
	case TypeMismatch:
		return "类型不同"
	case Minor:
		return "次要差异"
	default:
		return "错误"
	}
}

// Differs reports whether the status is a difference that counts.
func (s Status) Differs() bool { return s != Same && s != Minor }

// Entry is an item as one side has it.
type Entry struct {
	Size    int64
	ModTime time.Time
	IsDir   bool
	Mode    fs.FileMode
	// Archive is set when this entry is itself an archive file (.zip,
	// .tar.gz, .tgz) being browsed as a folder: IsDir is then true for
	// comparison purposes even though the entry on disk is a file.
	Archive bool
}

// Node is an item of the two trees, by its path relative to the roots,
// with slashes. The roots are the node "".
type Node struct {
	Rel         string
	Name        string
	IsDir       bool
	Left, Right *Entry // nil where the side lacks it
	Status      Status
	// Newer is -1 when the left file is newer, 1 when the right one is,
	// 0 when their times are within the tolerance.
	Newer    int
	Children []string // dirs first, then by name
	Err      string
}

// Mode is how files present on both sides are compared.
type Mode int

const (
	Quick    Mode = iota // equal size and modification time
	SizeOnly             // equal size
	Content              // equal bytes, or equal under Rules
)

// Options configure Compare.
type Options struct {
	Mode Mode
	// Exclude holds patterns of path.Match matched against names, such
	// as ".git" or "*.tmp".
	Exclude []string
	// TimeTolerance is the difference of modification times still taken
	// as equal: 2 seconds when zero, as FAT file systems round to it, and
	// none when negative.
	TimeTolerance time.Duration
	// Rules, in Content mode, compare text files under rules (spaces,
	// comments, …) when their bytes differ: files alike under them are
	// Minor. Binary files and files over MaxRulesSize are compared by
	// their bytes alone.
	Rules *rules.Compiled
	// Workers is how many files are compared at once in Content mode:
	// the number of CPUs when zero.
	Workers int
	// ExpandArchives browses .zip, .tar.gz and .tgz files as folders:
	// each is extracted to a temporary directory once, which Result's
	// Cleanup removes. Archives inside archives are not expanded again.
	ExpandArchives bool
}

// MaxRulesSize is the largest file compared under rules.
const MaxRulesSize = 32 << 20

// Stats counts the files of a comparison.
type Stats struct {
	Files, Same, Minor, Different, LeftOnly, RightOnly, Errors int
}

// Result is a comparison of two trees.
type Result struct {
	LeftRoot, RightRoot string
	Nodes               map[string]*Node
	Stats               Stats
	Options             Options

	// extracted maps a node's relative path to the temp directory an
	// archive at that path was extracted into, for both sides ("L"+rel
	// or "R"+rel as the key). realPath consults it; Cleanup removes them.
	extracted map[string]string
}

// Cleanup removes any temporary directories archives were extracted
// into. Call it once the Result (and any session using it) is no
// longer needed; it is safe to call on a nil Result or to call twice.
func (r *Result) Cleanup() {
	if r == nil {
		return
	}
	for _, dir := range r.extracted {
		archive.Cleanup(dir)
	}
	r.extracted = nil
}

// RealPath gives the path on disk that holds rel's contents on one side:
// ordinarily root/rel, but inside an extracted archive's temp directory
// once rel or an ancestor of it names an archive file being browsed.
func (r *Result) RealPath(rel string, left bool) string {
	root := r.RightRoot
	side := "R"
	if left {
		root, side = r.LeftRoot, "L"
	}
	if r.extracted == nil {
		return filepath.Join(root, filepath.FromSlash(rel))
	}
	// Walk up from rel to the nearest ancestor (including rel itself)
	// that was extracted, and graft the remaining suffix onto its temp
	// directory.
	cur := rel
	for {
		if dir, ok := r.extracted[side+cur]; ok {
			suffix := strings.TrimPrefix(rel, cur)
			suffix = strings.TrimPrefix(suffix, "/")
			return filepath.Join(dir, filepath.FromSlash(suffix))
		}
		if cur == "" {
			break
		}
		cur = path.Dir(cur)
		if cur == "." {
			cur = ""
		}
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}

// InArchive reports whether rel is an archive being browsed as a folder,
// or lies inside one, on the given side: Compare's ExpandArchives sets
// Entry.Archive on the archive node itself, and this also covers every
// path under it, since none of those exist on disk at root/rel. Folder
// synchronization (which copies and deletes at root/rel paths) skips
// such items; browsing and comparing them stays read-only but otherwise
// unaffected.
func (r *Result) InArchive(rel string, left bool) bool {
	side := "R"
	if left {
		side = "L"
	}
	for cur := rel; ; {
		if _, ok := r.extracted[side+cur]; ok {
			return true
		}
		if cur == "" {
			return false
		}
		cur = path.Dir(cur)
		if cur == "." {
			cur = ""
		}
	}
}

// setExtracted records that rel's archive on one side was extracted to
// dir, so later RealPath calls for rel and anything under it resolve
// into dir instead of root/rel.
func (r *Result) setExtracted(rel string, left bool, dir string) {
	if r.extracted == nil {
		r.extracted = map[string]string{}
	}
	side := "R"
	if left {
		side = "L"
	}
	r.extracted[side+rel] = dir
}

// Progress is how far a comparison has gone.
type Progress struct {
	Listed    int // files found so far
	ToCompare int // files whose contents are compared, once all are listed
	Compared  int // of those, compared so far
}

// ParseExclude splits a list of patterns separated by semicolons, commas
// or newlines.
func ParseExclude(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == ',' || r == '\n' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

type comparer struct {
	ctx      context.Context
	opt      Options
	res      *Result
	progress func(Progress)
	listed   int
	jobs     []*Node // files whose contents are compared
}

// Compare compares the trees at left and right. progress, when not nil,
// is called from the comparing goroutines every few hundred files.
func Compare(ctx context.Context, left, right string, opt Options, progress func(Progress)) (*Result, error) {
	for _, p := range []string{left, right} {
		st, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !st.IsDir() {
			return nil, fmt.Errorf("%s 不是文件夹", p)
		}
	}
	switch {
	case opt.TimeTolerance == 0:
		opt.TimeTolerance = 2 * time.Second
	case opt.TimeTolerance < 0:
		opt.TimeTolerance = 0
	}
	if opt.Workers <= 0 {
		opt.Workers = runtime.NumCPU()
	}
	res := &Result{LeftRoot: left, RightRoot: right, Nodes: map[string]*Node{}, Options: opt}
	root := &Node{Name: filepath.Base(left), IsDir: true, Left: &Entry{IsDir: true}, Right: &Entry{IsDir: true}}
	res.Nodes[""] = root
	c := &comparer{ctx: ctx, opt: opt, res: res, progress: progress}

	// List both trees, settling what needs no reading.
	if err := c.dir(root); err != nil {
		return nil, err
	}
	// Read the files that need it, several at once.
	if err := c.compareContents(); err != nil {
		return nil, err
	}
	c.finish(root)
	return res, nil
}

func (c *comparer) excluded(name string) bool {
	for _, p := range c.opt.Exclude {
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}

// readDir lists rel's entries on one side: dirPath is where to read it
// from (ordinarily root/rel, or an extracted archive's temp directory;
// Compare's callers pass what RealPath gives).
func readDir(dirPath string, exists bool) (map[string]*Entry, error) {
	out := map[string]*Entry{}
	if !exists {
		return out, nil
	}
	des, err := os.ReadDir(dirPath)
	if err != nil {
		return out, err
	}
	for _, de := range des {
		info, err := de.Info()
		if err != nil {
			continue // removed meanwhile
		}
		out[de.Name()] = &Entry{Size: info.Size(), ModTime: info.ModTime(), IsDir: de.IsDir(), Mode: info.Mode()}
	}
	return out, nil
}

func (c *comparer) dir(n *Node) error {
	if err := c.ctx.Err(); err != nil {
		return err
	}
	lefts, lerr := readDir(c.res.RealPath(n.Rel, true), n.Left != nil)
	rights, rerr := readDir(c.res.RealPath(n.Rel, false), n.Right != nil)
	if err := errors.Join(lerr, rerr); err != nil {
		n.Status, n.Err = Error, err.Error()
		return nil
	}
	names := make(map[string]bool, len(lefts)+len(rights))
	for k := range lefts {
		names[k] = true
	}
	for k := range rights {
		names[k] = true
	}
	for name := range names {
		if c.excluded(name) {
			continue
		}
		ch := &Node{Rel: path.Join(n.Rel, name), Name: name, Left: lefts[name], Right: rights[name]}
		ch.IsDir = (ch.Left != nil && ch.Left.IsDir) || (ch.Right != nil && ch.Right.IsDir)
		c.res.Nodes[ch.Rel] = ch
		n.Children = append(n.Children, ch.Rel)
		if ch.Left != nil && ch.Right != nil && ch.Left.IsDir != ch.Right.IsDir {
			ch.IsDir = false
			ch.Status = TypeMismatch
			continue
		}
		if c.opt.ExpandArchives && !ch.IsDir && archive.IsArchive(name) {
			if err := c.expandArchive(ch); err != nil {
				ch.Status, ch.Err = Error, err.Error()
				continue
			}
		}
		if ch.IsDir {
			if err := c.dir(ch); err != nil {
				return err
			}
			continue
		}
		c.file(ch)
	}
	nodes := c.res.Nodes
	sort.Slice(n.Children, func(i, j int) bool {
		a, b := nodes[n.Children[i]], nodes[n.Children[j]]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if la != lb {
			return la < lb
		}
		return a.Name < b.Name
	})
	return nil
}

// expandArchive extracts an archive present on one or both sides of ch
// and marks ch (and its entries) as a directory, so dir walks into it
// like an ordinary subtree. Extraction happens for whichever side has
// the archive; a side missing it stays missing, as a normal subfolder
// comparison would show it.
func (c *comparer) expandArchive(ch *Node) error {
	ch.IsDir = true
	if ch.Left != nil {
		ch.Left.IsDir = true
		ch.Left.Archive = true
		dir, err := archive.ExtractSerial(filepath.Join(c.res.LeftRoot, filepath.FromSlash(ch.Rel)), 0)
		if err != nil {
			return fmt.Errorf("%s: %w", ch.Name, err)
		}
		c.res.setExtracted(ch.Rel, true, dir)
	}
	if ch.Right != nil {
		ch.Right.IsDir = true
		ch.Right.Archive = true
		dir, err := archive.ExtractSerial(filepath.Join(c.res.RightRoot, filepath.FromSlash(ch.Rel)), 0)
		if err != nil {
			return fmt.Errorf("%s: %w", ch.Name, err)
		}
		c.res.setExtracted(ch.Rel, false, dir)
	}
	return nil
}

// file settles a file that needs no reading, or queues it.
func (c *comparer) file(n *Node) {
	c.listed++
	if c.progress != nil && c.listed%500 == 0 {
		c.progress(Progress{Listed: c.listed})
	}
	switch {
	case n.Left == nil:
		n.Status = RightOnly
		return
	case n.Right == nil:
		n.Status = LeftOnly
		return
	}
	n.Newer = newer(n.Left.ModTime, n.Right.ModTime, c.opt.TimeTolerance)
	sameSize := n.Left.Size == n.Right.Size
	switch c.opt.Mode {
	case SizeOnly:
		n.Status = status(sameSize)
	case Content:
		if sameSize || c.opt.Rules != nil {
			c.jobs = append(c.jobs, n)
			return
		}
		n.Status = Different
	default:
		n.Status = status(sameSize && n.Newer == 0)
	}
}

func status(same bool) Status {
	if same {
		return Same
	}
	return Different
}

func (c *comparer) compareContents() error {
	total := len(c.jobs)
	if total == 0 {
		return nil
	}
	var done atomic.Int64
	next := make(chan *Node)
	var wg sync.WaitGroup
	for w := 0; w < min(c.opt.Workers, total); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range next {
				c.content(n)
				if d := done.Add(1); c.progress != nil && (d%100 == 0 || int(d) == total) {
					c.progress(Progress{Listed: c.listed, ToCompare: total, Compared: int(d)})
				}
			}
		}()
	}
	var err error
feed:
	for _, n := range c.jobs {
		select {
		case next <- n:
		case <-c.ctx.Done():
			err = c.ctx.Err()
			break feed
		}
	}
	close(next)
	wg.Wait()
	if err == nil {
		err = c.ctx.Err()
	}
	return err
}

// content compares the contents of a file the two sides have. It writes
// only to n, so files are compared on several goroutines at once.
func (c *comparer) content(n *Node) {
	lp := c.res.RealPath(n.Rel, true)
	rp := c.res.RealPath(n.Rel, false)
	if n.Left.Size == n.Right.Size {
		same, err := filesEqual(c.ctx, lp, rp)
		if err != nil {
			n.Status, n.Err = Error, err.Error()
			return
		}
		if same {
			n.Status = Same
			return
		}
	}
	n.Status = Different
	r := c.opt.Rules
	if r == nil || n.Left.Size > MaxRulesSize || n.Right.Size > MaxRulesSize {
		return
	}
	a, err := os.ReadFile(lp)
	if err != nil {
		n.Status, n.Err = Error, err.Error()
		return
	}
	b, err := os.ReadFile(rp)
	if err != nil {
		n.Status, n.Err = Error, err.Error()
		return
	}
	if fileutil.LooksBinary(head(a)) || fileutil.LooksBinary(head(b)) {
		return
	}
	ta, _ := fileutil.Decode(a)
	tb, _ := fileutil.Decode(b)
	if r.Equal(ta, tb, rules.SyntaxFor(n.Name)) {
		n.Status = Minor
	}
}

func head(b []byte) []byte { return b[:min(len(b), 8000)] }

// finish counts the files and works out the folders' statuses, from
// their children's.
func (c *comparer) finish(n *Node) {
	st := &c.res.Stats
	for _, rel := range n.Children {
		ch := c.res.Nodes[rel]
		if ch.IsDir {
			c.finish(ch)
			continue
		}
		st.Files++
		switch ch.Status {
		case Same:
			st.Same++
		case Minor:
			st.Minor++
		case LeftOnly:
			st.LeftOnly++
		case RightOnly:
			st.RightOnly++
		case Error:
			st.Errors++
		default:
			st.Different++
		}
	}
	if n.Status == Error {
		st.Errors++
		return
	}
	switch {
	case n.Left == nil:
		n.Status = RightOnly
	case n.Right == nil:
		n.Status = LeftOnly
	default:
		n.Status = Same
		for _, rel := range n.Children {
			if c.res.Nodes[rel].Status.Differs() {
				n.Status = Different
				break
			}
		}
	}
}

func newer(a, b time.Time, tol time.Duration) int {
	d := a.Sub(b)
	switch {
	case d > tol:
		return -1
	case d < -tol:
		return 1
	}
	return 0
}

func filesEqual(ctx context.Context, a, b string) (bool, error) {
	fa, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer fb.Close()
	const chunk = 64 << 10
	ba, bb := make([]byte, chunk), make([]byte, chunk)
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		na, ea := io.ReadFull(fa, ba)
		nb, eb := io.ReadFull(fb, bb)
		if na != nb || !bytes.Equal(ba[:na], bb[:nb]) {
			return false, nil
		}
		aDone := ea == io.EOF || ea == io.ErrUnexpectedEOF
		bDone := eb == io.EOF || eb == io.ErrUnexpectedEOF
		if ea != nil && !aDone {
			return false, ea
		}
		if eb != nil && !bDone {
			return false, eb
		}
		if aDone || bDone {
			return aDone && bDone, nil
		}
	}
}

// TreeSize is the size of the files under rel on one side.
func (r *Result) TreeSize(rel string, left bool) int64 {
	n := r.Nodes[rel]
	if n == nil {
		return 0
	}
	e := n.Right
	if left {
		e = n.Left
	}
	if e == nil {
		return 0
	}
	if !n.IsDir {
		return e.Size
	}
	var sum int64
	for _, ch := range n.Children {
		sum += r.TreeSize(ch, left)
	}
	return sum
}

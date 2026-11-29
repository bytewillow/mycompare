package dircmp

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// ActionKind is what a step of a synchronization does.
type ActionKind int

const (
	CopyToRight ActionKind = iota
	CopyToLeft
	DeleteLeft
	DeleteRight
)

func (k ActionKind) String() string {
	switch k {
	case CopyToRight:
		return "复制 →"
	case CopyToLeft:
		return "← 复制"
	case DeleteLeft:
		return "删除左侧"
	default:
		return "删除右侧"
	}
}

// IsDelete reports whether the action deletes.
func (k ActionKind) IsDelete() bool { return k == DeleteLeft || k == DeleteRight }

// Action is a step of a synchronization: a file, or a whole folder.
type Action struct {
	Kind  ActionKind
	Rel   string
	IsDir bool
	Size  int64 // bytes copied or deleted
}

// SyncMode is a way of synchronizing the trees.
type SyncMode int

const (
	UpdateRight SyncMode = iota // copy what the left has that the right lacks, or has older
	MirrorRight                 // make the right a copy of the left, deleting what it alone has
	UpdateLeft
	MirrorLeft
	UpdateBoth // copy the orphans each way, and the newer of files that differ
)

// SyncModeNames name the modes, in their order.
var SyncModeNames = []string{
	"更新右侧（左 → 右，只复制新增和较新的）",
	"镜像到右侧（让右侧与左侧完全一致，会删除右侧多余文件）",
	"更新左侧（右 → 左，只复制新增和较新的）",
	"镜像到左侧（让左侧与右侧完全一致，会删除左侧多余文件）",
	"双向更新（两边互补，较新的覆盖较旧的）",
}

// ActionFor is the action of kind on the item rel.
func ActionFor(r *Result, rel string, kind ActionKind) Action {
	n := r.Nodes[rel]
	a := Action{Kind: kind, Rel: rel, IsDir: n != nil && n.IsDir}
	a.Size = r.TreeSize(rel, kind == CopyToRight || kind == DeleteLeft)
	return a
}

// Plan lists the actions that synchronize the trees of r as mode says.
// Items that differ in type, or could not be read, are left alone, as are
// files whose times are equal although they differ, in the update modes.
func Plan(r *Result, mode SyncMode) []Action {
	var out []Action
	add := func(rel string, k ActionKind) { out = append(out, ActionFor(r, rel, k)) }
	var walk func(rel string)
	walk = func(rel string) {
		for _, cr := range r.Nodes[rel].Children {
			ch := r.Nodes[cr]
			switch ch.Status {
			case LeftOnly:
				switch mode {
				case UpdateRight, MirrorRight, UpdateBoth:
					add(cr, CopyToRight)
				case MirrorLeft:
					add(cr, DeleteLeft)
				}
			case RightOnly:
				switch mode {
				case UpdateLeft, MirrorLeft, UpdateBoth:
					add(cr, CopyToLeft)
				case MirrorRight:
					add(cr, DeleteRight)
				}
			case Different:
				if ch.IsDir {
					walk(cr)
					continue
				}
				switch {
				case mode == MirrorRight,
					ch.Newer < 0 && (mode == UpdateRight || mode == UpdateBoth):
					add(cr, CopyToRight)
				case mode == MirrorLeft,
					ch.Newer > 0 && (mode == UpdateLeft || mode == UpdateBoth):
					add(cr, CopyToLeft)
				}
			}
		}
	}
	walk("")
	return out
}

// Remover deletes a file or a folder with what it holds.
type Remover func(path string) error

// Execute carries out actions on the trees at leftRoot and rightRoot, in
// order, going on past failures, which it returns. remove deletes, as
// moving to the trash does; nil deletes for good (os.RemoveAll).
// progress, when not nil, is called before each action with the number
// done.
func Execute(ctx context.Context, leftRoot, rightRoot string, actions []Action, remove Remover, progress func(done int, current string)) []error {
	if remove == nil {
		remove = os.RemoveAll
	}
	var errs []error
	for i, a := range actions {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		if progress != nil {
			progress(i, a.Rel)
		}
		lp := filepath.Join(leftRoot, filepath.FromSlash(a.Rel))
		rp := filepath.Join(rightRoot, filepath.FromSlash(a.Rel))
		var err error
		switch a.Kind {
		case CopyToRight:
			err = copyPath(lp, rp)
		case CopyToLeft:
			err = copyPath(rp, lp)
		case DeleteLeft:
			err = remove(lp)
		case DeleteRight:
			err = remove(rp)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s：%w", a.Rel, err))
		}
	}
	if progress != nil {
		progress(len(actions), "")
	}
	return errs
}

func copyPath(src, dst string) error {
	st, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch {
	case st.IsDir():
		return copyDir(src, dst)
	case st.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		_ = os.Remove(dst)
		return os.Symlink(target, dst)
	default:
		return copyFile(src, dst, st)
	}
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		}
		return copyPath(p, target)
	})
}

// copyFile copies through a temporary file renamed into place, keeping the
// mode and the modification time.
func copyFile(src, dst string, st fs.FileInfo) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".mycompare-tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, st.Mode().Perm()|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	_ = os.Chtimes(tmp, st.ModTime(), st.ModTime())
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Chmod(dst, st.Mode().Perm())
}

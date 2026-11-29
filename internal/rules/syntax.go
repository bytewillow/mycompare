package rules

import (
	"path/filepath"
	"strings"
)

// Syntax is what a language's comments and strings look like, as far as
// comparing needs: enough to drop comments and blank string contents, not
// a parser.
type Syntax struct {
	Name string
	// Line holds the starts of comments that run to the end of the line.
	Line []string
	// Block holds the openings and closings of comments that may span
	// lines.
	Block [][2]string
	// Quotes are the characters that open and close strings on one line,
	// in which a backslash escapes the next character.
	Quotes string
	// Multi holds the openings and closings of strings that may span
	// lines, without escapes, as Go's raw strings and Python's triple
	// quotes. They are tried before Block, Line and Quotes.
	Multi [][2]string
}

var (
	cLike = &Syntax{Name: "C 系", Line: []string{"//"}, Block: [][2]string{{"/*", "*/"}}, Quotes: `"'`}
	goSyn = &Syntax{Name: "Go", Line: []string{"//"}, Block: [][2]string{{"/*", "*/"}}, Quotes: `"'`, Multi: [][2]string{{"`", "`"}}}
	jsSyn = &Syntax{Name: "JavaScript", Line: []string{"//"}, Block: [][2]string{{"/*", "*/"}}, Quotes: `"'`, Multi: [][2]string{{"`", "`"}}}
	rust  = &Syntax{Name: "Rust", Line: []string{"//"}, Block: [][2]string{{"/*", "*/"}}, Quotes: `"`}
	py    = &Syntax{Name: "Python", Line: []string{"#"}, Quotes: `"'`, Multi: [][2]string{{`"""`, `"""`}, {"'''", "'''"}}}
	hash  = &Syntax{Name: "脚本", Line: []string{"#"}, Quotes: `"'`}
	conf  = &Syntax{Name: "配置", Line: []string{"#"}, Quotes: `"`}
	ini   = &Syntax{Name: "INI", Line: []string{";", "#"}, Quotes: `"`}
	sql   = &Syntax{Name: "SQL", Line: []string{"--"}, Block: [][2]string{{"/*", "*/"}}, Quotes: `'`}
	lua   = &Syntax{Name: "Lua", Line: []string{"--"}, Block: [][2]string{{"--[[", "]]"}}, Quotes: `"'`}
	css   = &Syntax{Name: "CSS", Block: [][2]string{{"/*", "*/"}}, Quotes: `"'`}
	xml   = &Syntax{Name: "HTML/XML", Block: [][2]string{{"<!--", "-->"}}}
)

var byExt = map[string]*Syntax{
	".go": goSyn,
	".c":  cLike, ".h": cLike, ".cc": cLike, ".cpp": cLike, ".cxx": cLike, ".hpp": cLike,
	".java": cLike, ".cs": cLike, ".kt": cLike, ".kts": cLike, ".scala": cLike, ".swift": cLike,
	".dart": cLike, ".php": cLike, ".m": cLike, ".mm": cLike, ".groovy": cLike, ".proto": cLike,
	".js": jsSyn, ".mjs": jsSyn, ".cjs": jsSyn, ".jsx": jsSyn, ".ts": jsSyn, ".tsx": jsSyn, ".vue": jsSyn,
	".rs": rust,
	".py": py, ".pyw": py,
	".sh": hash, ".bash": hash, ".zsh": hash, ".rb": hash, ".pl": hash, ".r": hash, ".ps1": hash,
	".yaml": conf, ".yml": conf, ".toml": conf, ".conf": conf, ".properties": conf, ".env": conf,
	".ini": ini, ".cfg": ini,
	".sql": sql,
	".lua": lua,
	".css": css, ".scss": cLike, ".less": cLike,
	".html": xml, ".htm": xml, ".xml": xml, ".svg": xml, ".xaml": xml, ".csproj": xml, ".plist": xml,
}

var byName = map[string]*Syntax{
	"makefile": hash, "dockerfile": hash, "cmakelists.txt": hash, ".gitignore": conf, ".bashrc": hash, ".zshrc": hash,
}

// SyntaxFor returns the syntax of a file by its name, nil when unknown:
// comments and strings are then not told apart.
func SyntaxFor(name string) *Syntax {
	base := strings.ToLower(filepath.Base(name))
	if s, ok := byName[base]; ok {
		return s
	}
	return byExt[strings.ToLower(filepath.Ext(base))]
}

// scanState carries what a line leaves open into the next: a block
// comment or a multi-line string, by index, -1 for none.
type scanState struct {
	block, multi int
}

func newState() scanState { return scanState{block: -1, multi: -1} }

// scan rewrites a line, without its line ending: dropping its comments
// when dropComments, and the contents of its strings when blankStrings.
// hadComment reports that the line held a comment, or a part of one.
func (s *Syntax) scan(line string, st *scanState, dropComments, blankStrings bool) (out string, hadComment bool) {
	var b strings.Builder
	keep := func(t string, comment bool) {
		if comment && dropComments {
			return
		}
		b.WriteString(t)
	}
	// trimmed returns s, trimmed of the trailing spaces and tabs a
	// dropped comment left, on every path that ends the function: both
	// the final return and the two that leave a comment or a string
	// open into the next line.
	trimmed := func(s string) string {
		if hadComment && dropComments {
			return strings.TrimRight(s, " \t")
		}
		return s
	}
	i := 0
	for i < len(line) {
		if st.block >= 0 {
			hadComment = true
			end := s.Block[st.block][1]
			k := strings.Index(line[i:], end)
			if k < 0 {
				keep(line[i:], true)
				return trimmed(b.String()), hadComment
			}
			keep(line[i:i+k+len(end)], true)
			i += k + len(end)
			st.block = -1
			continue
		}
		if st.multi >= 0 {
			end := s.Multi[st.multi][1]
			k := strings.Index(line[i:], end)
			if k < 0 {
				if !blankStrings {
					b.WriteString(line[i:])
				}
				return trimmed(b.String()), hadComment
			}
			if !blankStrings {
				b.WriteString(line[i : i+k])
			}
			b.WriteString(end)
			i += k + len(end)
			st.multi = -1
			continue
		}
		rest := line[i:]
		if k, ok := prefixIndex(rest, s.Multi, 0); ok {
			open := s.Multi[k][0]
			b.WriteString(open)
			i += len(open)
			st.multi = k
			continue
		}
		if k, ok := prefixIndex(rest, s.Block, 0); ok {
			open := s.Block[k][0]
			hadComment = true
			keep(open, true)
			i += len(open)
			st.block = k
			continue
		}
		if hasAnyPrefix(rest, s.Line) {
			hadComment = true
			keep(rest, true)
			break
		}
		if q := rest[0]; strings.IndexByte(s.Quotes, q) >= 0 {
			j := 1
			for j < len(rest) && rest[j] != q {
				if rest[j] == '\\' {
					j++
				}
				j++
			}
			body := rest[1:min(j, len(rest))]
			b.WriteByte(q)
			if !blankStrings {
				b.WriteString(body)
			}
			if j < len(rest) {
				b.WriteByte(q)
				j++
			}
			i += min(j, len(rest))
			continue
		}
		b.WriteByte(line[i])
		i++
	}
	return trimmed(b.String()), hadComment
}

func prefixIndex(s string, pairs [][2]string, side int) (int, bool) {
	best, at := -1, -1
	for k, p := range pairs {
		if strings.HasPrefix(s, p[side]) && len(p[side]) > best {
			best, at = len(p[side]), k
		}
	}
	return at, at >= 0
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

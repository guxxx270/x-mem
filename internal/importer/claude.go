package importer

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"x-mem/internal/config"
	"x-mem/internal/note"
)

// Claude Code keeps what it has learned in each project under
// <projects>/<folder>/memory: one fact a file, each with a type, and an
// index, MEMORY.md, that gives every file a short title. Only Claude Code
// reads them. The import copies them into the personal layer so the other
// agents see them too, and leaves the originals alone:
//
//   - "user" (who you are) becomes a preference that holds everywhere;
//   - "feedback" (how you want the work done) becomes a rule, "project" a
//     project note and "reference" a fact, each kept to the project it was
//     learned in: these are private notes about one project, so they go in
//     the personal layer with that project's folder on them, never in the
//     repository.

// claudeTypes maps Claude Code's memory types onto x-mem's.
var claudeTypes = map[string]string{"user": "preference", "feedback": "rule", "project": "project", "reference": "fact"}

// ClaudeMemory reads the memory folders under root (Claude Code's projects
// folder) and plans the import. only, when set, keeps one project: its
// folder, the folder's name, or the name Claude Code gave it.
func ClaudeMemory(root, only string) (*Plan, error) {
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("找不到 Claude Code 的项目目录：%s", root)
	}
	projects, _ := os.ReadDir(root)
	p := &Plan{Vault: root}
	ids, files := map[string]int{}, map[string]int{}
	found := false
	for _, pe := range projects {
		mem := filepath.Join(root, pe.Name(), "memory")
		entries, err := os.ReadDir(mem)
		if err != nil {
			continue
		}
		var pages []string
		for _, e := range entries {
			if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".md") && e.Name() != "MEMORY.md" {
				pages = append(pages, e.Name())
			}
		}
		if len(pages) == 0 {
			continue
		}
		folder := claudeFolder(filepath.Join(root, pe.Name()), pe.Name())
		if only != "" && !sameProject(only, pe.Name(), folder) {
			continue
		}
		found = true
		titles := claudeTitles(filepath.Join(mem, "MEMORY.md"))
		group := pe.Name()
		if folder != "" {
			group = filepath.Base(folder)
		}
		if group = strings.Trim(unsafeName.ReplaceAllString(group, "-"), "-. "); group == "" {
			group = "未命名"
		}
		for _, name := range pages {
			rel := pe.Name() + "/memory/" + name
			src, err := os.ReadFile(filepath.Join(mem, name))
			if err != nil {
				p.Skipped = append(p.Skipped, Skipped{rel, "读不了：" + err.Error()})
				continue
			}
			fm, body, ok := note.Frontmatter(string(src))
			body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
			if !ok {
				p.Skipped = append(p.Skipped, Skipped{rel, "没有文件头，认不出是哪一类记忆"})
				continue
			}
			if body == "" {
				p.Skipped = append(p.Skipped, Skipped{rel, "正文是空的"})
				continue
			}
			meta, _ := fm["metadata"].(map[string]any)
			kind := strings.ToLower(strings.TrimSpace(note.String(meta["type"])))
			if kind == "" { // earlier versions wrote it at the top
				kind = strings.ToLower(strings.TrimSpace(note.String(fm["type"])))
			}
			typ := claudeTypes[kind]
			if typ == "" {
				typ = "fact"
			}
			n := Planned{From: rel, Type: typ}
			if kind != "user" {
				if folder == "" {
					p.Skipped = append(p.Skipped, Skipped{rel, "找不到这个项目现在的目录，没法只在它里面生效"})
					continue
				}
				n.Project = config.Short(folder)
			}
			stem := strings.TrimSuffix(name, filepath.Ext(name))
			desc := strings.TrimSpace(note.String(fm["description"]))
			switch {
			case titles[name] != "":
				n.Title = titles[name]
			case desc != "":
				n.Title = titleFrom(desc)
			default:
				n.Title = stem
			}
			n.ID = unique(ids, "cc-"+slug(group+" "+stem))
			sub := "notes"
			if typ == "preference" || typ == "rule" {
				sub = "rules"
			}
			n.To = uniqueFile(files, sub+"/imported/claude/"+group+"/"+fileName(stem))

			var b strings.Builder
			b.WriteString("---\n")
			fmt.Fprintf(&b, "id: %s\n", n.ID)
			fmt.Fprintf(&b, "title: %s\n", quote(n.Title))
			fmt.Fprintf(&b, "type: %s\n", n.Type)
			b.WriteString("status: active\n")
			when := dayOf(note.String(meta["modified"]))
			if when == "" {
				when = dayOf(note.String(meta["imported"]))
			}
			if when == "" {
				if st, err := os.Stat(filepath.Join(mem, name)); err == nil {
					when = st.ModTime().Format("2006-01-02")
				}
			}
			if when != "" {
				fmt.Fprintf(&b, "valid_from: %s\n", quote(when))
			}
			if n.Project != "" {
				fmt.Fprintf(&b, "project: %s\n", quote(n.Project))
			}
			fmt.Fprintf(&b, "imported_from: %s\n", quote("claude-memory:"+rel))
			b.WriteString("---\n")
			// The description is the one line Claude Code judged the memory
			// by: first, it is what listings show.
			if desc != "" && !strings.Contains(firstLines(body, 3), desc) {
				b.WriteString(desc + "\n\n")
			}
			b.WriteString(body + "\n")
			n.Content = b.String()
			p.Notes = append(p.Notes, n)
		}
	}
	if only != "" && !found {
		return nil, fmt.Errorf("没有找到项目 %s 的 Claude Code 记忆", only)
	}
	sort.SliceStable(p.Notes, func(i, j int) bool { return p.Notes[i].To < p.Notes[j].To })
	sort.Slice(p.Skipped, func(i, j int) bool { return p.Skipped[i].From < p.Skipped[j].From })
	return p, nil
}

var dayRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

func dayOf(s string) string { return dayRe.FindString(strings.TrimSpace(s)) }

var indexLine = regexp.MustCompile(`^\s*[-*]\s+\[([^\]]+)\]\(([^)]+)\)`)

// claudeTitles reads the short titles MEMORY.md gives the files beside it.
func claudeTitles(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		if m := indexLine.FindStringSubmatch(line); m != nil {
			out[filepath.Base(strings.TrimSpace(m[2]))] = strings.TrimSpace(m[1])
		}
	}
	return out
}

// claudeName is how Claude Code names a project's folder: the project's
// path with everything but letters and digits turned into "-".
func claudeName(path string) string {
	var b strings.Builder
	for _, r := range path {
		switch {
		case r < 0x80 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'):
			b.WriteRune(r)
		case r > 0xFFFF: // two units where the name was made
			b.WriteString("--")
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// claudeFolder finds the project a memory folder belongs to. Its name cannot
// be read backwards (claude-code/x-mem and claude/code-x/mem come out the
// same), so the path is taken from a session recorded there, or failing
// that looked for on disk. "" when the project is no longer there.
func claudeFolder(dir, name string) string {
	want := claudeName(name)
	for _, cwd := range sessionFolders(dir) {
		if claudeName(cwd) == want {
			if st, err := os.Stat(cwd); err == nil && st.IsDir() {
				return cwd
			}
			return ""
		}
	}
	if !strings.HasPrefix(want, "-") {
		return "" // not a path from the root (a drive letter): only a session can say
	}
	return folderNamed(string(filepath.Separator), want, 0)
}

// sessionFolders lists the working folders named at the start of the most
// recent sessions in a Claude Code project folder.
func sessionFolders(dir string) []string {
	type file struct {
		path string
		mod  int64
	}
	var files []file
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".jsonl" {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, file{filepath.Join(dir, e.Name()), info.ModTime().UnixNano()})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod > files[j].mod })
	if len(files) > 3 {
		files = files[:3]
	}
	var out []string
	for _, f := range files {
		fh, err := os.Open(f.path)
		if err != nil {
			continue
		}
		r := bufio.NewReaderSize(fh, 1<<16)
		for i := 0; i < 40; i++ {
			line, err := r.ReadBytes('\n')
			var l struct {
				Cwd string `json:"cwd"`
			}
			if json.Unmarshal(line, &l) == nil && l.Cwd != "" {
				out = append(out, l.Cwd)
				break
			}
			if err != nil {
				break
			}
		}
		fh.Close()
	}
	return out
}

// folderNamed walks down from dir to the folder whose path Claude Code would
// name rest, trying only the entries that fit.
func folderNamed(dir, rest string, depth int) string {
	if depth > 40 || rest == "" || rest[0] != '-' {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		enc := claudeName(e.Name())
		if !strings.HasPrefix(rest[1:], enc) {
			continue
		}
		full := filepath.Join(dir, e.Name())
		if st, err := os.Stat(full); err != nil || !st.IsDir() {
			continue
		}
		next := rest[1+len(enc):]
		if next == "" {
			return full
		}
		if got := folderNamed(full, next, depth+1); got != "" {
			return got
		}
	}
	return ""
}

// sameProject reports whether only names this project: by the name Claude
// Code gave it, by its folder's name, or by the folder itself.
func sameProject(only, name, folder string) bool {
	if only == name {
		return true
	}
	if folder == "" {
		return false
	}
	return only == filepath.Base(folder) || config.Inside(only, folder) && config.Inside(folder, only)
}

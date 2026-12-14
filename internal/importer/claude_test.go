package importer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"x-mem/internal/config"
	"x-mem/internal/index"
	"x-mem/internal/note"
	"x-mem/internal/recall"
)

const feedback = `---
name: run-tests-first
description: 提交代码前要先跑一遍测试
metadata:
  node_type: memory
  type: feedback
  originSessionId: a6ce2178
  modified: 2026-12-09T09:17:12.001Z
---

提交前先跑测试，再提交。

**Why:** 上次直接提交，把主干弄红了。

**How to apply:** 改完代码先跑全量测试。相关：[[release-day]]
`

// claudeProjects lays out a Claude Code projects folder: two projects that
// are still on disk, one that is gone.
func claudeProjects(t *testing.T) (root, app, lib string) {
	t.Helper()
	root, work := t.TempDir(), t.TempDir()
	app, lib = filepath.Join(work, "my_app"), filepath.Join(work, "资料 库")
	for _, d := range []string{app, lib} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// my_app is named by its sessions; 资料 库 has none and is found on disk.
	cwd, _ := json.Marshal(app)
	a := claudeName(app)
	write(t, root, a+"/s1.jsonl", `{"type":"summary","summary":"x"}`+"\n"+`{"type":"user","cwd":`+string(cwd)+`}`+"\n")
	write(t, root, a+"/memory/MEMORY.md", "- [提交前先跑测试](run-tests-first.md) — 改完先跑全量测试\n- [发版在周五: \"冻结\"后不改 #1](release-day.md) — 周五下午\n")
	write(t, root, a+"/memory/run-tests-first.md", feedback)
	write(t, root, a+"/memory/release-day.md", "---\nname: release-day\ndescription: 每周五下午发版\nmetadata:\n  type: project\n---\n每周五下午发版，周四冻结。\n")
	write(t, root, a+"/memory/who.md", "---\nname: who\ndescription: 用户是后端工程师，日常用中文\nmetadata:\n  type: user\n---\n用户是后端工程师，日常用中文。\n")
	write(t, root, a+"/memory/plain.md", "没有文件头的一页。\n")
	write(t, root, a+"/memory/empty.md", "---\nname: empty\nmetadata:\n  type: project\n---\n")
	write(t, root, claudeName(lib)+"/memory/dashboards.md", "---\nname: dashboards\ndescription: \"监控面板的地址\"\nmetadata:\n  type: reference\n  source: codex-memory-import\n  imported: 2026-12-12\n---\n监控面板在 grafana.internal/d/api。\n")
	write(t, root, "-nowhere-gone-project/memory/old.md", "---\nname: old\ndescription: 旧项目的事\nmetadata:\n  type: project\n---\n旧项目用 Java 8。\n")
	return root, app, lib
}

func TestClaudeMemoryImport(t *testing.T) {
	root, app, lib := claudeProjects(t)
	p, err := ClaudeMemory(root, "")
	if err != nil {
		t.Fatal(err)
	}
	byTo := map[string]Planned{}
	for _, n := range p.Notes {
		byTo[n.To] = n
	}
	if len(p.Notes) != 4 {
		t.Fatalf("want 4 notes, got %d: %v", len(p.Notes), keys(byTo))
	}

	rule, ok := byTo["rules/imported/claude/my_app/run-tests-first.md"]
	if !ok {
		t.Fatalf("feedback should become a rule under the project's name: %v", keys(byTo))
	}
	n := note.Parse(rule.Content, rule.To)
	if n.Type != "rule" || n.Title != "提交前先跑测试" || n.ValidFrom != "2026-12-09" {
		t.Fatalf("type, the index's title and the day it was last changed: %q %q %q", n.Type, n.Title, n.ValidFrom)
	}
	if n.Project != app || !config.Inside(filepath.Join(app, "cmd"), n.Project) {
		t.Fatalf("the rule is for the project its sessions name: %q, want %q", n.Project, app)
	}
	if !strings.HasPrefix(n.Body, "提交代码前要先跑一遍测试\n") || !strings.Contains(n.Body, "**Why:** 上次直接提交") {
		t.Fatalf("description first, then the memory as written:\n%s", n.Body)
	}
	if !strings.Contains(rule.Content, `imported_from: "claude-memory:`+claudeName(app)+`/memory/run-tests-first.md"`) {
		t.Fatalf("no trace of where it came from:\n%s", rule.Content)
	}

	who := note.Parse(byTo["rules/imported/claude/my_app/who.md"].Content, "who.md")
	if who.Type != "preference" || who.Project != "" || who.Title != "用户是后端工程师" {
		t.Fatalf("who you are holds everywhere, titled from its description: %q %q %q", who.Type, who.Project, who.Title)
	}
	if strings.Count(who.Body, "用户是后端工程师") != 1 {
		t.Fatalf("a description the body already opens with is not repeated:\n%s", who.Body)
	}

	ref := note.Parse(byTo["notes/imported/claude/资料 库/dashboards.md"].Content, "dashboards.md")
	if ref.Type != "fact" || ref.Project != lib || ref.ValidFrom != "2026-12-12" {
		t.Fatalf("a reference in a project found on disk: %q %q %q, want project %q", ref.Type, ref.Project, ref.ValidFrom, lib)
	}
	pr := note.Parse(byTo["notes/imported/claude/my_app/release-day.md"].Content, "release-day.md")
	if pr.Type != "project" || pr.Project != app || pr.Title != `发版在周五: "冻结"后不改 #1` {
		t.Fatalf("project memory, its title as the index wrote it: %q %q %q", pr.Type, pr.Project, pr.Title)
	}

	why := map[string]string{}
	for _, s := range p.Skipped {
		why[filepath.Base(s.From)] = s.Reason
	}
	if len(p.Skipped) != 3 || !strings.Contains(why["plain.md"], "没有文件头") || !strings.Contains(why["empty.md"], "空") || !strings.Contains(why["old.md"], "找不到这个项目") {
		t.Fatalf("skipped: %v", why)
	}

	one, err := ClaudeMemory(root, "my_app")
	if err != nil || len(one.Notes) != 3 {
		t.Fatalf("--project by folder name: %v, %d notes", err, len(one.Notes))
	}
	if one, err = ClaudeMemory(root, lib); err != nil || len(one.Notes) != 1 {
		t.Fatalf("--project by folder: %v", err)
	}
	if _, err := ClaudeMemory(root, "no-such-project"); err == nil {
		t.Fatal("a project with no memory should be an error, not an empty import")
	}

	personal := t.TempDir()
	if written, kept, err := p.Write(personal, false); err != nil || written != 4 || kept != 0 {
		t.Fatalf("first write: %d %d %v", written, kept, err)
	}
	if written, kept, _ := p.Write(personal, false); written != 0 || kept != 4 {
		t.Fatalf("second write should leave the files alone: %d %d", written, kept)
	}
}

// What was learned in one project answers questions there and nowhere else;
// who you are answers everywhere.
func TestImportedMemoryStaysInItsProject(t *testing.T) {
	root, app, _ := claudeProjects(t)
	p, err := ClaudeMemory(root, "")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	l := config.Layers{Home: home, Personal: filepath.Join(home, "personal"), State: filepath.Join(home, "state")}
	if _, _, err := p.Write(l.Personal, false); err != nil {
		t.Fatal(err)
	}
	ask := func(cwd, q string) recall.Result {
		t.Helper()
		l.Cwd = cwd
		ix, err := index.Open(l)
		if err != nil {
			t.Fatal(err)
		}
		defer ix.Close()
		return recall.Search(ix, q, recall.Options{})
	}
	// Elsewhere first: the cache it builds is the one the project then uses.
	elsewhere := t.TempDir()
	if res := ask(elsewhere, "提交前要先跑测试吗"); res.Tier != recall.None {
		t.Fatalf("another project's rule answered outside it: %v %s", res.Tier, res.Hits[0].Doc.Title)
	}
	res := ask(filepath.Join(app, "internal"), "提交前要先跑测试吗")
	if res.Tier != recall.Direct || res.Hits[0].Doc.Title != "提交前先跑测试" {
		t.Fatalf("inside the project the rule should answer: %v", res.Tier)
	}
	if res := ask("", "发版是周几"); res.Tier != recall.None {
		t.Fatalf("with no folder at all, project notes stay out: %v", res.Tier)
	}
	if res := ask(elsewhere, "用户是后端工程师吗"); res.Tier == recall.None {
		t.Fatal("who you are should answer everywhere")
	}
}

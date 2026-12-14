package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"x-mem/internal/config"
	"x-mem/internal/importer"
	"x-mem/internal/index"
	"x-mem/internal/transcript"
)

const importUsage = `用法：x-mem import obsidian <库目录> [--dry-run] [--force]
      x-mem import claude-memory [--project 目录或名字] [--dry-run] [--force]`

func cmdImport(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "obsidian", "vault":
			return importObsidian(args[1:])
		case "claude-memory", "claude":
			return importClaude(args[1:])
		}
	}
	return errors.New(importUsage)
}

func importObsidian(args []string) error {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	dry := fs.Bool("dry-run", false, "只列出会做什么，不写文件")
	force := fs.Bool("force", false, "覆盖之前导入过的同名文件")
	fs.Parse(reorder(fs, args))
	vault := fs.Arg(0)
	if vault == "" {
		vault = os.Getenv("OBSIDIAN_VAULT")
	}
	if vault == "" {
		return fmt.Errorf("请指定笔记库目录，例如：x-mem import obsidian ~/Documents/知识库")
	}
	plan, err := importer.Vault(vault)
	if err != nil {
		return err
	}
	l, err := layers()
	if err != nil {
		return err
	}
	rules := rulesIn(plan)
	fmt.Printf("来源笔记库：%s\n", vault)
	fmt.Printf("要导入 %d 条：规则与偏好 %d 条（拆成一条一事），其他笔记 %d 条\n", len(plan.Notes), rules, len(plan.Notes)-rules)
	if *dry {
		for _, n := range plan.Notes {
			alias := ""
			if len(n.Aliases) > 0 {
				alias = "  别名：" + strings.Join(n.Aliases, "、")
			}
			fmt.Printf("  + %s  ←  %s%s\n", n.To, n.From, alias)
		}
	}
	listSkipped(plan, "页", *dry)
	if *dry {
		fmt.Printf("\n（预演，没有写文件。去掉 --dry-run 会写进 %s）\n", l.Personal)
		return nil
	}
	return writeImport(l, plan, *force, "从 Obsidian 笔记库导入")
}

// importClaude copies Claude Code's own per-project memory into the personal
// layer, each note kept to the project it was learned in.
func importClaude(args []string) error {
	fs := flag.NewFlagSet("import claude-memory", flag.ExitOnError)
	dry := fs.Bool("dry-run", false, "只列出会做什么，不写文件")
	force := fs.Bool("force", false, "覆盖之前导入过的同名文件")
	only := fs.String("project", "", "只导入这一个项目的记忆：项目目录，或目录名")
	fs.Parse(reorder(fs, args))
	root := fs.Arg(0)
	if root == "" {
		root = transcript.Dir()
	}
	plan, err := importer.ClaudeMemory(root, *only)
	if err != nil {
		return err
	}
	l, err := layers()
	if err != nil {
		return err
	}
	rules := rulesIn(plan)
	fmt.Printf("来源：Claude Code 的记忆（%s）\n", root)
	fmt.Printf("要导入 %d 条：规则与偏好 %d 条，其他笔记 %d 条\n", len(plan.Notes), rules, len(plan.Notes)-rules)
	per := map[string][]importer.Planned{}
	var projects []string
	for _, n := range plan.Notes {
		if _, ok := per[n.Project]; !ok {
			projects = append(projects, n.Project)
		}
		per[n.Project] = append(per[n.Project], n)
	}
	sort.Strings(projects) // "" (holds everywhere) comes first
	for _, proj := range projects {
		if proj == "" {
			fmt.Printf("  到处都生效：%d 条\n", len(per[proj]))
		} else {
			fmt.Printf("  %s：%d 条，只在这个目录里生效\n", proj, len(per[proj]))
		}
		if *dry {
			for _, n := range per[proj] {
				fmt.Printf("    + %s  〔%s〕%s\n", n.To, n.Type, n.Title)
			}
		}
	}
	listSkipped(plan, "个文件", *dry)
	if *dry {
		fmt.Printf("\n（预演，没有写文件。去掉 --dry-run 会写进 %s；Claude Code 那边的文件不动）\n", l.Personal)
		return nil
	}
	return writeImport(l, plan, *force, "从 Claude Code 的记忆导入")
}

func rulesIn(plan *importer.Plan) int {
	n := 0
	for _, p := range plan.Notes {
		if strings.HasPrefix(p.To, "rules/") {
			n++
		}
	}
	return n
}

// listSkipped prints what an import leaves out, by reason; with every file
// named when detail is set.
func listSkipped(plan *importer.Plan, unit string, detail bool) {
	reasons := map[string][]string{}
	for _, s := range plan.Skipped {
		reasons[s.Reason] = append(reasons[s.Reason], s.From)
	}
	keys := make([]string, 0, len(reasons))
	for k := range reasons {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Printf("跳过 %d %s：\n", len(plan.Skipped), unit)
	for _, k := range keys {
		fmt.Printf("  · %d %s：%s\n", len(reasons[k]), unit, k)
		if detail {
			for _, f := range reasons[k] {
				fmt.Printf("      %s\n", f)
			}
		}
	}
}

// writeImport puts a plan's files into the personal layer, as one commit
// there when it is a git repository.
func writeImport(l config.Layers, plan *importer.Plan, force bool, message string) error {
	if _, err := os.Stat(l.Personal); err != nil {
		return fmt.Errorf("个人层还不存在：先运行 x-mem init --personal")
	}
	written, kept, err := plan.Write(l.Personal, force)
	if err != nil {
		return err
	}
	fmt.Printf("\n已写入 %d 个文件到 %s", written, l.Personal)
	if kept > 0 {
		fmt.Printf("；%d 个之前导入过，没动（要覆盖加 --force）", kept)
	}
	fmt.Println()
	if written > 0 {
		if _, err := os.Stat(filepath.Join(l.Personal, ".git")); err == nil {
			add := []string{"-C", l.Personal, "add", "--"}
			for _, dir := range []string{"rules/imported", "notes/imported"} {
				// git add stops at a folder that is not there
				if _, err := os.Stat(filepath.Join(l.Personal, filepath.FromSlash(dir))); err == nil {
					add = append(add, dir)
				}
			}
			commit := exec.Command("git", "-C", l.Personal, "commit", "-q", "-m", message)
			if exec.Command("git", add...).Run() == nil && commit.Run() == nil {
				fmt.Println("已在个人层提交一次 git（撤销：git -C " + l.Personal + " revert HEAD）")
			}
		}
	}
	ix, err := index.Open(l)
	if err != nil {
		return err
	}
	defer ix.Close()
	inForce, elsewhere := 0, 0
	for _, d := range ix.Docs {
		switch {
		case d.Active:
			inForce++
		case d.Elsewhere():
			elsewhere++
		}
	}
	fmt.Printf("索引：%d 条笔记，%d 条生效", len(ix.Docs), inForce)
	if elsewhere > 0 {
		fmt.Printf("（另有 %d 条属于别的项目，到那个项目的目录里才生效）", elsewhere)
	}
	fmt.Println("。运行 x-mem doctor 检查有没有问题。")
	return nil
}

// reorder moves flags (and their values) in front of positional arguments,
// so "x-mem import obsidian ~/库 --dry-run" works like the flag-first form.
func reorder(fs *flag.FlagSet, args []string) []string {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			rest = append(rest, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			flags = append(flags, args[i+1])
			i++
		}
	}
	return append(flags, rest...)
}

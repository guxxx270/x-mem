package capture

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"x-mem/internal/config"
	"x-mem/internal/writer"
)

func TestCandidates(t *testing.T) {
	keep := []string{
		"以后数据库迁移脚本一律先在测试库跑一遍",
		"发版改到每周二上午，因为测试周一才跑完",
		"记住：日志统一用 zap，不要再用 logrus",
		"From now on always run the full test suite before pushing",
	}
	drop := []string{"好的", "继续", "嗯", "好的，继续", "ok", "帮我看看这个报错", "这个函数是干嘛的？",
		"<private>以后密码统一放在保险柜里</private>", "```go\n// 以后都这样写\nfunc main() {}\n```"}
	for _, s := range keep {
		if len(Candidates(s)) == 0 {
			t.Errorf("should be a candidate: %s", s)
		}
	}
	for _, s := range drop {
		if c := Candidates(s); len(c) != 0 {
			t.Errorf("should be dropped: %s → %v", s, c)
		}
	}
}

type session struct {
	t    *testing.T
	path string
	sid  string
}

func newSession(t *testing.T, dir, sid, cwd string) *session {
	p := filepath.Join(dir, "-proj", sid+".jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, nil, 0o644)
	return &session{t, p, sid}
}

func (s *session) add(role, text, cwd string) {
	var content any = text
	if role == "assistant" {
		content = []map[string]string{{"type": "text", "text": text}}
	}
	line, _ := json.Marshal(map[string]any{
		"type": role, "sessionId": s.sid, "cwd": cwd, "timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"message": map[string]any{"role": role, "content": content},
	})
	f, _ := os.OpenFile(s.path, os.O_APPEND|os.O_WRONLY, 0o644)
	f.Write(append(line, '\n'))
	f.Close()
}

func setup(t *testing.T) (config.Layers, *writer.Writer, string) {
	home := t.TempDir()
	l := config.Layers{Home: home, Personal: filepath.Join(home, "personal"), State: filepath.Join(home, "state")}
	os.MkdirAll(filepath.Join(l.Personal, "notes"), 0o755)
	tr := t.TempDir()
	t.Setenv("X_MEM_TRANSCRIPTS", tr)
	// The periodic scan looks at every agent's recent sessions: keep it off
	// the real ones on this machine.
	t.Setenv("X_MEM_HOME", home)
	t.Setenv("X_MEM_CODEX_SESSIONS", t.TempDir())
	t.Setenv("X_MEM_ANTIGRAVITY_DIRS", t.TempDir())
	w := writer.New(l)
	w.Settings.Host = []string{"false"} // no host model: raw candidates
	if err := SaveState(l, State{Enabled: true, Since: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	return l, w, tr
}

func pending(l config.Layers) []*writer.Proposal {
	return writer.NewInbox(l.State).List(writer.Review, writer.Queued)
}

func TestDecisionsReachInboxAcksDoNot(t *testing.T) {
	l, w, tr := setup(t)
	s := newSession(t, tr, "s1", "/work/app")
	s.add("user", "帮我把登录页改一下", "/work/app")
	s.add("assistant", "改好了。要不要顺便统一一下日志库？", "/work/app")
	s.add("user", "好的", "/work/app")
	s.add("user", "继续", "/work/app")
	s.add("user", "以后日志统一用 zap，不要再用 logrus", "/work/app")
	AddSignal(l, Signal{Path: s.path})
	n, err := Run(l, w, time.Now())
	if err != nil || n != 1 {
		t.Fatalf("want one proposal, got %d %v", n, err)
	}
	ps := pending(l)
	if len(ps) != 1 || !strings.Contains(ps[0].Text, "zap") || ps[0].Status != writer.Review || ps[0].Kind != "rule" {
		t.Fatalf("unexpected inbox: %+v", ps)
	}
	if ps[0].Context == "" || ps[0].Session != "claude:s1" {
		t.Fatalf("missing context or session: %+v", ps[0])
	}
	// Nothing new: nothing read again.
	AddSignal(l, Signal{Path: s.path})
	if n, _ := Run(l, w, time.Now()); n != 0 {
		t.Fatalf("the same lines were read twice")
	}
}

func TestPrivateAndOptOutNeverEnter(t *testing.T) {
	l, w, tr := setup(t)
	s := newSession(t, tr, "s2", "/work/app")
	s.add("user", "这段别记 <private>以后服务器密码统一放在 1Password 里</private> 你看着办", "/work/app")
	AddSignal(l, Signal{Path: s.path})
	if n, _ := Run(l, w, time.Now()); n != 0 {
		t.Fatalf("private text became a proposal")
	}
	o := newSession(t, tr, "s3", "/work/app")
	o.add("user", "以后发版统一放在周二上午", "/work/app")
	AddSignal(l, Signal{Path: o.path})
	Run(l, w, time.Now())
	if len(pending(l)) != 1 {
		t.Fatalf("setup: want one pending proposal")
	}
	o.add("user", "#不记 这个会话别记了", "/work/app")
	o.add("user", "以后数据库统一用 PostgreSQL", "/work/app")
	AddSignal(l, Signal{Path: o.path})
	Run(l, w, time.Now())
	if ps := pending(l); len(ps) != 0 {
		t.Fatalf("an opted-out session left proposals: %+v", ps[0])
	}
	o.add("user", "以后缓存统一用 Redis", "/work/app")
	AddSignal(l, Signal{Path: o.path})
	if n, _ := Run(l, w, time.Now()); n != 0 {
		t.Fatal("an opted-out session is read again")
	}
	notes, _ := os.ReadDir(filepath.Join(l.Personal, "notes"))
	if len(notes) != 0 {
		t.Fatal("something reached the notes")
	}
}

func TestHostDistils(t *testing.T) {
	l, w, tr := setup(t)
	script := filepath.Join(t.TempDir(), "host.sh")
	os.WriteFile(script, []byte(`#!/bin/sh
cat >/dev/null
[ -n "$X_MEM_DISABLE" ] || exit 3
echo '好的，结果如下：[{"n":1,"keep":false},{"n":2,"keep":true,"kind":"decision","title":"发版日","text":"发版改到每周二上午，因为测试周一才跑完。","quote":"发版改到每周二上午"}]'
`), 0o755)
	w.Settings.Host = []string{script}
	s := newSession(t, tr, "s4", "/work/app")
	s.add("user", "以后这个函数先别动", "/work/app")
	s.add("user", "发版改到每周二上午，因为测试周一才跑完", "/work/app")
	AddSignal(l, Signal{Path: s.path})
	n, err := Run(l, w, time.Now())
	if err != nil || n != 1 {
		t.Fatalf("want one distilled proposal, got %d %v", n, err)
	}
	p := pending(l)[0]
	if p.Title != "发版日" || p.Quote != "发版改到每周二上午" {
		t.Fatalf("host output not used: %+v", p)
	}
}

func TestCorrection(t *testing.T) {
	yes := []string{
		"不对，应该先跑测试再提交",
		"不对，用 pnpm",
		"不是，我说的是 staging 环境",
		"你又把测试删了，测试不能删",
		"错了，端口是 8080",
		"等等，你改错文件了，应该改 config.yaml",
		"不应该直接改主分支",
		"应该先建分支再改",
		"这个结果有问题，我说的是按周统计不是按月",
		"No, use pnpm here",
		"That's not what I asked for, keep the old API",
	}
	no := []string{
		"不对", "又忘了", "好的", "继续", "帮我看看这个报错",
		"不对称加密怎么实现", "用错误码区分一下这两种情况", "停用错误的配置项",
		"这个是不是有问题", "应该是可以的", "你怎么看这个方案", "no problem, go ahead",
		"<private>不对，应该用内部的密钥服务</private>",
		"不对，看这个：\n```go\nfunc main() {}\n```",
		"#不记 不对，应该先跑测试再提交",
	}
	for _, s := range yes {
		if Correction(s) == "" {
			t.Errorf("should be a correction: %s", s)
		}
	}
	for _, s := range no {
		if c := Correction(s); c != "" {
			t.Errorf("should not be a correction: %s → %s", s, c)
		}
	}
	// What is kept is the user's own words, whole sentences from the start.
	long := "不对，应该先跑测试再提交。" + strings.Repeat("后面还有很长的一段别的话要说。", 40)
	got := Correction(long)
	if !strings.HasPrefix(long, got) || len([]rune(got)) > correctionMax || !strings.HasSuffix(got, "。") {
		t.Errorf("not the opening of the message: %q", got)
	}
}

// hostThatAnswers is a host that keeps what it was asked in a file and gives
// a fixed answer.
func hostThatAnswers(t *testing.T, answer string) (script, asked string) {
	dir := t.TempDir()
	script, asked = filepath.Join(dir, "host.sh"), filepath.Join(dir, "asked.txt")
	os.WriteFile(script, []byte(fmt.Sprintf("#!/bin/sh\ncat > '%s'\necho '%s'\n", asked, answer)), 0o755)
	return script, asked
}

// A correction comes a turn after the reply it answers, so the writer has
// usually read that reply already; and what the host makes of it waits for
// you even when capture writes on its own.
func TestCorrectionBecomesLessonDraft(t *testing.T) {
	l, w, tr := setup(t)
	script, asked := hostThatAnswers(t, `[{"n":1,"keep":true,"kind":"lesson","title":"提交前先跑测试","text":"提交代码前，应该先跑一遍测试再提交。","quote":"应该先跑测试再提交"}]`)
	w.Settings.Host = []string{script}
	w.Settings.AutoApplyCapture = true
	s := newSession(t, tr, "s5", "/work/app")
	s.add("user", "帮我把登录页的校验改一下然后提交", "/work/app")
	s.add("assistant", "改好了，已经直接提交到 main。", "/work/app")
	AddSignal(l, Signal{Path: s.path})
	if n, err := Run(l, w, time.Now()); n != 0 || err != nil {
		t.Fatalf("nothing to keep in the first turn, got %d %v", n, err)
	}
	s.add("user", "不对，应该先跑测试再提交", "/work/app")
	AddSignal(l, Signal{Path: s.path})
	n, err := Run(l, w, time.Now())
	if err != nil || n != 1 {
		t.Fatalf("want one draft from the correction, got %d %v", n, err)
	}
	in, _ := os.ReadFile(asked)
	for _, want := range []string{`"correction": true`, "不对，应该先跑测试再提交", "已经直接提交到 main"} {
		if !strings.Contains(string(in), want) {
			t.Errorf("the host was not given %s:\n%s", want, in)
		}
	}
	ps := pending(l)
	if len(ps) != 1 {
		t.Fatalf("want one proposal waiting, got %d", len(ps))
	}
	p := ps[0]
	if p.Kind != "lesson" || !p.Correction || p.Status != writer.Review || !strings.Contains(p.Review, "纠正") {
		t.Fatalf("not a lesson waiting for a yes: %+v", p)
	}
	if p.Quote != "应该先跑测试再提交" || !strings.Contains(p.Context, "直接提交到 main") || p.Session != "claude:s5" {
		t.Fatalf("quote, context or session lost: %+v", p)
	}
	if notes, _ := os.ReadDir(filepath.Join(l.Personal, "notes")); len(notes) != 0 {
		t.Fatal("a lesson worded by the host was written without a yes")
	}
}

// Without a host a correction is not filed: its words alone are no lesson.
// What it says outright ("以后……一律") is still kept, as before.
func TestCorrectionNeedsAHost(t *testing.T) {
	l, w, tr := setup(t)
	s := newSession(t, tr, "s6", "/work/app")
	s.add("assistant", "改好了，已经直接提交到 main。", "/work/app")
	s.add("user", "不对，应该先跑测试再提交", "/work/app")
	AddSignal(l, Signal{Path: s.path})
	if n, _ := Run(l, w, time.Now()); n != 0 || len(pending(l)) != 0 {
		t.Fatalf("a bare correction was filed: %+v", pending(l))
	}
	s.add("assistant", "好，这次先跑了测试。", "/work/app")
	s.add("user", "不对，以后提交前一律先跑测试", "/work/app")
	AddSignal(l, Signal{Path: s.path})
	Run(l, w, time.Now())
	ps := pending(l)
	if len(ps) != 1 || ps[0].Kind != "rule" || ps[0].Correction || !strings.Contains(ps[0].Text, "一律先跑测试") {
		t.Fatalf("the rule said outright should wait as a rule: %+v", ps)
	}
}

func TestCorrectionIsAskedAboutOnce(t *testing.T) {
	msg := "不对，以后提交前一律先跑测试"
	got := onceEach([]Candidate{
		{Sentence: Correction(msg), Message: msg, Session: "s", Time: "t1", Correction: true},
		{Sentence: Candidates(msg)[0], Message: msg, Session: "s", Time: "t1"},
		{Sentence: "以后日志统一用 zap", Message: "以后日志统一用 zap", Session: "s", Time: "t2"},
	})
	if len(got) != 2 || !got[0].Correction || got[1].Time != "t2" {
		t.Fatalf("want the correction and the other message, got %+v", got)
	}
}

func TestRepliesKeptOnlyWhereAllowedAndNotForLong(t *testing.T) {
	l, w, tr := setup(t)
	st := LoadState(l)
	st.Exclude = []string{"/work/secret"}
	SaveState(l, st)
	open, shut := newSession(t, tr, "s7", "/work/app"), newSession(t, tr, "s8", "/work/secret")
	open.add("user", "看看这个配置", "/work/app")
	open.add("assistant", "配置在 config.yaml 里。", "/work/app")
	shut.add("user", "看看这个配置", "/work/secret")
	shut.add("assistant", "内部服务的地址写在 secret.yaml 里。", "/work/secret")
	AddSignal(l, Signal{Path: open.path})
	AddSignal(l, Signal{Path: shut.path})
	Run(l, w, time.Now())
	cursors := map[string]*cursor{}
	readJSON(cursorPath(l), &cursors)
	if cursors[open.path].LastReply == "" || cursors[shut.path].LastReply != "" {
		t.Fatalf("kept %q for the project and %q for the excluded one", cursors[open.path].LastReply, cursors[shut.path].LastReply)
	}
	// A long reply is kept as its start and its end.
	if got := clip(strings.Repeat("头", 300)+strings.Repeat("尾", 300), replyHead, replyTail); len([]rune(got)) != replyHead+replyTail+2 ||
		!strings.HasPrefix(got, "头") || !strings.HasSuffix(got, "尾") {
		t.Fatalf("clip: %d characters", len([]rune(got)))
	}
	// Sessions gone quiet, or deleted, forget theirs.
	old := time.Now().Add(-3 * replyKept)
	os.Chtimes(open.path, old, old)
	cursors["/no/such/session.jsonl"] = &cursor{LastReply: "x"}
	forgetReplies(cursors, time.Now())
	for path, c := range cursors {
		if c.LastReply != "" {
			t.Fatalf("still kept for %s", path)
		}
	}
}

func TestCursorReadsOnlyNewLines(t *testing.T) {
	l, w, tr := setup(t)
	s := newSession(t, tr, "long", "/work/app")
	for i := 0; i < 500; i++ {
		s.add("user", fmt.Sprintf("第 %d 轮，看看这个", i), "/work/app")
		s.add("assistant", "好的", "/work/app")
	}
	AddSignal(l, Signal{Path: s.path})
	Run(l, w, time.Now())
	cursors := map[string]*cursor{}
	readJSON(cursorPath(l), &cursors)
	info, _ := os.Stat(s.path)
	if cursors[s.path].Offset != info.Size() {
		t.Fatalf("cursor %d, file %d", cursors[s.path].Offset, info.Size())
	}
	s.add("user", "以后提交前一律先跑 make lint", "/work/app")
	AddSignal(l, Signal{Path: s.path})
	if n, _ := Run(l, w, time.Now()); n != 1 {
		t.Fatalf("the new line was not picked up")
	}
}

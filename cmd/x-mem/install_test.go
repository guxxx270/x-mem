package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDropMatchingHooks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	before := `{"hooks": {
  "SessionStart": [
    {"hooks": [{"command": "OtherTool", "timeout": 45}], "matcher": "startup|resume"},
    {"hooks": [{"command": "/opt/anaconda3/bin/python3 /Users/u/.agents/skills/old-mem/scripts/session_hook.py start --agent codex"}]},
    {"hooks": [{"command": "/Users/u/.x-mem/bin/x-mem hook start --client codex"}]}
  ],
  "SessionEnd": [
    {"hooks": [{"command": "python3 /Users/u/.agents/skills/old-mem/scripts/session_hook.py end"}]}
  ],
  "Stop": [
    {"hooks": [{"command": "OtherTool"}, {"command": "python3 ~/.old-mem/x/stop.py"}]}
  ]
}, "other": 1}`
	os.WriteFile(path, []byte(before), 0o644)
	ours := map[string]any{"SessionStart": map[string]any{"hooks": []any{map[string]any{"command": "/new/x-mem hook start --client codex"}}}}
	_, dropped, err := mergeHooks(path, ours, false, "old-mem")
	if err != nil {
		t.Fatal(err)
	}
	if dropped != 3 {
		t.Fatalf("dropped %d old-mem hooks, want 3", dropped)
	}
	raw, _ := os.ReadFile(path)
	s := string(raw)
	if strings.Contains(strings.ToLower(s), "old-mem") {
		t.Fatalf("old-mem left behind:\n%s", s)
	}
	var got struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
			Matcher string `json:"matcher"`
		} `json:"hooks"`
		Other int `json:"other"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Other != 1 {
		t.Fatalf("other top-level keys must stay: %s", s)
	}
	if _, ok := got.Hooks["SessionEnd"]; ok {
		t.Fatalf("an event left empty is removed: %s", s)
	}
	ss := got.Hooks["SessionStart"]
	if len(ss) != 2 || ss[0].Hooks[0].Command != "OtherTool" || ss[0].Matcher != "startup|resume" || !strings.HasPrefix(ss[1].Hooks[0].Command, "/new/x-mem") {
		t.Fatalf("SessionStart should keep the other tool first and x-mem's new hook: %s", s)
	}
	if st := got.Hooks["Stop"]; len(st) != 1 || len(st[0].Hooks) != 1 || st[0].Hooks[0].Command != "OtherTool" {
		t.Fatalf("another tool sharing a group with old-mem stays: %s", s)
	}

	// Without --drop nothing of other tools is touched.
	os.WriteFile(path, []byte(before), 0o644)
	if _, dropped, _ := mergeHooks(path, ours, false, ""); dropped != 0 {
		t.Fatalf("dropped %d without the flag", dropped)
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "old-mem") {
		t.Fatal("existing hooks must stay without --drop")
	}
}

func TestCodexMatchingServers(t *testing.T) {
	toml := `model = "gpt"

[mcp_servers.old-mem]
command = "/opt/anaconda3/bin/python3"
args = ["/Users/u/.old-mem/1.0/mcp_server.py"]

[mcp_servers.notes]
command = "/usr/bin/notes"

[mcp_servers."kb-old"]
command = "python3"
args = ["/Users/u/.agents/skills/old-mem/mcp.py"]

[mcp_servers.x-mem]
command = "/Users/u/.x-mem/bin/x-mem"
args = ["mcp"]

[features]
hooks = true
`
	got := codexMatchingServers(toml, "old-mem")
	want := []string{"old-mem", "kb-old"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// Installing must leave everything that is not x-mem's as it was written:
// the order of events and keys, and >, & in other tools' commands.
func TestMergeHooksLeavesOtherHooksAsWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	before := `{
  "model": "opus",
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "notify-send done > /dev/null 2>&1 && echo ok"
          }
        ]
      }
    ],
    "SessionStart": [
      {
        "hooks": [
          {
            "command": "/old/path/x-mem hook start"
          }
        ]
      }
    ],
    "Notification": null
  },
  "zeta": "<b>"
}
`
	os.WriteFile(path, []byte(before), 0o644)
	group := func(event string) map[string]any {
		return map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "/new/x-mem hook " + event}}}
	}
	ours := map[string]any{"SessionStart": group("start"), "UserPromptSubmit": group("prompt"), "PreToolUse": group("guard"), "Stop": group("stop")}
	if _, _, err := mergeHooks(path, ours, false, ""); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	s := string(raw)
	for _, want := range []string{
		`"command": "notify-send done > /dev/null 2>&1 && echo ok"`, // as typed, not escaped
		`"zeta": "<b>"`,
		`"Notification": null`,
		"/new/x-mem hook start", "/new/x-mem hook prompt", "/new/x-mem hook guard", "/new/x-mem hook stop",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in:\n%s", want, s)
		}
	}
	if strings.Contains(s, "/old/path/x-mem") || strings.Contains(s, `\u00`) {
		t.Errorf("old x-mem hook left behind, or text escaped:\n%s", s)
	}
	order := func(parts ...string) {
		t.Helper()
		at := -1
		for _, p := range parts {
			i := strings.Index(s, p)
			if i < 0 || i < at {
				t.Errorf("want %v in this order, got:\n%s", parts, s)
				return
			}
			at = i
		}
	}
	// Events that were there keep their place; new ones follow. Other tools'
	// keys keep their order; their hook stays ahead of ours in its event.
	order(`"model"`, `"hooks"`, `"Stop"`, `"SessionStart"`, `"Notification"`, `"UserPromptSubmit"`, `"PreToolUse"`, `"zeta"`)
	order(`"type": "command"`, `"command": "notify-send`, "/new/x-mem hook stop")

	// Running it again changes nothing, and makes no backup.
	backup, _, err := mergeHooks(path, ours, false, "")
	again, _ := os.ReadFile(path)
	if err != nil || backup != "" || string(again) != s {
		t.Fatalf("second run should be a no-op: backup %q err %v\n%s", backup, err, again)
	}

	// Removing takes out x-mem's hooks and nothing else.
	if _, _, err := mergeHooks(path, nil, true, ""); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	s = string(raw)
	if strings.Contains(s, "x-mem") || !strings.Contains(s, `2>&1 && echo ok`) || !strings.Contains(s, `"Notification": null`) {
		t.Fatalf("after remove:\n%s", s)
	}
}

func TestJSONKeyKeepsOtherEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp_config.json")
	os.WriteFile(path, []byte(`{
  "mcpServers": {
    "zeta": {"command": "sh", "args": ["-c", "a && b > /dev/null"]},
    "alpha": {"url": "https://example.com/?a=1&b=2"}
  },
  "theme": "dark"
}
`), 0o644)
	in := installer{exe: "/u/.x-mem/bin/x-mem", apply: true}
	if err := in.jsonKey(path, []string{"mcpServers", "x-mem"}, map[string]any{"command": in.exe, "args": []string{"mcp"}}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	s := string(raw)
	if !strings.Contains(s, `"a && b > /dev/null"`) || !strings.Contains(s, `?a=1&b=2`) {
		t.Fatalf("other servers' text changed:\n%s", s)
	}
	z, a, x, th := strings.Index(s, `"zeta"`), strings.Index(s, `"alpha"`), strings.Index(s, `"x-mem"`), strings.Index(s, `"theme"`)
	if !(z >= 0 && z < a && a < x && x < th) {
		t.Fatalf("want zeta, alpha, x-mem, theme in that order:\n%s", s)
	}
	var cfg struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil || cfg.Servers["x-mem"].Command != in.exe || !reflect.DeepEqual(cfg.Servers["x-mem"].Args, []string{"mcp"}) {
		t.Fatalf("x-mem entry: %+v %v", cfg.Servers["x-mem"], err)
	}
	if err := in.jsonKey(path, []string{"mcpServers", "x-mem"}, nil); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if s = string(raw); strings.Contains(s, "x-mem") || !strings.Contains(s, `"a && b > /dev/null"`) || strings.Index(s, `"zeta"`) > strings.Index(s, `"alpha"`) {
		t.Fatalf("after remove:\n%s", s)
	}
}

package main

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

const sample = `# a comment
title|pocketagent 0.1.0
status|Secure Boot|on|ok
status|Network|offline|bad
status|Vault|locked (claude)|warn
item|claude|Claude Code|sign in by QR (F11)
text|Starts Claude Code in ~/work.
text|
text|A second paragraph that is long enough to wrap on a narrow screen, so the pane has to break it into several lines.
card|Sign-in|by QR code (F11)|info
card|Local model|off|info
card|Disks|1 read-only, 0 writable|ok
card|Network|offline|bad
item||Workshop|health check and stress tests
action|workshop:health|Health check|a verdict per part
action|workshop:cpu|CPU stress test|10 minutes
item||Debloat Windows|fresh install or installed
text|Only text here.
item|poweroff|Shut down|locks the vault first
`

func mustSpec(t *testing.T, s string) *Spec {
	t.Helper()
	spec, err := parseSpec(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestParseSpec(t *testing.T) {
	spec := mustSpec(t, sample)
	if spec.Title != "pocketagent 0.1.0" || len(spec.Status) != 3 || len(spec.Items) != 4 {
		t.Fatalf("parsed %+v", spec)
	}
	if spec.Status[1].Level != levelBad || spec.Status[2].Value != "locked (claude)" {
		t.Errorf("status: %+v", spec.Status)
	}
	claude := spec.Items[0]
	if claude.ID != "claude" || len(claude.Text) != 3 || claude.Text[1] != "" || len(claude.Cards) != 4 {
		t.Errorf("claude: %+v", claude)
	}
	ws := spec.Items[1]
	if ws.ID != "" || len(ws.Actions) != 2 || ws.Actions[1] != (Action{"workshop:cpu", "CPU stress test", "10 minutes"}) {
		t.Errorf("workshop: %+v", ws)
	}
}

func TestParseSpecErrors(t *testing.T) {
	for name, s := range map[string]string{
		"empty":          "title|x\n",
		"text first":     "text|hello\nitem|a|A|\n",
		"unknown entry":  "item|a|A|\nbutton|b\n",
		"bad level":      "status|Network|up|great\nitem|a|A|\n",
		"duplicate id":   "item|a|A|\nitem|a|B|\n",
		"duplicate sub":  "item||A|\naction|x|X|\naction|x|Y|\n",
		"id and actions": "item|a|A|\naction|x|X|\n",
		"no label":       "item|a||\n",
		"action no id":   "item||A|\naction||X|\n",
	} {
		if _, err := parseSpec(strings.NewReader(s)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestFieldsKeepsPipes(t *testing.T) {
	f := fields("a|b|c|d", 3)
	if len(f) != 3 || f[2] != "c|d" {
		t.Errorf("fields: %q", f)
	}
	f = fields("a", 3)
	if len(f) != 3 || f[1] != "" {
		t.Errorf("fields: %q", f)
	}
}

func TestNavigation(t *testing.T) {
	m := newModel(mustSpec(t, sample))
	press := func(keys ...key) (string, bool) {
		var id string
		var quit bool
		for _, k := range keys {
			id, quit = m.handle(k)
		}
		return id, quit
	}
	if id, _ := press(keyEnter); id != "claude" {
		t.Errorf("Enter on an agent: %q", id)
	}
	if id, _ := press(keyDown, keyEnter); id != "" || !m.inPane || m.act != 0 {
		t.Errorf("Enter on a group opens its pane: id %q, inPane %v", id, m.inPane)
	}
	if id, _ := press(keyDown, keyEnter); id != "workshop:cpu" {
		t.Errorf("second action: %q", id)
	}
	if id, _ := press(keyDown, keyEnter); id != "workshop:health" {
		t.Errorf("actions wrap around: %q", id)
	}
	press(keyBack)
	if m.inPane || m.sel != 1 {
		t.Errorf("Esc goes back to the menu: inPane %v, sel %d", m.inPane, m.sel)
	}
	if id, _ := press(keyDown, keyEnter); id != "" || m.inPane {
		t.Errorf("an item with only text does nothing: %q", id)
	}
	if id, _ := press(keyUp, keyUp, keyUp); id != "" || m.sel != 3 {
		t.Errorf("the menu wraps around: sel %d", m.sel)
	}
	if _, quit := press(keyBack); quit || m.sel != 3 {
		t.Errorf("Esc in the menu does nothing")
	}
	if _, quit := press(keyQuit); !quit {
		t.Errorf("Ctrl+C leaves")
	}
	press(keyHome)
	if m.sel != 0 {
		t.Errorf("Home: sel %d", m.sel)
	}
}

func TestFocus(t *testing.T) {
	m := newModel(mustSpec(t, sample+"focus|workshop:cpu\n"))
	if m.sel != 1 || !m.inPane || m.act != 1 {
		t.Errorf("focus on an action: %+v", m)
	}
	m = newModel(mustSpec(t, sample+"focus|poweroff\n"))
	if m.sel != 3 || m.inPane {
		t.Errorf("focus on an item: %+v", m)
	}
	m = newModel(mustSpec(t, sample+"focus|gone\n"))
	if m.sel != 0 || m.inPane {
		t.Errorf("unknown focus: %+v", m)
	}
}

func TestDecodeKeys(t *testing.T) {
	for in, want := range map[string][]key{
		"\x1b[A":         {keyUp},
		"\x1bOB":         {keyDown},
		"\x1b[C\x1b[D":   {keyRight, keyLeft},
		"\r":             {keyEnter},
		"\n":             {keyEnter},
		"\x1b":           {keyBack},
		"\x7f":           {keyBack},
		"\x03":           {keyQuit},
		"\x1b[5~\x1b[6~": {keyPageUp, keyPageDown},
		"\x1b[1~\x1b[4~": {keyHome, keyEnd},
		"\x1b[H\x1b[F":   {keyHome, keyEnd},
		"\x1b[[A":        nil, // the Linux console's F1
		"\x1b[23~":       nil, // F11
		"x":              nil,
		"jk":             {keyDown, keyUp},
		"\x1b[1;5A":      {keyUp},
	} {
		got := decodeKeys([]byte(in))
		if len(got) != len(want) {
			t.Errorf("%q: got %v, want %v", in, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%q: got %v, want %v", in, got, want)
			}
		}
	}
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func plain(s string) string { return ansi.ReplaceAllString(s, "") }

// Every row is exactly as wide as the screen, at every size and in every state, so
// nothing wraps on the console.
func TestRenderFits(t *testing.T) {
	long := sample + "item||" + strings.Repeat("Very long label ", 6) + "|" + strings.Repeat("hint ", 30) + "\n" +
		"action|long|" + strings.Repeat("Long action ", 10) + "|" + strings.Repeat("words ", 40) + "\n"
	for i := 0; i < 30; i++ {
		long += "item|x" + strings.Repeat("y", i) + "|Item|hint\n"
	}
	spec := mustSpec(t, long)
	for _, size := range [][2]int{{60, 16}, {80, 25}, {100, 37}, {132, 43}, {240, 67}} {
		w, h := size[0], size[1]
		for _, bx := range []box{boxUnicode, boxASCII} {
			m := newModel(spec)
			for step := 0; step < 50; step++ {
				rows := render(m, w, h, bx)
				if len(rows) != h {
					t.Fatalf("%dx%d: %d rows", w, h, len(rows))
				}
				for r, row := range rows {
					want := w
					if r == h-1 {
						want = w - 1
					}
					if n := cells(plain(row)); n != want {
						t.Fatalf("%dx%d step %d row %d: %d cells: %q", w, h, step, r, n, plain(row))
					}
				}
				// Walk through everything: into each pane and down its actions.
				if m.inPane && m.act == len(m.item().Actions)-1 {
					m.handle(keyBack)
					m.handle(keyDown)
				} else if m.inPane {
					m.handle(keyDown)
				} else if len(m.item().Actions) > 0 {
					m.handle(keyEnter)
				} else {
					m.handle(keyDown)
				}
			}
		}
	}
}

func TestRenderShowsTheSelection(t *testing.T) {
	m := newModel(mustSpec(t, sample+"focus|workshop:cpu\n"))
	screen := plain(strings.Join(render(m, 80, 25, boxASCII), "\n"))
	for _, want := range []string{"pocketagent 0.1.0", "Secure Boot: on", "> Workshop", "CPU stress test  10 minutes", "Esc back"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen)
		}
	}
	raw := strings.Join(render(m, 80, 25, boxASCII), "\n")
	if !strings.Contains(raw, sgrSel+" CPU stress test") {
		t.Errorf("the selected action is not highlighted")
	}
}

func TestRunDumpAndErrors(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"--dump", "80x25", "-"}, strings.NewReader(sample), &out, &errb); code != 0 {
		t.Fatalf("dump: %d %s", code, errb.String())
	}
	if !strings.Contains(plain(out.String()), "Claude Code") {
		t.Errorf("dump: %s", out.String())
	}
	if code := run([]string{"-"}, strings.NewReader("nonsense\n"), &out, &errb); code != 2 {
		t.Errorf("a bad spec: exit %d", code)
	}
	if code := run([]string{"--dump", "40x10", "-"}, strings.NewReader(sample), &out, &errb); code != 2 {
		t.Errorf("a size below the minimum: exit %d", code)
	}
	if code := run(nil, strings.NewReader(""), &out, &errb); code != 2 {
		t.Errorf("no arguments: exit %d", code)
	}
}

func TestWrapAndClip(t *testing.T) {
	if got := wrap("one two three", 7); strings.Join(got, "|") != "one two|three" {
		t.Errorf("wrap: %q", got)
	}
	if got := wrap("abcdefghij", 4); strings.Join(got, "|") != "abcd|efgh|ij" {
		t.Errorf("wrap a long word: %q", got)
	}
	if got := clip("abcdefghij", 6); got != "abc..." {
		t.Errorf("clip: %q", got)
	}
	if got := clip("ab", 6); got != "ab" {
		t.Errorf("clip short: %q", got)
	}
}

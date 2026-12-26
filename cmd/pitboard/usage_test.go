package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/qawatake/pitboard/internal/report"
)

func TestHelpListsViewerKeys(t *testing.T) {
	var out strings.Builder
	if err := run([]string{"help", "format"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "the viewer's own keys "+report.ViewerKeyList()+")") || strings.Contains(out.String(), "{viewerKeys}") {
		t.Error("help format does not list viewerKeys")
	}
	if !strings.Contains(report.ViewerKeys, "u") {
		t.Error("u (undo) is a viewer key")
	}
}

// oldHook is a hook of older versions (only hook nudge is new).
var oldHook = regexp.MustCompile(`pitboard hook (?:[^n]|n[^u])`)

// -h is what every session reads in full: it stays small, starts with its
// contents and ends with the topics, each of which 'pitboard help' prints.
func TestHelpIsThinAndEndsWithTopics(t *testing.T) {
	if len(usage) > 15000 {
		t.Errorf("-h is %d bytes; keep what only some sessions need in a topic", len(usage))
	}
	if !strings.Contains(usage[:400], "Contents:") {
		t.Error("-h does not start with its contents")
	}
	if !strings.HasSuffix(usage, topicList()) {
		t.Error("-h does not end with the topic list")
	}
	var out strings.Builder
	if err := run([]string{"help"}, &out); err != nil || out.String() != topicList() {
		t.Errorf("help: %v %q", err, out.String())
	}
	for _, tp := range topics {
		if !strings.Contains(usage, "  "+tp.name+" ") {
			t.Errorf("-h does not list %s", tp.name)
		}
		out.Reset()
		err := run([]string{"help", tp.name}, &out)
		if err != nil || !strings.HasPrefix(out.String(), "pitboard help "+tp.name+":") || strings.Contains(out.String(), "{typedHead}") || strings.Contains(out.String(), "{deliveredNote}") || strings.Contains(out.String(), "PITBOARD_SEND") || oldHook.MatchString(out.String()) {
			t.Errorf("help %s: %v %q", tp.name, err, out.String())
		}
	}
	if err := run([]string{"help", "nope"}, &out); err == nil || !strings.Contains(err.Error(), "format changes rows send browser ime") {
		t.Errorf("help nope: %v", err)
	}
}

// What moved out of -h is in its topic.
func TestHelpTopicsHoldWhatMovedOut(t *testing.T) {
	want := map[string][]string{
		"format": {"Option    key", `wait="you"`, "Fold      title (required), id (optional; keeps it open",
			"part names start\n  with a capital letter", "a new at alone does not show a Notice the person hid again",
			"written to make sense\n            without the options", "was removed but", "a line saying you are fixing it"},
		"changes": {"retract thought N", "edit thought N", "unretract thought N", "→ now gone",
			`"AI の番" from their send until you`, "fails 'pitboard check' or is missing", "doing 186 (12m):"},
		"send":    {"pitboard radio -- claude", "pitboard link", "[board] answer to", "half-typed there is sent with it", "selection dialog", "already waiting (pid N)", "about 700 characters", "The person's send was delivered another way"},
		"browser": {"serve --stop", "7482", "serve --forget", "with no key", "same machine are trusted"},
	}
	for name, ws := range want {
		var out strings.Builder
		if err := run([]string{"help", name}, &out); err != nil {
			t.Fatal(err)
		}
		for _, w := range ws {
			if !strings.Contains(out.String(), w) {
				t.Errorf("help %s lacks %q", name, w)
			}
		}
	}
	for _, w := range []string{"selection dialog", "unretract thought N"} {
		if strings.Contains(usage, w) {
			t.Errorf("-h still has %q (it belongs in a topic)", w)
		}
	}
}

// What every session needs stays in -h, in substance.
func TestHelpKeepsWhatEverySessionNeeds(t *testing.T) {
	for _, w := range []string{
		// Editing report.md safely: unique old_string, and what is not unique.
		"Change a row with set, new, ask or rm", `write
    nothing that fails`, "-q: a progress line", `its old_string holding the
    row's id (<Item id="x")`, "then run 'pitboard check'",
		// The commands that end with the problem line (not path or open).
		"Meanwhile 'changes',\n    'settle' and 'wait' end with \"report.md has N problem(s).",
		// Notices.
		"not for ordinary questions",
		// Settling.
		"'settle 9 fixed 5 bugs' settles 9", "two states for one thought are an error",
		"doing 186 (12m):",
		// Answers and links.
		"One answer Item may cover several thoughts", "drop an\n    answer the person replied to",
		"never make a section of them",
		// Lines of 'changes' every session sees.
		`'on fold "TITLE"' on a Fold without`, "unhide: they want to see it",
	} {
		if !strings.Contains(usage, w) {
			t.Errorf("-h lacks %q", w)
		}
	}
	if strings.Contains(usage, "Every other command") {
		t.Error("-h says every other command ends with the problem line (path and open do not)")
	}
	// Every topic in the list says when to read it.
	for _, tp := range topics {
		if !strings.Contains(tp.summary, "read when") {
			t.Errorf("topic %s does not say when to read it: %q", tp.name, tp.summary)
		}
	}
}

// L5: the help says which list lines hide, in an Item too.
func TestHelpSaysItemListsHide(t *testing.T) {
	var out strings.Builder
	if err := run([]string{"help", "format"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"in the contents of an Item, can be hidden", "numbered lines can only take", "change the Item's id"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("help format lacks %q", w)
		}
	}
	if strings.Contains(out.String(), "lists in an Item, can only take comments") {
		t.Error("help format still says lists in an Item only take comments")
	}
	out.Reset()
	if err := run([]string{"help", "changes"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"in ID" follows the title`) {
		t.Error("help changes does not say in ID")
	}
}

func TestHelpTellsOfQuiet(t *testing.T) {
	for topic, ws := range map[string][]string{
		"-h":     {`quiet="y" on a Section or Fold`, `never "For you"`},
		"rows":   {"and quiet", "with or without -q", "until the person has"},
		"format": {"\nQuiet: ", `"For you"`, "Take the mark off, or move the row out"},
	} {
		args := []string{"help", topic}
		if topic == "-h" {
			args = args[1:]
		}
		var out strings.Builder
		if err := run(args, &out); err != nil {
			t.Fatal(err)
		}
		for _, w := range ws {
			if !strings.Contains(out.String(), w) {
				t.Errorf("%s lacks %q", topic, w)
			}
		}
	}
}

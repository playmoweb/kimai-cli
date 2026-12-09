package ui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/playmoweb/kimai-cli/internal/output"
)

func TestConfirm(t *testing.T) {
	for _, test := range []struct {
		response string
		want     bool
	}{
		{"o\n", true}, {"OUI\r\n", true}, {" oui \n", true}, {"y\n", true}, {"YES\n", true},
		{"\n", false}, {"non\n", false}, {"?\n", false}, {"\x03\n", false}, {"\x1b\n", false},
		{"", false}, {"oui", false}, {"oui!\n", false}, {"n\noui\n", false},
	} {
		var out bytes.Buffer
		ok, err := Confirm(strings.NewReader(test.response), &out, "Supprimer #42 ?")
		if err != nil || ok != test.want || out.String() != "Supprimer #42 ? [o/N] " {
			t.Errorf("%q => %v, %v, output %q", test.response, ok, err, out.String())
		}
	}
	failure := errors.New("fail")
	if ok, err := Confirm(iotest.ErrReader(failure), io.Discard, "Action ?"); ok || !errors.Is(err, failure) {
		t.Errorf("error reading confirmation: %v, %v", ok, err)
	}
	if ok, err := Confirm(strings.NewReader("oui\n"), failingWriter{failure}, "Action ?"); ok || !errors.Is(err, failure) {
		t.Errorf("error writing confirmation: %v, %v", ok, err)
	}
}

type failingWriter struct{ err error }

func (f failingWriter) Write([]byte) (int, error) { return 0, f.err }

func update(m selector, msg tea.Msg) selector {
	next, _ := m.Update(msg)
	return next.(selector)
}

func TestSelectorNavigationAndWindow(t *testing.T) {
	labels := make([]string, 30)
	for i := range labels {
		labels[i] = fmt.Sprintf("Projet #%02d", i+1)
	}
	m := newSelector("Choisir", labels)
	if m.Init() != nil {
		t.Fatal("unexpected startup command")
	}
	m = update(m, tea.WindowSizeMsg{Width: 52, Height: 5})
	for _, test := range []struct {
		key    rune
		cursor int
		first  int
	}{
		{tea.KeyUp, 0, 0}, {tea.KeyDown, 1, 0}, {'j', 2, 0}, {tea.KeyDown, 3, 1},
		{tea.KeyPgDown, 6, 4}, {tea.KeyPgUp, 3, 3}, {'k', 2, 2},
		{tea.KeyEnd, 29, 27}, {tea.KeyDown, 29, 27}, {tea.KeyHome, 0, 0},
	} {
		m = update(m, tea.KeyPressMsg{Code: test.key})
		raw := ansi.Strip(m.View().Content)
		if m.first != test.first || m.cursor != test.cursor || !strings.Contains(raw, "❯ "+labels[test.cursor]) || strings.Count(raw, "\n") != 4 {
			t.Fatalf("key %q: cursor %d, first %d, screen %q", test.key, m.cursor, m.first, raw)
		}
	}
	m = update(m, tea.KeyPressMsg{Code: tea.KeyEnd})
	m = update(m, tea.WindowSizeMsg{Width: 40, Height: 25})
	if m.first != 20 || m.cursor != 29 || !strings.Contains(ansi.Strip(m.View().Content), "30/30") {
		t.Fatalf("resize lost selection: %+v", m)
	}
	m = update(m, tea.WindowSizeMsg{Width: 15, Height: 3})
	if m.first != 29 || m.cursor != 29 {
		t.Errorf("narrow window: %+v", m)
	}
	final, quit := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if quit == nil || !final.(selector).selected || !final.(selector).done || final.(selector).cursor != 29 || final.View().Content != "" {
		t.Errorf("did not confirm last item: %+v", final)
	}
}

func TestCancelCannotBeOverriddenByQueuedEnter(t *testing.T) {
	for _, msg := range []tea.KeyPressMsg{{Code: tea.KeyEsc}, {Code: 'c', Mod: tea.ModCtrl}, {Code: 'd', Mod: tea.ModCtrl}, {Code: 'q'}} {
		m := newSelector("Choisir", []string{"Alpha", "Beta"})
		next, quit := m.Update(msg)
		if quit == nil {
			t.Fatalf("%v did not quit", msg)
		}
		m = update(next.(selector), tea.KeyPressMsg{Code: tea.KeyEnter})
		if !m.done || m.selected {
			t.Fatalf("cancelled selection was accepted after %v", msg)
		}
	}
	if idx, err := Select(strings.NewReader(""), io.Discard, "empty", nil); idx != -1 || output.AsError(err).Code != "not_found" {
		t.Fatalf("empty list: %d %v", idx, err)
	}
}

func TestStripUnsafeLabelsAndFitTerminal(t *testing.T) {
	input := "\x1b[2J\x1b[31mDév\x1b[0m\x1b]0;Danger\x07\n\r\t\u202e#42\u2028X\u2029"
	labels := []string{input, "\x1b[0m", "日本語✓ " + strings.Repeat("Dév", 35)}
	m := newSelector(input, labels)
	if labels[0] != input {
		t.Fatal("mutated caller labels")
	}
	for _, s := range []string{m.title, m.labels[0]} {
		if !strings.Contains(s, "Dév") || strings.ContainsAny(s, "\x1b\a\n\r\t\u202e\u2028\u2029") || strings.Contains(s, "Danger") {
			t.Errorf("unsafe title or label %q", s)
		}
	}
	if m.labels[1] == "" {
		t.Fatal("unreadable blank entry")
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 24, Height: 5}, {Width: 8, Height: 2}, {Width: 1, Height: 1}} {
		m = update(m, size)
		m = update(m, tea.KeyPressMsg{Code: tea.KeyEnd})
		lines := strings.Split(m.View().Content, "\n")
		if len(lines) > size.Height {
			t.Errorf("too many lines: %q", lines)
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > size.Width {
				t.Errorf("overflow %d: %q", size.Width, line)
			}
		}
	}
	var out bytes.Buffer
	_, _ = Confirm(strings.NewReader("\n"), &out, input)
	if strings.ContainsAny(out.String(), "\x1b\r\n\u202e") {
		t.Errorf("unsafe prompt: %q", out.String())
	}
}

func TestSelectUsesSuppliedIO(t *testing.T) {
	var out bytes.Buffer
	index, err := Select(strings.NewReader("\x1b[B\r"), &out, "Choisir", []string{"Alpha", "Bravo"})
	if err != nil || index != 1 {
		t.Fatalf("Select returned %d and %v", index, err)
	}
	index, err = Select(strings.NewReader("q"), &out, "Choisir", []string{"Alpha", "Bravo"})
	if index != -1 || err == nil || output.AsError(err).Code != "cancelled" {
		t.Fatalf("cancel returned %d and %v", index, err)
	}
}

func TestSelectorShowsProjectDatesOnResize(t *testing.T) {
	const dates = "01/03/2026 → 30/11/2026 · Dépassée de 9 j"
	longName := "#42  Acme · " + strings.Repeat("Développement ", 3) + "mobile"
	m := newSelector("Projet", []string{"#1  Court", "#2  Second", longName}, "Aujourd’hui", "Dans 3 j", "\x1b[2J\u202e"+dates+"\n")
	m = update(m, tea.KeyPressMsg{Code: tea.KeyEnd})
	for _, size := range []tea.WindowSizeMsg{
		{Width: 130, Height: 6}, {Width: 52, Height: 5}, {Width: 28, Height: 5},
		{Width: 10, Height: 2}, {Width: 1, Height: 1}, {Width: 130, Height: 6},
	} {
		m = update(m, size)
		raw := ansi.Strip(m.View().Content)
		lines := strings.Split(raw, "\n")
		if m.cursor != 2 || len(lines) > size.Height || strings.ContainsAny(raw, "\u202e\r") {
			t.Fatalf("bad layout or lost selection at %+v: %q", size, raw)
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > size.Width {
				t.Errorf("width %d exceeded by %q", size.Width, line)
			}
		}
		switch size.Width {
		case 130:
			if !strings.Contains(raw, "❯ "+longName+" · "+dates) {
				t.Errorf("expected inline details: %q", raw)
			}
		case 52, 28:
			if !strings.Contains(raw, "❯ #42") || !strings.Contains(raw, "\n  01/03/2026") || !strings.Contains(strings.Join(strings.Fields(raw), " "), dates) {
				t.Errorf("dates lost under long name: %q", raw)
			}
		}
	}
	m = update(m, tea.WindowSizeMsg{Width: 52, Height: 4})
	m = update(m, tea.KeyPressMsg{Code: tea.KeyUp})
	raw := ansi.Strip(m.View().Content)
	if m.cursor != 1 || !strings.Contains(raw, "❯ #2  Second · Dans 3 j") || strings.Contains(raw, "30/11/2026") {
		t.Errorf("wrong details after moving selection: %q", raw)
	}
}

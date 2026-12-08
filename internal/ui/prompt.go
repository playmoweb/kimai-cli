// Package ui contains the terminal-only interactions. Callers must decide
// whether interaction is allowed before entering a prompt.
package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/playmoweb/kimai-cli/internal/output"
)

// Keep remote labels on one row and strip terminal commands and bidirectional
// overrides so a name cannot inject another option or reorder its identifier.
func clean(s string) string {
	s = output.Clean(ansi.Strip(s))
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s))
}

// Confirm requires an explicit positive response followed by Enter. An empty
// line, unknown answer or interrupted input must never authorize an action.
func Confirm(in io.Reader, out io.Writer, question string) (bool, error) {
	if _, err := fmt.Fprintf(out, "%s [o/N] ", clean(question)); err != nil {
		return false, err
	}
	answer, err := bufio.NewReader(in).ReadString('\n')
	if errors.Is(err, io.EOF) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "o", "oui", "y", "yes":
		return true, nil
	default:
		return false, nil
	}
}

// Select returns the zero-based index in the original slice, or -1 on error.
func Select(in io.Reader, out io.Writer, title string, labels []string) (int, error) {
	if len(labels) == 0 {
		return -1, output.Fail("not_found", "Aucun choix disponible.", "")
	}
	program := tea.NewProgram(newSelector(title, labels), tea.WithInput(in), tea.WithOutput(out))
	final, err := program.Run()
	if err != nil && !errors.Is(err, tea.ErrInterrupted) {
		return -1, err
	}
	if m, ok := final.(selector); ok && err == nil && m.selected {
		return m.cursor, nil
	}
	return -1, output.Fail("cancelled", "Sélection annulée.", "")
}

type selector struct {
	title          string
	labels         []string
	cursor, first  int
	width, height  int
	done, selected bool
}

func newSelector(title string, labels []string) selector {
	m := selector{title: clean(title), labels: make([]string, len(labels)), width: 80, height: 12}
	for n, label := range labels {
		m.labels[n] = clean(label)
		if m.labels[n] == "" {
			m.labels[n] = fmt.Sprintf("Option %d sans libellé", n+1)
		}
	}
	return m
}

func (selector) Init() tea.Cmd { return nil }

func (m selector) rows() int {
	return min(len(m.labels), 10, max(1, m.height-2))
}

func (m selector) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = max(1, msg.Width), max(1, msg.Height)
	case tea.KeyPressMsg:
		switch msg.Keystroke() {
		case "esc", "ctrl+c", "ctrl+d", "q":
			m.done = true
			return m, tea.Quit
		case "enter", "ctrl+j":
			m.done, m.selected = true, true
			return m, tea.Quit
		case "up", "k":
			m.cursor--
		case "down", "j":
			m.cursor++
		case "pgup":
			m.cursor -= m.rows()
		case "pgdown":
			m.cursor += m.rows()
		case "home":
			m.cursor = 0
		case "end":
			m.cursor = len(m.labels) - 1
		}
	}
	m.cursor = min(max(0, m.cursor), len(m.labels)-1)
	// Keep the cursor visible both while navigating and after a resize.
	m.first = min(m.first, m.cursor, len(m.labels)-m.rows())
	m.first = max(m.first, m.cursor-m.rows()+1)
	return m, nil
}

func (m selector) View() tea.View {
	if m.done {
		return tea.NewView("")
	}
	emphasis := lipgloss.NewStyle().Bold(true)
	clip := func(s string) string { return ansi.Truncate(s, m.width, "…") }
	var rows []string
	if m.height >= 2 {
		rows = append(rows, emphasis.Render(clip(m.title)))
	}
	for i := m.first; i < m.first+m.rows(); i++ {
		if i == m.cursor {
			rows = append(rows, emphasis.Render(clip("❯ "+m.labels[i])))
		} else {
			rows = append(rows, clip("  "+m.labels[i]))
		}
	}
	if m.height >= 3 {
		help := fmt.Sprintf("%d/%d  ↑↓ Naviguer  Entrée Choisir  Échap Annuler", m.cursor+1, len(m.labels))
		if ansi.StringWidth(help) > m.width {
			help = fmt.Sprintf("%d/%d  ↑↓  Entrée  Échap", m.cursor+1, len(m.labels))
		}
		rows = append(rows, clip(help))
	}
	return tea.NewView(strings.Join(rows, "\n"))
}

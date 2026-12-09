// Package ui contains the terminal-only interactions. Callers must decide
// whether interaction is allowed before entering a prompt.
package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/playmoweb/kimai-cli/internal/output"
)

// Keep remote labels on one row and strip terminal commands and bidirectional
// overrides so a name cannot inject another option or reorder its identifier.
func clean(s string) string {
	return strings.TrimSpace(output.Clean(ansi.Strip(s)))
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
// Optional details correspond to the labels in the same order.
func Select(in io.Reader, out io.Writer, title string, labels []string, details ...string) (int, error) {
	if len(labels) == 0 {
		return -1, output.Fail("not_found", "Aucun choix disponible.", "")
	}
	program := tea.NewProgram(newSelector(title, labels, details...), tea.WithInput(in), tea.WithOutput(out))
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
	title           string
	labels, details []string
	cursor, first   int
	width, height   int
	done, selected  bool
}

func newSelector(title string, labels []string, details ...string) selector {
	m := selector{title: clean(title), labels: make([]string, len(labels)), width: 80, height: 12}
	for _, detail := range details {
		m.details = append(m.details, clean(detail))
	}
	for n, label := range labels {
		m.labels[n] = clean(label)
		if m.labels[n] == "" {
			m.labels[n] = fmt.Sprintf("Option %d sans libellé", n+1)
		}
	}
	return m
}

func (selector) Init() tea.Cmd { return nil }

// Keep short options on one line. For long names, show the selected option's
// details below it rather than truncating the dates at the edge of the screen.
func (m selector) option(i int) (label, detail string) {
	label = m.labels[i]
	if i >= len(m.details) || m.details[i] == "" {
		return label, ""
	}
	full := label + " · " + m.details[i]
	if ansi.StringWidth(full)+2 <= m.width {
		return full, ""
	}
	return label, m.details[i]
}

func (m selector) detailLines() []string {
	if len(m.details) == 0 || m.height < 2 || m.width < 3 {
		return nil
	}
	_, detail := m.option(m.cursor)
	if detail == "" {
		return nil
	}
	lines := strings.Split(ansi.Wrap(detail, m.width-2, ""), "\n")
	return lines[:min(len(lines), m.height-1)]
}

func (m selector) rows() int {
	return min(len(m.labels), 10, max(1, m.height-2-len(m.detailLines())))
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
	rows := m.rows()
	m.first = min(m.first, m.cursor, len(m.labels)-rows)
	m.first = max(m.first, m.cursor-rows+1)
	return m, nil
}

func (m selector) View() tea.View {
	if m.done {
		return tea.NewView("")
	}
	emphasis := lipgloss.NewStyle().Bold(true)
	clip := func(s string) string { return ansi.Truncate(s, m.width, "…") }
	var rows []string
	details := m.detailLines()
	if m.height-len(details) >= 2 {
		rows = append(rows, emphasis.Render(clip(m.title)))
	}
	end := m.first + m.rows()
	for i := m.first; i < end; i++ {
		label, _ := m.option(i)
		if i == m.cursor {
			rows = append(rows, emphasis.Render(clip("❯ "+label)))
			for _, line := range details {
				rows = append(rows, clip("  "+line))
			}
		} else {
			rows = append(rows, clip("  "+label))
		}
	}
	if m.height-len(details) >= 3 {
		help := fmt.Sprintf("%d/%d  ↑↓ Naviguer  Entrée Choisir  Échap Annuler", m.cursor+1, len(m.labels))
		if ansi.StringWidth(help) > m.width {
			help = fmt.Sprintf("%d/%d  ↑↓  Entrée  Échap", m.cursor+1, len(m.labels))
		}
		rows = append(rows, clip(help))
	}
	return tea.NewView(strings.Join(rows, "\n"))
}

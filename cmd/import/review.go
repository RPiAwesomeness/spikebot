package main

import (
	"fmt"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var title = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
var selected = lipgloss.NewStyle().Reverse(true)
var warning = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))

func safe(value string) string {
	var out strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			fmt.Fprintf(&out, "\\u%04x", r)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func (p plan) summary() string {
	var guests, playing, signed int
	for _, player := range p.players {
		if player.guest() {
			guests++
		}
		if player.playing {
			playing++
		}
		if player.signed {
			signed++
		}
	}
	event := "Event " + p.event
	if p.event == "" {
		event = "Warning: no -event; playing list skipped"
	}
	action := "New import"
	inserts := 1 + len(p.players) + signed + playing
	if p.event != "" {
		inserts++
	}
	if p.retry {
		action = "Exact retry"
		inserts = 0
	}
	return fmt.Sprintf("%s · %d inserts\nSource   %s\nDatabase %s\nGuild %s · %s\n%s\n%d players · %d guests · %d playing · %d undated · Signatures required %t",
		action, inserts, safe(p.source), safe(p.db), p.guild, safe(p.zone), event, len(p.players), guests, playing, signed, p.required)
}

func (p player) columns() []string {
	kind, skill, signature, playing := "Member", "Undefined", "Never", "No"
	if p.guest() {
		kind = "Guest"
	}
	if p.rating() != nil {
		skill = fmt.Sprint(p.rating())
		if p.skill != p.rating() {
			skill += " *"
		}
	}
	if p.signed {
		signature = "Undated · review"
	}
	if p.playing {
		playing = "Yes"
	}
	return []string{safe(p.name), p.id, kind, skill, signature, playing}
}

func (p player) fullColumns() []string {
	cols := p.columns()
	if p.skill != -1 && p.skill != p.rating() {
		cols[3] = fmt.Sprintf("%d → %d (clamped)", p.skill, p.rating())
	}
	return cols
}

func (p player) detail() string {
	cols := p.fullColumns()
	return fmt.Sprintf("Name       %s\nLegacy ID  %s\nType       %s\nSkill      %s\nSignature  %s\nPlaying    %s", cols[0], cols[1], cols[2], cols[3], cols[4], cols[5])
}

func (p plan) plain() string {
	var out strings.Builder
	out.WriteString(p.summary())
	out.WriteString("\n\nName | Legacy ID | Type | Skill | Signature | Playing")
	for _, player := range p.players {
		cols := player.fullColumns()
		out.WriteString("\n" + strings.Join(cols, " | "))
	}
	return out.String()
}

type review struct {
	plan
	width, height, cursor, scroll int
	seen                          map[string]bool
	detail, confirm, approved     bool
}

func (m review) Init() tea.Cmd { return nil }

func (m review) pageSize() int {
	if m.width < 80 {
		return max(1, (m.height-10)/3)
	}
	return max(1, m.height-10)
}

func (m review) ready() bool {
	return m.width >= 40 && m.height >= 14 && len(m.seen) == len(m.players)
}

func (m review) visit() {
	if m.width < 40 || m.height < 14 || m.detail || m.confirm {
		return
	}
	size := m.pageSize()
	start := m.cursor / size * size
	for _, p := range m.players[start:min(start+size, len(m.players))] {
		m.seen[p.id] = true
	}
}

func (m review) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch key := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = key.Width, key.Height
		m.visit()
	case tea.KeyMsg:
		k := key.String()
		if k == "q" || k == "ctrl+c" {
			return m, tea.Quit
		}
		if m.width < 40 || m.height < 14 {
			return m, nil
		}
		if m.confirm || m.detail {
			switch k {
			case "esc", "enter":
				m.confirm, m.detail = false, false
				m.visit()
			case "y":
				if m.confirm && m.ready() {
					m.approved = true
					return m, tea.Quit
				}
			case "up":
				m.scroll = max(0, m.scroll-1)
			case "down":
				m.scroll++
			}
			return m, nil
		}
		switch k {
		case "up":
			m.cursor = max(0, m.cursor-1)
		case "down":
			m.cursor = min(len(m.players)-1, m.cursor+1)
		case "left", "pgup":
			m.cursor = max(0, m.cursor-m.pageSize())
		case "right", "pgdown":
			m.cursor = min(len(m.players)-1, m.cursor+m.pageSize())
		case "enter":
			m.detail = len(m.players) > 0
			m.scroll = 0
		case "a":
			m.confirm = m.ready()
			m.scroll = 0
		}
		m.cursor = max(0, m.cursor)
		m.visit()
	}
	return m, nil
}

func (m review) panel(body, footer string) string {
	lines := strings.Split(ansi.Wrap(body, m.width, ""), "\n")
	count := m.height - 2
	start := min(m.scroll, max(0, len(lines)-count))
	return strings.Join(lines[start:min(len(lines), start+count)], "\n") + "\n" + footer
}

func (m review) View() string {
	if m.width < 40 || m.height < 14 {
		return "Resize to 40 × 14 or larger. q quits."
	}
	if m.confirm {
		return m.panel(m.summary()+"\n\nApprove this import?", "y confirm · Esc back · ↑↓ scroll")
	}
	if m.detail {
		return m.panel(m.players[m.cursor].detail(), "Esc back · ↑↓ scroll")
	}
	size := m.pageSize()
	start := m.cursor / size * size
	pages := max(1, (len(m.players)+size-1)/size)
	var lines []string
	for _, line := range strings.Split(m.summary(), "\n") {
		lines = append(lines, ansi.Truncate(line, m.width, "…"))
	}
	lines[0] = title.Render(lines[0])
	if m.event == "" {
		lines[4] = warning.Render(lines[4])
	}
	header := []string{"Name", "Legacy ID", "Type", "Skill", "Signature", "Playing"}
	if m.width >= 80 {
		lines = append(lines, title.Render(m.table(header)))
	} else {
		lines = append(lines, title.Render("Name · Legacy ID · Player details"))
	}
	for i := start; i < min(start+size, len(m.players)); i++ {
		p := m.players[i]
		cols := p.columns()
		var row string
		if m.width < 80 {
			row = ansi.Truncate(cols[0], m.width, "…") + "\n" + cols[1] + " · " + cols[2] + "\n" + cols[3] + " · " + cols[4] + " · Play " + cols[5]
		} else {
			row = m.table(cols)
		}
		if i == m.cursor {
			row = selected.Render(row)
		} else if p.signed || strings.HasSuffix(cols[3], "*") {
			row = warning.Render(row)
		}
		lines = append(lines, row)
	}
	lines = append(lines, fmt.Sprintf("Page %d/%d · %d/%d reviewed", start/size+1, pages, len(m.seen), len(m.players)))
	action := "Visit all pages to approve"
	if m.ready() {
		action = "a approve"
	}
	lines = append(lines, "↑↓ row · ←→ page · Enter details", action+" · q quit")
	return strings.Join(lines, "\n")
}

func (m review) table(cols []string) string {
	widths := []int{m.width - 67, 21, 7, 10, 17, 7}
	var cells []string
	for i, col := range cols {
		text := ansi.Truncate(col, widths[i], "…")
		cells = append(cells, text+strings.Repeat(" ", max(0, widths[i]-lipgloss.Width(text))))
	}
	return strings.Join(cells, " ")
}

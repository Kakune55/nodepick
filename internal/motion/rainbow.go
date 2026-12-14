package motion

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
)

const FrameInterval = 40 * time.Millisecond

var palette = sync.OnceValue(func() []string {
	cells := make([]string, 96)
	for i := range cells {
		phase := 2 * math.Pi * float64(i) / float64(len(cells))
		channel := func(offset float64) int { return int(163 + 92*math.Cos(phase-offset)) }
		color := fmt.Sprintf("#%02x%02x%02x", channel(0), channel(2*math.Pi/3), channel(4*math.Pi/3))
		cells[i] = lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render("━")
	}
	return cells
})

// Rainbow anchors the gradient to the full track so progress never shifts existing colors.
func Rainbow(width, filled, frame int) string {
	cells := palette()
	phase := len(cells) - frame%len(cells)
	var b strings.Builder
	for i := 0; i < filled; i++ {
		b.WriteString(cells[(phase+i*len(cells)/width)%len(cells)])
	}
	return b.String()
}

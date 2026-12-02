package tui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/grubless/grubless-cli/internal/jsstr"
	"github.com/grubless/grubless-cli/internal/timerange"
)

// Click is what a left click at column x, row y (both from 1) means on the
// screen Render draws for s, as keys Reduce already understands: a tab's
// number, [ or ] to reach a range, i for the fiat switch, or "select" for a
// list row. Nothing for a click on nothing.
//
// Pure, and measured against the very frame Render draws — a label is
// found where it was painted, not where arithmetic expects it — so a
// layout change can't leave clicks landing on the wrong thing.
func Click(s State, width, height, x, y int) []Key {
	// Help is modal: any key dismisses it.
	if s.ShowHelp {
		return []Key{{Name: "escape"}}
	}
	col, row := x-1, y-1
	frame := Render(s, width, height)
	if row < 0 || row >= len(frame) || col < 0 {
		return nil
	}
	line := StripAnsi(frame[row])

	if s.SelectedEntity == nil {
		return listRowClick(s, row, len(s.Entities), ViewportRows(height))
	}
	if s.Filter != nil || s.Detail {
		return nil
	}

	switch {
	case row == 1:
		labels := make([]string, len(Tabs))
		for i, tab := range Tabs {
			labels[i] = strconv.Itoa(i+1) + " " + TabLabel[tab]
		}
		if i := labelAt(line, labels, col); i >= 0 {
			return []Key{{Name: strconv.Itoa(i + 1)}}
		}
		return nil

	case s.Tab == "chart":
		// The portfolio card's range control: its segments, and the fiat
		// switch beside them.
		labels := make([]string, len(timerange.Keys))
		for i, r := range timerange.Keys {
			labels[i] = timerange.Label[r]
		}
		if i := labelAt(line, labels, col); i >= 0 && strings.Contains(line, "[ ]") {
			delta := i - slices.Index(timerange.Keys, s.Range)
			step := "]"
			if delta < 0 {
				step, delta = "[", -delta
			}
			keys := make([]Key, delta)
			for k := range keys {
				keys[k] = Key{Name: step}
			}
			return keys
		}
		if at := strings.Index(line, "i fiat "); at >= 0 && strings.Contains(line, "[ ]") {
			start := jsstr.Len(line[:at])
			if col >= start && col < start+len("i fiat out") {
				return []Key{{Name: "i"}}
			}
		}
		return nil
	}
	if s.Loading {
		return nil
	}
	return listRowClick(s, row, RowCount(s), ViewportRows(height))
}

// listRowFirst is the screen row of a list's first item, on the picker and
// on a tab alike: two lines of heading, the card's top border, and its
// column header.
const listRowFirst = 4

func listRowClick(s State, row, count, viewportRows int) []Key {
	offset := row - listRowFirst
	if offset < 0 || offset >= viewportRows {
		return nil
	}
	if index := s.Offset + offset; index < count {
		return []Key{{Name: "select", Row: index}}
	}
	return nil
}

// labelAt is which of labels, drawn in order as " label " segments, covers
// column col of line; -1 for none.
func labelAt(line string, labels []string, col int) int {
	from := 0
	for i, label := range labels {
		at := strings.Index(line[from:], " "+label+" ")
		if at < 0 {
			return -1
		}
		at += from
		start := jsstr.Len(line[:at])
		end := start + jsstr.Len(label) + 2
		if col >= start && col < end {
			return i
		}
		from = at + len(label) + 2
	}
	return -1
}

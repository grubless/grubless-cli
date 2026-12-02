package tui

import (
	"strings"
	"testing"

	"github.com/grubless/grubless-cli/internal/api"
	"github.com/grubless/grubless-cli/internal/output"
)

func TestDecodeMouse(t *testing.T) {
	keys := DecodeKeys("\x1b[<0;12;3M\x1b[<0;12;3m\x1b[<64;1;1M\x1b[<65;1;1M\x1b[<2;5;5Mj")
	want := []Key{{Name: "click", X: 12, Y: 3}, {Name: "wheelup", X: 1, Y: 1}, {Name: "wheeldown", X: 1, Y: 1}, {Name: "j"}}
	if len(keys) != len(want) {
		t.Fatalf("DecodeKeys = %+v", keys)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Errorf("key %d = %+v, want %+v (releases and other buttons are consumed, not typed)", i, keys[i], want[i])
		}
	}
}

// clickOn finds text on the rendered screen and clicks its first column.
func clickOn(t *testing.T, st State, width, height int, text string) []Key {
	t.Helper()
	for y, line := range Render(st, width, height) {
		plain := StripAnsi(line)
		if at := strings.Index(plain, text); at >= 0 {
			return Click(st, width, height, VisibleWidth(plain[:at])+1, y+1)
		}
	}
	t.Fatalf("%q not on screen", text)
	return nil
}

func apply(st State, keys []Key) State {
	for _, k := range keys {
		st, _ = Reduce(st, k, ViewportRows(24))
	}
	return st
}

func TestClickTabs(t *testing.T) {
	for _, theme := range Themes {
		st := opened(func(st *State) { st.Theme = theme })
		if got := apply(st, clickOn(t, st, 120, 24, "6 Transactions")); got.Tab != "transactions" {
			t.Errorf("%s: clicking a tab should switch to it, got %s", theme, got.Tab)
		}
		if got := apply(st, clickOn(t, st, 120, 24, "Overview")); got.Tab != "chart" {
			t.Errorf("%s: clicking the label's text, not just its number, should work", theme)
		}
	}
}

func TestClickRangeAndFiat(t *testing.T) {
	st := opened(func(st *State) { st.Tab = "chart"; st.Loading = false })
	if got := apply(st, clickOn(t, st, 100, 30, " 1W ")); got.Range != "1w" {
		t.Errorf("clicking 1W should select it, got %s", got.Range)
	}
	if got := apply(st, clickOn(t, st, 100, 30, " ALL ")); got.Range != "all" {
		t.Errorf("clicking ALL should select it, got %s", got.Range)
	}
	if !apply(st, clickOn(t, st, 100, 30, "i fiat out")).IncludeFiat {
		t.Error("clicking the fiat switch should toggle it")
	}
}

func TestClickRows(t *testing.T) {
	// The picker: click selects, a second click opens.
	st := withEntities(3)
	st = apply(st, clickOn(t, st, 100, 24, st.Entities[2].Name))
	if st.EntityIndex != 2 || st.SelectedEntity != nil {
		t.Fatalf("a click should select the row, not open it: %+v", st.EntityIndex)
	}
	st = apply(st, clickOn(t, st, 100, 24, st.Entities[2].Name))
	if st.SelectedEntity == nil || st.SelectedEntity.ID != st.Entities[2].ID {
		t.Error("clicking the selected entity should open it")
	}

	// A transaction: the same, opening its detail.
	tx := onTransactions(5, false)
	tx.Loading = false
	tx.Data.Transactions[3].EventType = "staking_reward"
	tx = apply(tx, clickOn(t, tx, 160, 24, "staking_reward"))
	if tx.Cursor != 3 || tx.Detail {
		t.Fatalf("click should move the cursor to row 3, got %d", tx.Cursor)
	}
	if tx = apply(tx, clickOn(t, tx, 160, 24, "staking_reward")); !tx.Detail {
		t.Error("clicking the selected transaction should open it")
	}

	// Below the last row: nothing.
	if keys := Click(onTransactions(2, false), 160, 24, 5, 20); len(keys) != 0 {
		t.Errorf("a click below the list should do nothing, got %+v", keys)
	}
}

func TestClickDismissesHelp(t *testing.T) {
	st := opened(func(st *State) { st.ShowHelp = true })
	if apply(st, Click(st, 100, 24, 10, 10)).ShowHelp {
		t.Error("a click should dismiss help, as any key does")
	}
}

func TestHoldingsUnrealised(t *testing.T) {
	st := opened(func(st *State) {
		st.Loading = false
		st.Data.Holdings = []api.Holding{
			{Symbol: "SOL", Quantity: s("10"), Value: s("2000"), CostBasis: s("1600"), UnrealizedPL: s("400")},
			{Symbol: "ETH", Quantity: s("1"), Value: s("3000"), CostBasis: s("4000"), UnrealizedPL: s("-1000")},
			{Symbol: "USD", Quantity: s("5"), Value: s("5")},
		}
		st.Cursor = 2
	})
	p := paletteOf(st)

	_, wide := holdingsTab(st, 120)
	if !strings.Contains(wide[0], p.green+"SOL") || !strings.Contains(StripAnsi(wide[0]), "+400.00 (+25.0%)") {
		t.Errorf("a holding in gain: green, with its gain and percentage: %q", wide[0])
	}
	if !strings.Contains(wide[1], p.red+"ETH") || !strings.Contains(StripAnsi(wide[1]), "-1,000.00 (-25.0%)") {
		t.Errorf("a holding at a loss: red: %q", wide[1])
	}
	if strings.Contains(wide[2], p.green) || strings.Contains(wide[2], p.red) || !strings.Contains(wide[2], "—") {
		t.Errorf("no figure: uncoloured, with a dash: %q", wide[2])
	}

	_, mid := holdingsTab(st, 95)
	if strings.Contains(mid[0], "%") || !strings.Contains(mid[0], "+400.00") {
		t.Errorf("on a 100-column terminal, the figure without its percentage: %q", mid[0])
	}
	header, narrow := holdingsTab(st, 75)
	if strings.Contains(header, "UNREALISED") || !strings.Contains(narrow[0], p.green+"SOL") {
		t.Error("on 80 columns, no column — but the asset is still coloured")
	}
	for _, line := range Render(st, 80, 24) {
		if VisibleWidth(line) > 80 {
			t.Errorf("line wider than 80: %q", StripAnsi(line))
		}
	}
}

func TestPercent(t *testing.T) {
	for _, c := range [][3]string{{"400", "1600", "+25.0%"}, {"-1", "3", "-33.3%"}, {"0", "5", "0.0%"}, {"1", "0", ""}, {"0.0001", "1000", "0.0%"}} {
		if got := output.Percent(&c[0], &c[1]); got != c[2] {
			t.Errorf("Percent(%s, %s) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

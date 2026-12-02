package output

import "math/big"

// SumDecimals adds decimal strings exactly — the gain/loss across a
// transaction's legs, say — and returns nil when there was nothing to add,
// so the caller can show "—" rather than a confident zero.
//
// big.Rat, not float64: these are Postgres numerics, and a sum of doubles is
// how a total ends up a cent away from the figures it's the total of.
// Anything that doesn't parse is skipped rather than guessed at.
func SumDecimals(values ...*string) *string {
	sum := new(big.Rat)
	any := false
	for _, v := range values {
		if v == nil || *v == "" {
			continue
		}
		r, ok := new(big.Rat).SetString(*v)
		if !ok {
			continue
		}
		sum.Add(sum, r)
		any = true
	}
	if !any {
		return nil
	}
	// Exact as a terminating decimal for any sum of decimal inputs; 30
	// places is beyond the 24 the API sends, and Money rounds from there.
	s := sum.FloatString(30)
	return &s
}

// Percent is part as a signed share of whole, to one decimal place:
// "+12.3%". Exact, in big.Rat; "" when either is missing or whole isn't
// positive, where a percentage would mean nothing.
func Percent(part, whole *string) string {
	if part == nil || whole == nil {
		return ""
	}
	p, ok1 := new(big.Rat).SetString(*part)
	w, ok2 := new(big.Rat).SetString(*whole)
	if !ok1 || !ok2 || w.Sign() <= 0 {
		return ""
	}
	pct := new(big.Rat).Mul(new(big.Rat).Quo(p, w), big.NewRat(100, 1))
	text := pct.FloatString(1)
	switch {
	case text == "0.0" || text == "-0.0":
		return "0.0%"
	case pct.Sign() > 0:
		return "+" + text + "%"
	}
	return text + "%"
}

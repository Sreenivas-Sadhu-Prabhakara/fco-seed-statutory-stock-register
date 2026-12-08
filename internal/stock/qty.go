package stock

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Qty is a stock quantity held exactly, in thousandths of the product's unit.
// A register is added up line after line for years; a binary float would let
// "0.1 tonne" drift, and a closing balance that is off by a gram is still a
// closing balance that does not tie.
//
// It travels as a decimal string ("12.5") in JSON so that nothing between the
// file and the page turns it into a float.
type Qty int64

// Paise is money in whole paise.
type Paise int64

const qtyScale = 1000

// ParseQty reads a quantity of up to three decimal places. Negative quantities
// are refused here; the transaction type carries the direction.
func ParseQty(raw string) (Qty, error) {
	n, err := parseFixed(raw, 3)
	if err != nil {
		return 0, fmt.Errorf("quantity %q: %w", raw, err)
	}
	return Qty(n), nil
}

// ParsePaise reads a rupee amount of up to two decimal places, "266.50".
func ParsePaise(raw string) (Paise, error) {
	n, err := parseFixed(raw, 2)
	if err != nil {
		return 0, fmt.Errorf("amount %q: %w", raw, err)
	}
	return Paise(n), nil
}

// parseFixed parses a non-negative decimal into an integer scaled by
// 10^places, refusing anything it would have to round.
func parseFixed(raw string, places int) (int64, error) {
	s := strings.TrimSpace(strings.ReplaceAll(raw, ",", ""))
	if s == "" {
		return 0, nil
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("cannot be negative")
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if hasDot && frac == "" {
		frac = "0"
	}
	if whole == "" {
		whole = "0"
	}
	if len(frac) > places {
		return 0, fmt.Errorf("at most %d decimal places", places)
	}
	for _, part := range []string{whole, frac} {
		for _, c := range part {
			if c < '0' || c > '9' {
				return 0, fmt.Errorf("not a number")
			}
		}
	}
	frac += strings.Repeat("0", places-len(frac))
	if len(whole) > 12 {
		return 0, fmt.Errorf("too large")
	}
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("not a number")
	}
	return n, nil
}

func formatFixed(n int64, places int, trim bool) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	scale := int64(1)
	for i := 0; i < places; i++ {
		scale *= 10
	}
	frac := fmt.Sprintf("%0*d", places, n%scale)
	if trim {
		frac = strings.TrimRight(frac, "0")
	}
	if frac == "" {
		return sign + strconv.FormatInt(n/scale, 10)
	}
	return sign + strconv.FormatInt(n/scale, 10) + "." + frac
}

// String is the quantity as the register prints it: "12.5", "40", "-3".
func (q Qty) String() string { return formatFixed(int64(q), 3, true) }

// String is the amount in rupees with two decimals: "266.50".
func (p Paise) String() string { return formatFixed(int64(p), 2, false) }

// Times prices a quantity at a per-unit rate, rounding half a paisa up.
func (p Paise) Times(q Qty) Paise {
	n := int64(p) * int64(q)
	if n >= 0 {
		return Paise((n + qtyScale/2) / qtyScale)
	}
	return Paise((n - qtyScale/2) / qtyScale)
}

func (q Qty) MarshalJSON() ([]byte, error) { return json.Marshal(q.String()) }

func (q *Qty) UnmarshalJSON(b []byte) error {
	s, err := jsonNumberish(b)
	if err != nil {
		return err
	}
	neg := strings.HasPrefix(s, "-")
	v, err := ParseQty(strings.TrimPrefix(s, "-"))
	if err != nil {
		return err
	}
	if neg {
		v = -v
	}
	*q = v
	return nil
}

func (p Paise) MarshalJSON() ([]byte, error) { return json.Marshal(p.String()) }

func (p *Paise) UnmarshalJSON(b []byte) error {
	s, err := jsonNumberish(b)
	if err != nil {
		return err
	}
	v, err := ParsePaise(s)
	if err != nil {
		return err
	}
	*p = v
	return nil
}

// jsonNumberish accepts "12.5" or 12.5 — the page sends strings, a hand-edited
// data file might not.
func jsonNumberish(b []byte) (string, error) {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		return s, nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return "", fmt.Errorf("expected a decimal number, got %s", string(b))
	}
	return n.String(), nil
}

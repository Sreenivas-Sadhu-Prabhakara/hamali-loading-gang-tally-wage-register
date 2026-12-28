// Package hamali is the pure logic of the hamali loading-gang tally and wage
// register: an append-only, hash-chained log of gangs, hamals, a rate card,
// loading and unloading jobs, advances and deductions, the figures the law and
// the Board set, and posted wage payments; and the wage sheet worked out from it.
//
// Every amount is an integer number of paise and every quantity an integer
// number of thousandths of its unit. Nothing here uses a binary float.
package hamali

import (
	"errors"
	"fmt"
	"strings"
)

// Paise is an amount of Indian rupees in paise.
type Paise int64

// maxAmount refuses a mistyped extra zero long before a sum could overflow.
const maxAmount Paise = 1_00_00_000 * 100 // one crore rupees

// maxQtyMilli is a million units (bags, quintals, tonnes or trucks).
const maxQtyMilli int64 = 1_000_000 * 1000

// splitNumber checks the digits of a typed number and the commas in its whole
// part. A comma is accepted only as a well-formed thousands separator, Indian
// (1,00,000) or international (100,000). "1,5", "1,00,00" and "80,50" are
// refused, never read as 15, 10000 or 8050.
func splitNumber(raw string, maxDecimals int) (whole, frac string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", errors.New("nothing was typed")
	}
	if strings.HasPrefix(s, "-") {
		return "", "", fmt.Errorf("%q is negative; enter the amount without a minus sign", raw)
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if hasDot && frac == "" || strings.Contains(frac, ".") || strings.Contains(frac, ",") {
		return "", "", fmt.Errorf("%q is not a number this tool can read", raw)
	}
	if len(frac) > maxDecimals {
		if maxDecimals == 0 {
			return "", "", fmt.Errorf("%q must be a whole number", raw)
		}
		return "", "", fmt.Errorf("%q has more than %d decimal places", raw, maxDecimals)
	}
	if whole == "" {
		whole = "0"
	}
	if strings.Contains(whole, ",") {
		groups := strings.Split(whole, ",")
		if !validGrouping(groups) {
			return "", "", fmt.Errorf("%q has a comma in the wrong place: write 1,00,000 or 100,000, or leave the commas out (a decimal point is a dot)", raw)
		}
		whole = strings.Join(groups, "")
	}
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return "", "", fmt.Errorf("%q is not a number this tool can read", raw)
		}
	}
	return whole, frac, nil
}

func validGrouping(groups []string) bool {
	last := len(groups) - 1
	if len(groups[last]) != 3 || len(groups[0]) == 0 {
		return false
	}
	international, indian := len(groups[0]) <= 3, len(groups[0]) <= 2
	for _, g := range groups[1:last] {
		international = international && len(g) == 3
		indian = indian && len(g) == 2
	}
	return international || indian
}

func digitsValue(digits string, limit int64) (int64, bool) {
	var v int64
	for _, r := range digits {
		v = v*10 + int64(r-'0')
		if v > limit {
			return 0, false
		}
	}
	return v, true
}

// ParseRupees reads "1500", "1,500.50", "₹ 1,00,000" or "Rs 750.5" into paise
// exactly. More than two decimal places is refused rather than rounded.
func ParseRupees(raw string) (Paise, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₹")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "Rs."), "Rs")
	whole, frac, err := splitNumber(s, 2)
	if err != nil {
		return 0, err
	}
	for len(frac) < 2 {
		frac += "0"
	}
	v, ok := digitsValue(whole+frac, int64(maxAmount))
	if !ok {
		return 0, fmt.Errorf("%q is more than this tool accepts (one crore rupees)", raw)
	}
	return Paise(v), nil
}

// ParseQty reads a quantity in thousandths of its unit. Bags and trucks are
// counted whole; quintals and tonnes take up to three decimals.
func ParseQty(raw string, unit Unit) (int64, error) {
	if !unit.Valid() {
		return 0, fmt.Errorf("%q is not a unit this tool knows", unit)
	}
	decimals := 3
	if unit.Whole() {
		decimals = 0
	}
	whole, frac, err := splitNumber(raw, decimals)
	if err != nil {
		return 0, err
	}
	for len(frac) < 3 {
		frac += "0"
	}
	v, ok := digitsValue(whole+frac, maxQtyMilli)
	if !ok {
		return 0, fmt.Errorf("%q is more than this tool accepts", raw)
	}
	return v, nil
}

// String formats with the rupee sign, Indian grouping and paise: ₹1,23,456.50.
func (p Paise) String() string {
	sign, v := "", int64(p)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s₹%s.%02d", sign, groupIndian(v/100), v%100)
}

// Plain is a bare decimal for CSV cells: 123456.50.
func (p Paise) Plain() string {
	sign, v := "", int64(p)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// FormatQty shows thousandths of a unit without trailing zeros: 12.5, 340.
func FormatQty(milli int64) string {
	s := fmt.Sprintf("%s.%03d", groupIndian(milli/1000), milli%1000)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

func groupIndian(n int64) string {
	digits := fmt.Sprintf("%d", n)
	if len(digits) <= 3 {
		return digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	if head != "" {
		parts = append([]string{head}, parts...)
	}
	return strings.Join(parts, ",") + "," + tail
}

// JobAmount is quantity × rate, rounded half up to the paisa:
// qty is in thousandths, so the exact amount is qtyMilli × rate / 1000 paise.
func JobAmount(qtyMilli int64, rate Paise) Paise {
	return Paise((qtyMilli*int64(rate) + 500) / 1000)
}

// Split shares an amount equally among n people with no paisa lost or made:
// everyone gets amount/n and the first amount%n people one paisa more.
func Split(amount Paise, n int) []Paise {
	if n <= 0 {
		return nil
	}
	out := make([]Paise, n)
	base, rest := amount/Paise(n), int(amount%Paise(n))
	for i := range out {
		out[i] = base
		if i < rest {
			out[i]++
		}
	}
	return out
}

// pctFloor is floor(amount × pct / 100): a cap rounded down is never exceeded.
func pctFloor(amount Paise, pct int64) Paise {
	if amount <= 0 || pct <= 0 {
		return 0
	}
	return amount * Paise(pct) / 100
}

// roundBP turns an exact sum of paise × basis points into paise, half up.
func roundBP(paiseTimesBP int64) Paise {
	return Paise((paiseTimesBP + 5000) / 10000)
}

// Unit is what a rate is paid per.
type Unit string

const (
	Bag     Unit = "bag"
	Quintal Unit = "quintal"
	Tonne   Unit = "tonne"
	Truck   Unit = "truck"
)

// Units lists the units in the order the interface offers them.
func Units() []Unit { return []Unit{Bag, Quintal, Tonne, Truck} }

func (u Unit) Valid() bool { return u == Bag || u == Quintal || u == Tonne || u == Truck }

// Whole is true for units that are counted, not weighed.
func (u Unit) Whole() bool { return u == Bag || u == Truck }

package hamali

import (
	"fmt"
	"strings"
	"time"
)

// This file is the one place the tool's legal figures live. Each carries the
// source it was read from and the date that source was checked. The Mathadi
// levy and the minimum wage have no default at all: they differ by Board, by
// State and by date, and a guessed number here would be worse than none.

// SettingKey names a figure the sheet is worked against.
type SettingKey string

const (
	// KeyLevy is a Board's levy, in basis points of gross wages (2500 = 25%).
	// Each Board fixes its own by public notice; the user enters it.
	KeyLevy SettingKey = "levy_bp"
	// KeyMinWage is the State's minimum daily wage for this work, in paise.
	KeyMinWage SettingKey = "min_daily_wage"
	// KeyDeductionCap is the most, in per cent of a wage period's wages, that all
	// deductions together (advance recovery included) may take.
	KeyDeductionCap SettingKey = "deduction_cap_pct"
	// KeyFineCap is the most, in per cent of a wage period's wages, that fines
	// may take, inside the deduction cap.
	KeyFineCap SettingKey = "fine_cap_pct"
)

// Rule is a figure the tool ships with, and where it came from.
type Rule struct {
	Key     SettingKey `json:"key"`
	Value   int64      `json:"value"`
	Label   string     `json:"label"`
	Law     string     `json:"law"`
	Source  string     `json:"source"`
	Checked string     `json:"checked"`
	Caution string     `json:"caution,omitempty"`
}

// Defaults are the two caps. Both are ceilings the law sets; a user may set
// a lower figure as the establishment's own policy but not a higher one.
var Defaults = []Rule{
	{
		Key: KeyDeductionCap, Value: 50, Label: "All deductions in a wage period, advances included",
		Law:     "Code on Wages, 2019, s. 18; Wages (Central) Rules, 2026, r. 13; Code on Wages (Maharashtra) Rules, 2026",
		Source:  "https://www.taxmann.com/post/blog/wages-central-rules-2026-code-on-wages-chapter-wise-guide/",
		Checked: "2026-12-22",
	},
	{
		Key: KeyFineCap, Value: 3, Label: "Fines in a wage period, inside the 50% limit",
		Law:     "Code on Wages, 2019 (fines) — section not confirmed by this tool",
		Source:  "https://www.aaptaxlaw.com/labour-codes/salary-deduction-limit-calculator-code-on-wages.html",
		Checked: "2026-12-29",
		Caution: "One secondary source (page updated 17 Dec 2026), no section number. Check current rules.",
	},
}

// DefaultFor returns the shipped figure for a key, if there is one.
func DefaultFor(key SettingKey) (Rule, bool) {
	for _, r := range Defaults {
		if r.Key == key {
			return r, true
		}
	}
	return Rule{}, false
}

// checkSettingValue holds a setting inside the range the law allows.
func checkSettingValue(key SettingKey, board string, value int64) error {
	switch key {
	case KeyLevy:
		if strings.TrimSpace(board) == "" {
			return fmt.Errorf("a levy rate belongs to a Board: name the Board")
		}
		if value <= 0 || value > 10000 {
			return fmt.Errorf("a levy of %s%% is outside 0.01%% to 100%%", bpString(value))
		}
	case KeyMinWage:
		if value <= 0 || value > int64(maxAmount) {
			return fmt.Errorf("enter the minimum daily wage in rupees")
		}
	case KeyDeductionCap, KeyFineCap:
		def, _ := DefaultFor(key)
		if value < 0 || value > def.Value {
			return fmt.Errorf("the law caps this at %d%%; a lower figure is allowed as your own policy, a higher one is not", def.Value)
		}
	default:
		return fmt.Errorf("%q is not a setting this tool knows", key)
	}
	return nil
}

// ParseBP reads a percentage with up to two decimals ("25", "25.5", "7.25") as
// basis points, exactly.
func ParseBP(raw string) (int64, error) {
	whole, frac, err := splitNumber(strings.TrimSuffix(strings.TrimSpace(raw), "%"), 2)
	if err != nil {
		return 0, err
	}
	for len(frac) < 2 {
		frac += "0"
	}
	v, ok := digitsValue(whole+frac, 10000)
	if !ok {
		return 0, fmt.Errorf("%q is more than 100%%", raw)
	}
	return v, nil
}

func bpString(bp int64) string {
	s := fmt.Sprintf("%d.%02d", bp/100, bp%100)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

// BPString shows basis points as a percentage: 2550 → "25.5".
func BPString(bp int64) string { return bpString(bp) }

// Date is a calendar day, YYYY-MM-DD. The format sorts as text.
type Date string

// ParseDate checks a typed date.
func ParseDate(raw string) (Date, error) {
	s := strings.TrimSpace(raw)
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return "", fmt.Errorf("%q is not a date (YYYY-MM-DD)", raw)
	}
	return Date(s), nil
}

// DateOf is the local calendar day of a moment.
func DateOf(t time.Time) Date { return Date(t.Local().Format("2006-01-02")) }

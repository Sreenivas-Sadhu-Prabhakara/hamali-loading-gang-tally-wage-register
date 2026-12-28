package hamali

import "testing"

func TestParseRupeesAcceptsBothGroupings(t *testing.T) {
	cases := map[string]Paise{
		"1500": 150000, "1,500.50": 150050, "₹ 1,00,000": 10000000, "100,000": 10000000,
		"Rs 750.5": 75050, "12,34,567": 123456700, "1,234,567": 123456700, ".5": 50, "0.01": 1,
	}
	for in, want := range cases {
		got, err := ParseRupees(in)
		if err != nil || got != want {
			t.Errorf("ParseRupees(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

// Trap 25: a comma that is not a thousands separator is refused, never dropped.
func TestParseRupeesRefusesMisplacedCommas(t *testing.T) {
	for _, in := range []string{"1,5", "1,00,00", "80,50", "1,0000", ",500", "1.234", "-50", "12a", "", "1.", "1,000,00,000"} {
		if got, err := ParseRupees(in); err == nil {
			t.Errorf("ParseRupees(%q) = %d, want an error", in, got)
		}
	}
}

func TestParseQtyByUnit(t *testing.T) {
	if got, err := ParseQty("1,200", Bag); err != nil || got != 1200000 {
		t.Fatalf("1,200 bags = %d %v", got, err)
	}
	if got, err := ParseQty("12.375", Tonne); err != nil || got != 12375 {
		t.Fatalf("12.375 t = %d %v", got, err)
	}
	if _, err := ParseQty("12.5", Bag); err == nil {
		t.Fatal("half a bag should be refused")
	}
	if _, err := ParseQty("1,5", Tonne); err == nil {
		t.Fatal("a decimal comma must be refused, not read as 15 tonnes")
	}
	if _, err := ParseQty("2", "sack"); err == nil {
		t.Fatal("unknown unit accepted")
	}
}

func TestJobAmountRoundsHalfUpToThePaisa(t *testing.T) {
	// 12.375 t × ₹45.50 = ₹563.0625 → ₹563.06; 0.001 t × ₹5 = 0.5 paise → 1 paisa.
	if got := JobAmount(12375, 4550); got != 56306 {
		t.Fatalf("got %d", got)
	}
	if got := JobAmount(1, 500); got != 1 {
		t.Fatalf("got %d", got)
	}
	if got := JobAmount(400000, 250); got != 100000 { // 400 bags × ₹2.50 = ₹1,000
		t.Fatalf("got %d", got)
	}
}

// Hazard 1: shares always add back to the job amount, to the paisa.
func TestSplitLosesNothing(t *testing.T) {
	for _, amount := range []Paise{0, 1, 7, 100, 100001, 56306} {
		for n := 1; n <= 9; n++ {
			parts := Split(amount, n)
			var sum Paise
			for i, p := range parts {
				sum += p
				if i > 0 && (parts[0]-p > 1 || p > parts[0]) {
					t.Fatalf("uneven split %v", parts)
				}
			}
			if sum != amount {
				t.Fatalf("Split(%d,%d) sums to %d", amount, n, sum)
			}
		}
	}
	if got := Split(1000, 3); got[0] != 334 || got[1] != 333 || got[2] != 333 {
		t.Fatalf("got %v", got)
	}
}

func TestFormatting(t *testing.T) {
	if s := Paise(12345650).String(); s != "₹1,23,456.50" {
		t.Fatal(s)
	}
	if s := Paise(-5).Plain(); s != "-0.05" {
		t.Fatal(s)
	}
	if s := FormatQty(12500); s != "12.5" {
		t.Fatal(s)
	}
	if s := FormatQty(1200000); s != "1,200" {
		t.Fatal(s)
	}
	if bp, err := ParseBP("25.5%"); err != nil || bp != 2550 || BPString(bp) != "25.5" {
		t.Fatal(bp, err)
	}
	if _, err := ParseBP("101"); err == nil {
		t.Fatal("101% accepted")
	}
}

func TestNormaliseFoldsLookAlikes(t *testing.T) {
	if Normalise("A. Rao") != Normalise("a  rao") || Normalise("Gang 1") != Normalise("gang1") {
		t.Fatal("look-alikes not folded")
	}
	if Normalise("अनिल") == "" {
		t.Fatal("Devanagari names must survive normalising")
	}
}

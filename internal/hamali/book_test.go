package hamali

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 29, 18, 0, 0, 0, time.Local)

const today = Date("2026-12-29")

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// fixture: a Board gang of three, a rate card line, a minimum wage and a levy.
type fixture struct {
	b                   *Book
	gang, ram, shyam, k int
	rate                int
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{b: &Book{}}
	f.gang = must(f.b.AddGang(Gang{Name: "Gang A", Board: "Test Mathadi Board"}, 0, "", now)).Seq
	f.ram = must(f.b.AddHamal(Hamal{Name: "Ram Patil", Gang: f.gang, BoardNo: "B-1"}, 0, "", now)).Seq
	f.shyam = must(f.b.AddHamal(Hamal{Name: "Shyam Jadhav", Gang: f.gang}, 0, "", now)).Seq
	f.k = must(f.b.AddHamal(Hamal{Name: "Kiran More", Gang: f.gang}, 0, "", now)).Seq
	e, _, err := f.b.AddRate(Rate{Work: "Unload wheat 50 kg", Unit: Bag, Paise: 400, From: "2026-12-01"}, 0, "", false, now)
	if err != nil {
		t.Fatal(err)
	}
	f.rate = e.Seq
	must(f.b.AddSetting(Setting{Key: KeyMinWage, Value: 50000, From: "2026-10-01", Source: "test notification"}, 0, "", now))
	must(f.b.AddSetting(Setting{Key: KeyLevy, Board: "Test Mathadi Board", Value: 2500, From: "2026-01-01", Source: "test notice"}, 0, "", now))
	return f
}

func (f *fixture) job(t *testing.T, day Date, bags int64, members ...int) int {
	t.Helper()
	e, err := f.b.AddJob(Job{Date: day, Gang: f.gang, Truck: "mh12ab1234", Direction: Unload, Work: "Unload wheat 50 kg", Unit: Bag, QtyMilli: bags * 1000, RateID: f.rate, Members: members}, 0, "", now)
	if err != nil {
		t.Fatal(err)
	}
	return e.Seq
}

func (f *fixture) sheet(t *testing.T, through Date) Sheet {
	t.Helper()
	return must(f.b.State().ComputeSheet(f.gang, through, through, today))
}

func (f *fixture) post(t *testing.T, through Date) Entry {
	t.Helper()
	sh := f.sheet(t, through)
	e, err := f.b.Post(f.gang, through, through, "Owner", sh.Gross, sh.Net, now)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func lineOf(sh Sheet, id int) SheetLine {
	for _, l := range sh.Lines {
		if l.Hamal == id {
			return l
		}
	}
	return SheetLine{}
}

// Hazard 1: a job's shares add up to the job, and a job that would leave a
// hamal with a zero share is refused.
func TestSheetSharesAddUpAndRateIsSnapshotted(t *testing.T) {
	f := setup(t)
	f.job(t, "2026-12-28", 251, f.ram, f.shyam, f.k) // 251 × ₹4 = ₹1,004 → 334.67/334.67/334.66
	sh := f.sheet(t, "2026-12-28")
	if sh.Gross != 100400 || len(sh.Jobs) != 1 || sh.Jobs[0].Job.Truck != "MH12AB1234" {
		t.Fatalf("gross %d jobs %d", sh.Gross, len(sh.Jobs))
	}
	var sum Paise
	for _, l := range sh.Lines {
		sum += l.Gross
	}
	if sum != sh.Gross || lineOf(sh, f.ram).Gross != 33467 || lineOf(sh, f.k).Gross != 33466 {
		t.Fatalf("lines %+v", sh.Lines)
	}
	// Levy 25% of gross wages; to remit = wages + levy.
	if sh.Levy != 25100 || sh.ToRemit != 125500 {
		t.Fatalf("levy %d remit %d", sh.Levy, sh.ToRemit)
	}
	if _, err := f.b.AddJob(Job{Date: "2026-12-28", Gang: f.gang, Truck: "X", Direction: Load, Work: "sweep", Unit: Bag, QtyMilli: 1000, Rate: 2, Members: []int{f.ram, f.shyam, f.k}}, 0, "", now); err == nil {
		t.Fatal("a job of 2 paise among 3 hamals was accepted")
	}
}

// Hazard 2: advance recovery stops at 50% of the period's wages and the rest
// is carried, still owed, to the next sheet.
func TestDeductionCapCarriesForward(t *testing.T) {
	f := setup(t)
	must(f.b.AddMoney(Money{Hamal: f.ram, Date: "2026-12-20", Kind: Advance, Paise: 300000}, 0, "", now))
	f.job(t, "2026-12-27", 500, f.ram) // ₹2,000
	sh := f.sheet(t, "2026-12-27")
	l := lineOf(sh, f.ram)
	if l.Advance != 100000 || l.Net != 100000 || l.AdvanceLeft != 200000 {
		t.Fatalf("line %+v", l.PayLine)
	}
	if !strings.Contains(strings.Join(l.Notes, " "), "carried to the next sheet") {
		t.Fatalf("no carry note: %v", l.Notes)
	}
	f.post(t, "2026-12-27")
	f.job(t, "2026-12-28", 1000, f.ram) // ₹4,000 → cap ₹2,000, the whole balance
	l2 := lineOf(f.sheet(t, "2026-12-28"), f.ram)
	if l2.Advance != 200000 || l2.AdvanceLeft != 0 || l2.Net != 200000 {
		t.Fatalf("second line %+v", l2.PayLine)
	}
	if owed := f.b.State().AdvanceOwed(f.ram); owed != 200000 {
		t.Fatalf("owed before posting the second sheet %d", owed)
	}
}

// Hazard 2: fines stop at their own 3% limit inside the 50% limit, and the
// order is fines, damage, other, advance.
func TestFineCapAndOrder(t *testing.T) {
	f := setup(t)
	must(f.b.AddMoney(Money{Hamal: f.ram, Date: "2026-12-27", Kind: Fine, Paise: 50000, Note: "late"}, 0, "", now))
	must(f.b.AddMoney(Money{Hamal: f.ram, Date: "2026-12-27", Kind: Damage, Paise: 80000, Note: "torn bags"}, 0, "", now))
	must(f.b.AddMoney(Money{Hamal: f.ram, Date: "2026-12-27", Kind: Advance, Paise: 100000}, 0, "", now))
	f.job(t, "2026-12-27", 500, f.ram) // ₹2,000: fine room ₹60, total room ₹1,000
	l := lineOf(f.sheet(t, "2026-12-27"), f.ram)
	if l.Fine != 6000 || l.Damage != 80000 || l.Advance != 14000 || l.Net != 100000 {
		t.Fatalf("line %+v", l.PayLine)
	}
	// The ₹440 of the fine above the 3% limit is not carried (Code on Wages s. 19(6)).
	if l.PendingLeft != 0 || l.AdvanceLeft != 86000 || !strings.Contains(strings.Join(l.Notes, " "), "s. 19(6)") {
		t.Fatalf("left %+v notes %v", l.PayLine, l.Notes)
	}
	if _, err := f.b.AddMoney(Money{Hamal: f.ram, Date: "2026-12-27", Kind: Fine, Paise: 100}, 0, "", now); err == nil {
		t.Fatal("a deduction without a reason was accepted")
	}
}

// Trap 22: tiny wages give a tiny limit and the sheet says so.
func TestNothingDeductedIsExplained(t *testing.T) {
	f := setup(t)
	must(f.b.AddMoney(Money{Hamal: f.ram, Date: "2026-12-27", Kind: Advance, Paise: 100000}, 0, "", now))
	must(f.b.AddJob(Job{Date: "2026-12-27", Gang: f.gang, Truck: "T", Direction: Load, Work: "odd", Unit: Bag, QtyMilli: 1000, Rate: 1, Members: []int{f.ram}}, 0, "", now))
	l := lineOf(f.sheet(t, "2026-12-27"), f.ram)
	if l.Advance != 0 || !strings.Contains(strings.Join(l.Notes, " "), "Nothing could be deducted") {
		t.Fatalf("line %+v notes %v", l.PayLine, l.Notes)
	}
}

// Hazard 3: a job recorded after its day was paid is paid once, on the next
// sheet, flagged as late — and a paid job cannot be changed.
func TestLateJobIsPaidOnceAndPaidJobsAreFrozen(t *testing.T) {
	f := setup(t)
	first := f.job(t, "2026-12-27", 100, f.ram)
	f.post(t, "2026-12-27")
	late := f.job(t, "2026-12-26", 50, f.shyam)
	sh := f.sheet(t, "2026-12-28")
	if len(sh.Jobs) != 1 || sh.Jobs[0].Seq != late || !sh.Jobs[0].Late || len(sh.Warnings) == 0 {
		t.Fatalf("jobs %+v warnings %v", sh.Jobs, sh.Warnings)
	}
	if bad := must(f.b.State().ComputeSheet(f.gang, "2026-12-26", "2026-12-26", today)); len(bad.Blockers) == 0 {
		t.Fatal("a sheet ending before the paid-up day was not blocked")
	}
	if _, err := f.b.AddJob(Job{Date: "2026-12-27", Gang: f.gang, Truck: "T", Direction: Load, Work: "w", Unit: Bag, QtyMilli: 1000, Rate: 500, Members: []int{f.ram}}, first, "typo", now); err == nil {
		t.Fatal("a paid job was corrected")
	}
	if _, err := f.b.Void(first, "mistake", now); err == nil {
		t.Fatal("a paid job was voided")
	}
}

// Trap 16: the same entries recorded in a different order give the same sheet.
func TestReplayOrderDoesNotChangeTheSheet(t *testing.T) {
	a, b := setup(t), setup(t)
	a.job(t, "2026-12-26", 100, a.ram, a.shyam)
	must(a.b.AddMoney(Money{Hamal: a.ram, Date: "2026-12-25", Kind: Advance, Paise: 70000}, 0, "", now))
	a.job(t, "2026-12-27", 333, a.ram, a.shyam, a.k)

	b.job(t, "2026-12-27", 333, b.ram, b.shyam, b.k)
	b.job(t, "2026-12-26", 100, b.ram, b.shyam)
	must(b.b.AddMoney(Money{Hamal: b.ram, Date: "2026-12-25", Kind: Advance, Paise: 70000}, 0, "", now))

	sa, sb := a.sheet(t, "2026-12-27"), b.sheet(t, "2026-12-27")
	ja, _ := json.Marshal(sa.Lines)
	jb, _ := json.Marshal(sb.Lines)
	if string(ja) != string(jb) || sa.Levy != sb.Levy || sa.Net != sb.Net {
		t.Fatalf("order changed the sheet:\n%s\n%s", ja, jb)
	}
}

// Hazard 4: no minimum wage, no levy rate, no confirmation, or a register that
// moved on since the sheet was shown — each one stops posting.
func TestPostingIsBlockedUntilFiguresAreThere(t *testing.T) {
	b := &Book{}
	g := must(b.AddGang(Gang{Name: "G", Board: "Other Board"}, 0, "", now)).Seq
	h := must(b.AddHamal(Hamal{Name: "H", Gang: g}, 0, "", now)).Seq
	must(b.AddJob(Job{Date: "2026-12-28", Gang: g, Truck: "T", Direction: Load, Work: "w", Unit: Tonne, QtyMilli: 2500, Rate: 30000, Members: []int{h}}, 0, "", now))
	sh := must(b.State().ComputeSheet(g, "2026-12-28", "2026-12-28", today))
	joined := strings.Join(sh.Blockers, " ")
	if !strings.Contains(joined, "No levy rate") || !strings.Contains(joined, "No minimum daily wage") {
		t.Fatalf("blockers %v", sh.Blockers)
	}
	if _, err := b.Post(g, "2026-12-28", "2026-12-28", "Owner", sh.Gross, sh.Net, now); err == nil {
		t.Fatal("posted without levy or minimum wage")
	}
	must(b.AddSetting(Setting{Key: KeyLevy, Board: "other board", Value: 3000, From: "2026-12-01"}, 0, "", now))
	must(b.AddSetting(Setting{Key: KeyMinWage, Value: 60000, From: "2026-12-01"}, 0, "", now))
	sh = must(b.State().ComputeSheet(g, "2026-12-28", "2026-12-28", today))
	if len(sh.Blockers) != 0 || sh.Levy != 22500 { // 2.5 t × ₹300 = ₹750; 30% = ₹225
		t.Fatalf("blockers %v levy %d", sh.Blockers, sh.Levy)
	}
	if !strings.Contains(strings.Join(sh.Warnings, " "), "no source recorded") {
		t.Fatalf("an unsourced figure was not flagged: %v", sh.Warnings)
	}
	if _, err := b.Post(g, "2026-12-28", "2026-12-28", " ", sh.Gross, sh.Net, now); err == nil {
		t.Fatal("posted without confirmation")
	}
	if _, err := b.Post(g, "2026-12-28", "2026-12-28", "Owner", sh.Gross, sh.Net+1, now); err == nil {
		t.Fatal("posted a sheet that differs from the one shown")
	}
	e := must(b.Post(g, "2026-12-28", "2026-12-28", "Owner", sh.Gross, sh.Net, now))
	if e.Payment.Levy != 22500 || len(e.Payment.LevyRates) != 1 || e.Payment.LevyRates[0].Value != 3000 {
		t.Fatalf("payment did not freeze the levy: %+v", e.Payment)
	}
	// A later levy change does not alter the posted payment.
	must(b.AddSetting(Setting{Key: KeyLevy, Board: "Other Board", Value: 4000, From: "2026-12-01"}, 0, "", now))
	if p := b.State().Payments[e.Seq]; p.Levy != 22500 {
		t.Fatal("a posted payment changed")
	}
}

func TestMinimumWageCheckFlagsLowDays(t *testing.T) {
	f := setup(t)
	f.job(t, "2026-12-28", 100, f.ram, f.shyam) // ₹200 each, minimum ₹500
	sh := f.sheet(t, "2026-12-28")
	if l := lineOf(sh, f.ram); len(l.BelowMinDays) != 1 || l.BelowMinDays[0] != "2026-12-28" {
		t.Fatalf("line %+v", l)
	}
	if !strings.Contains(strings.Join(sh.Warnings, " "), "less than the minimum daily wage") {
		t.Fatal("no warning")
	}
	f.job(t, "2026-12-28", 200, f.ram) // another ₹800 that day: ₹1,000 total
	if l := lineOf(f.sheet(t, "2026-12-28"), f.ram); len(l.BelowMinDays) != 0 {
		t.Fatalf("whole-day earnings not summed: %+v", l)
	}
}

// Trap 24: a rate change names the unpaid jobs still at the old rate, and the
// jobs keep the rate they were logged at.
func TestRateChangeNamesJobsAtOldRate(t *testing.T) {
	f := setup(t)
	j := f.job(t, "2026-12-28", 100, f.ram)
	_, affected, err := f.b.AddRate(Rate{Work: "unload  WHEAT 50 kg", Unit: Bag, Paise: 450, From: "2026-12-15"}, 0, "", false, now)
	if err == nil || len(affected) != 1 || affected[0] != j {
		t.Fatalf("affected %v err %v", affected, err)
	}
	newer, _, err := f.b.AddRate(Rate{Work: "Unload wheat 50 kg", Unit: Bag, Paise: 450, From: "2026-12-15"}, 0, "", true, now)
	if err != nil {
		t.Fatal(err)
	}
	// Picking the newer line for a job dated before it starts gives the rate in force that day.
	early := must(f.b.AddJob(Job{Date: "2026-12-10", Gang: f.gang, Truck: "T", Direction: Load, Work: "Unload wheat 50 kg", Unit: Bag, QtyMilli: 1000, RateID: newer.Seq, Members: []int{f.ram}}, 0, "", now))
	if early.Job.Rate != 400 || early.Job.RateID != f.rate {
		t.Fatalf("early job got %+v", early.Job)
	}
	if got := f.b.State().Jobs[j].Rate; got != 400 {
		t.Fatalf("logged job rate changed to %d", got)
	}
	if r, ok := f.b.State().RateFor("Unload wheat 50 kg", Bag, "2026-12-10"); !ok || r.Paise != 400 {
		t.Fatal("the older line no longer applies before the new one starts")
	}
}

// Hazard 6 / trap 20: the same name typed two ways is refused.
func TestLookAlikeNamesAreRefused(t *testing.T) {
	f := setup(t)
	if _, err := f.b.AddHamal(Hamal{Name: "ram  patil.", Gang: f.gang}, 0, "", now); err == nil {
		t.Fatal("look-alike hamal accepted")
	}
	if _, err := f.b.AddGang(Gang{Name: "gang-a"}, 0, "", now); err == nil {
		t.Fatal("look-alike gang accepted")
	}
	if _, err := f.b.AddHamal(Hamal{Name: "Other", Gang: f.gang, BoardNo: "b 1"}, 0, "", now); err == nil {
		t.Fatal("duplicate Board number accepted")
	}
	// Correcting a hamal's own spelling is allowed.
	if _, err := f.b.AddHamal(Hamal{Name: "Ram Patil", Gang: f.gang, BoardNo: "B-1"}, f.b.State().HamalSeq[f.ram], "spelling", now); err != nil {
		t.Fatal(err)
	}
}

// Hazard 6: the chain names the entry that was changed, and nothing can be
// added after a break.
func TestHashChainNamesTheTamperedEntry(t *testing.T) {
	f := setup(t)
	f.job(t, "2026-12-28", 100, f.ram)
	if chk := Verify(f.b.Entries); !chk.OK {
		t.Fatal(chk.Problem)
	}
	raw, _ := json.Marshal(f.b)
	raw = []byte(strings.Replace(string(raw), `"qtyMilli":100000`, `"qtyMilli":900000`, 1))
	var tampered Book
	if err := json.Unmarshal(raw, &tampered); err != nil {
		t.Fatal(err)
	}
	chk := Verify(tampered.Entries)
	if chk.OK || chk.BadSeq != len(tampered.Entries) {
		t.Fatalf("check %+v", chk)
	}
	if _, err := tampered.AddGang(Gang{Name: "New"}, 0, "", now); err != ErrChainBroken {
		t.Fatalf("write after a break: %v", err)
	}
	cut := Book{Entries: append([]Entry{}, f.b.Entries[:2]...)}
	cut.Entries = append(cut.Entries, f.b.Entries[3:]...)
	if chk := Verify(cut.Entries); chk.OK || chk.BadSeq != 4 {
		t.Fatalf("removed entry not caught: %+v", chk)
	}
}

func TestReversingAPaymentRestoresTheBalances(t *testing.T) {
	f := setup(t)
	must(f.b.AddMoney(Money{Hamal: f.ram, Date: "2026-12-20", Kind: Advance, Paise: 50000}, 0, "", now))
	f.job(t, "2026-12-27", 500, f.ram)
	pay := f.post(t, "2026-12-27")
	if f.b.State().AdvanceOwed(f.ram) != 0 {
		t.Fatal("advance not recovered")
	}
	adv := 0
	for _, e := range f.b.Entries {
		if e.Kind == KindMoney {
			adv = e.Seq
		}
	}
	if _, err := f.b.Void(adv, "wrong", now); err == nil {
		t.Fatal("an advance already recovered was voided")
	}
	must(f.b.Void(pay.Seq, "paid the wrong gang", now))
	st := f.b.State()
	if st.AdvanceOwed(f.ram) != 50000 || len(st.PaidBy) != 0 {
		t.Fatalf("owed %d paid %v", st.AdvanceOwed(f.ram), st.PaidBy)
	}
	if _, err := f.b.Void(pay.Seq, "again", now); err == nil {
		t.Fatal("voided twice")
	}
	csv := string(must(f.b.RegisterCSV()))
	if !strings.Contains(csv, "REVERSED by entry") || !strings.Contains(csv, "OWN layout") {
		t.Fatal(csv)
	}
}

func TestMoneyAndSettingGuards(t *testing.T) {
	f := setup(t)
	must(f.b.AddMoney(Money{Hamal: f.ram, Date: "2026-12-20", Kind: Advance, Paise: 50000}, 0, "", now))
	if _, err := f.b.AddMoney(Money{Hamal: f.ram, Date: "2026-12-21", Kind: Repaid, Paise: 60000}, 0, "", now); err == nil {
		t.Fatal("repaid more than owed")
	}
	if _, err := f.b.AddMoney(Money{Hamal: f.ram, Date: "2026-12-30", Kind: Advance, Paise: 100}, 0, "", now); err == nil {
		t.Fatal("future-dated advance accepted")
	}
	if _, err := f.b.AddSetting(Setting{Key: KeyDeductionCap, Value: 60, From: "2026-01-01"}, 0, "", now); err == nil {
		t.Fatal("a deduction cap above the law accepted")
	}
	if _, err := f.b.AddSetting(Setting{Key: KeyLevy, Value: 100, From: "2026-01-01"}, 0, "", now); err == nil {
		t.Fatal("a levy with no Board accepted")
	}
	must(f.b.AddSetting(Setting{Key: KeyDeductionCap, Value: 25, From: "2026-12-01", Source: "own policy"}, 0, "", now))
	f.job(t, "2026-12-28", 500, f.ram)
	if l := lineOf(f.sheet(t, "2026-12-28"), f.ram); l.Advance != 50000 || l.Gross != 200000 {
		t.Fatalf("lower own cap: %+v", l.PayLine)
	}
	if _, err := f.b.AddJob(Job{Date: "2026-12-30", Gang: f.gang, Truck: "T", Direction: Load, Work: "w", Unit: Bag, QtyMilli: 1000, Rate: 500, Members: []int{f.ram}}, 0, "", now); err == nil {
		t.Fatal("future job accepted")
	}
}

// Code on Wages, 2019, s. 19(6): a fine is recovered once, never in
// instalments, and never more than 90 days after it was imposed.
func TestFineIsRecoveredOnceAndNotAfterNinetyDays(t *testing.T) {
	f := setup(t)
	must(f.b.AddMoney(Money{Hamal: f.ram, Date: "2026-12-26", Kind: Fine, Paise: 10000, Note: "late"}, 0, "", now))
	f.job(t, "2026-12-26", 250, f.ram) // ₹1,000: fine limit ₹30
	l := lineOf(f.sheet(t, "2026-12-26"), f.ram)
	if l.Fine != 3000 || l.PendingLeft != 0 {
		t.Fatalf("first sheet %+v", l.PayLine)
	}
	f.post(t, "2026-12-26")
	if b := f.b.State().Balances(today); b[0].Pending != 0 {
		t.Fatalf("the ₹70 above the limit still shows as waiting: %+v", b[0])
	}
	f.job(t, "2026-12-27", 250, f.ram)
	if l2 := lineOf(f.sheet(t, "2026-12-27"), f.ram); l2.Fine != 0 || l2.Net != 100000 {
		t.Fatalf("the rest of the fine was taken in an instalment: %+v", l2.PayLine)
	}

	g := setup(t)
	old := must(g.b.AddMoney(Money{Hamal: g.ram, Date: "2026-09-27", Kind: Fine, Paise: 1000, Note: "torn bag"}, 0, "", now)).Seq
	g.job(t, "2026-12-27", 250, g.ram) // pay day 2026-12-27 is 91 days after the fine
	l3 := lineOf(g.sheet(t, "2026-12-27"), g.ram)
	if l3.Fine != 0 || !strings.Contains(strings.Join(l3.Notes, " "), fmt.Sprintf("Fine entry %d", old)) {
		t.Fatalf("a fine 91 days old was recovered: %+v %v", l3.PayLine, l3.Notes)
	}
	h := setup(t)
	must(h.b.AddMoney(Money{Hamal: h.ram, Date: "2026-09-28", Kind: Fine, Paise: 1000, Note: "torn bag"}, 0, "", now))
	h.job(t, "2026-12-27", 250, h.ram) // exactly 90 days: still recoverable
	if l5 := lineOf(h.sheet(t, "2026-12-27"), h.ram); l5.Fine != 1000 {
		t.Fatalf("a fine 90 days old was not recovered: %+v", l5.PayLine)
	}
}

// A job too large to be real is refused, and with it a levy sum that
// would overflow and print as a negative levy.
func TestJobOverOneCroreIsRefused(t *testing.T) {
	f := setup(t)
	_, err := f.b.AddJob(Job{Date: "2026-12-28", Gang: f.gang, Truck: "T", Direction: Load, Work: "w", Unit: Bag, QtyMilli: 1_000_000 * 1000, Rate: maxAmount, Members: []int{f.ram}}, 0, "", now)
	if err == nil || !strings.Contains(err.Error(), "one crore") {
		t.Fatalf("err %v", err)
	}
	if _, err := f.b.AddJob(Job{Date: "2026-12-28", Gang: f.gang, Truck: "T", Direction: Load, Work: "w", Unit: Bag, QtyMilli: 1000, Rate: maxAmount, Members: []int{f.ram}}, 0, "", now); err != nil {
		t.Fatalf("a job of exactly one crore was refused: %v", err)
	}
}

// Trap 11: a CSV exported from a broken chain says so on its first line.
func TestCSVSaysWhenTheChainIsBroken(t *testing.T) {
	f := setup(t)
	f.job(t, "2026-12-28", 100, f.ram)
	f.post(t, "2026-12-28")
	if raw := must(f.b.RegisterCSV()); strings.Contains(string(raw), "WARNING") {
		t.Fatal("a sound register was marked broken")
	}
	f.b.Entries[len(f.b.Entries)-1].Payment.Net = 1
	raw := string(must(f.b.RegisterCSV()))
	if !strings.HasPrefix(strings.TrimPrefix(raw, `"`), "WARNING: the register's hash chain is broken") {
		t.Fatalf("csv starts %q", raw[:80])
	}
}

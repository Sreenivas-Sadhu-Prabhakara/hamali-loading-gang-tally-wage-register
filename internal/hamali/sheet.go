package hamali

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Share is one hamal's part of a job.
type Share struct {
	Hamal int    `json:"hamal"`
	Name  string `json:"name"`
	Paise Paise  `json:"paise"`
}

// SheetJob is a job on a wage sheet with how it was shared.
type SheetJob struct {
	Seq    int     `json:"seq"`
	Job    Job     `json:"job"`
	Amount Paise   `json:"amount"`
	Shares []Share `json:"shares"`
	// Late is true for a job dated on or before the gang's last paid day: it
	// was recorded after that sheet was paid and is paid now.
	Late bool `json:"late"`
}

// SheetLine is one hamal's line, with the reasons behind its figures.
type SheetLine struct {
	PayLine
	Jobs  int      `json:"jobs"`
	Notes []string `json:"notes"`
}

// Sheet is a gang's wage sheet: every unpaid job of the gang up to a day, the
// shares, the deductions within the legal limits, the levy and the checks.
// Until it is posted it is a draft and says so.
type Sheet struct {
	Gang         int         `json:"gang"`
	GangName     string      `json:"gangName"`
	Board        string      `json:"board,omitempty"`
	From         Date        `json:"from"`
	Through      Date        `json:"through"`
	PaidOn       Date        `json:"paidOn"`
	LastThrough  Date        `json:"lastThrough,omitempty"`
	Jobs         []SheetJob  `json:"jobs"`
	Lines        []SheetLine `json:"lines"`
	Gross        Paise       `json:"gross"`
	Deducted     Paise       `json:"deducted"`
	Net          Paise       `json:"net"`
	Levy         Paise       `json:"levy"`
	ToRemit      Paise       `json:"toRemit"`
	LevyRates    []Applied   `json:"levyRates"`
	MinWage      []Applied   `json:"minWage"`
	DeductionCap Applied     `json:"deductionCap"`
	FineCap      Applied     `json:"fineCap"`
	Blockers     []string    `json:"blockers"`
	Warnings     []string    `json:"warnings"`
}

func addApplied(list []Applied, a Applied) []Applied {
	for _, x := range list {
		if x == a {
			return list
		}
	}
	return append(list, a)
}

// ComputeSheet works out a gang's wage sheet up to and including through.
func (st *State) ComputeSheet(gang int, through, paidOn, today Date) (Sheet, error) {
	g, ok := st.Gangs[gang]
	if !ok {
		return Sheet{}, errors.New("choose a gang")
	}
	if _, err := ParseDate(string(through)); err != nil {
		return Sheet{}, fmt.Errorf("the last work day: %w", err)
	}
	if _, err := ParseDate(string(paidOn)); err != nil {
		return Sheet{}, fmt.Errorf("the pay day: %w", err)
	}
	sh := Sheet{Gang: gang, GangName: g.Name, Board: g.Board, From: through, Through: through, PaidOn: paidOn,
		Jobs: []SheetJob{}, Lines: []SheetLine{}, LevyRates: []Applied{}, MinWage: []Applied{}, Blockers: []string{}, Warnings: []string{}}
	block := func(f string, a ...any) { sh.Blockers = appendOnce(sh.Blockers, fmt.Sprintf(f, a...)) }
	warn := func(f string, a ...any) { sh.Warnings = append(sh.Warnings, fmt.Sprintf(f, a...)) }

	for _, p := range st.Payments {
		if p.Gang == gang && p.Through > sh.LastThrough {
			sh.LastThrough = p.Through
		}
	}
	if through > today {
		block("The last work day, %s, is after today.", through)
	}
	if paidOn < through {
		block("The pay day, %s, is before the last work day on the sheet, %s.", paidOn, through)
	}
	if paidOn > today {
		block("The pay day, %s, is after today; post the sheet on the day it is paid.", paidOn)
	}
	if sh.LastThrough != "" && through < sh.LastThrough {
		block("This gang is already paid up to %s. A new sheet runs to that day or later; any unpaid job before it is picked up as late.", sh.LastThrough)
	}

	// The jobs, oldest first, and each one's shares.
	var seqs []int
	for seq, j := range st.Jobs {
		if _, paid := st.PaidBy[seq]; !paid && j.Gang == gang && j.Date <= through {
			seqs = append(seqs, seq)
		}
	}
	sort.Slice(seqs, func(a, b int) bool {
		ja, jb := st.Jobs[seqs[a]], st.Jobs[seqs[b]]
		if ja.Date != jb.Date {
			return ja.Date < jb.Date
		}
		return seqs[a] < seqs[b]
	})
	gross := map[int]Paise{}
	jobsOf := map[int]int{}
	days := map[int]map[Date]bool{}
	var levyExact int64
	for _, seq := range seqs {
		j := st.Jobs[seq]
		sj := SheetJob{Seq: seq, Job: j, Amount: j.Amount(), Late: sh.LastThrough != "" && j.Date <= sh.LastThrough}
		for i, part := range Split(sj.Amount, len(j.Members)) {
			id := j.Members[i]
			sj.Shares = append(sj.Shares, Share{Hamal: id, Name: st.Hamals[id].Name, Paise: part})
			gross[id] += part
			jobsOf[id]++
			if days[id] == nil {
				days[id] = map[Date]bool{}
			}
			days[id][j.Date] = true
		}
		if sj.Late {
			warn("Job %d (truck %s, %s) is dated %s, on or before the last paid day %s: it was recorded after that sheet was paid and is paid on this one.", seq, j.Truck, j.Work, j.Date, sh.LastThrough)
		}
		if j.Date < sh.From {
			sh.From = j.Date
		}
		if g.Board != "" {
			if levy, ok := st.SettingFor(KeyLevy, g.Board, j.Date); ok {
				levyExact += int64(sj.Amount) * levy.Value
				sh.LevyRates = addApplied(sh.LevyRates, levy)
			} else {
				block("No levy rate is entered for %s in force on %s. Enter the rate the Board has notified under Rules.", g.Board, j.Date)
			}
		}
		sh.Gross += sj.Amount
		sh.Jobs = append(sh.Jobs, sj)
	}
	if len(seqs) == 0 {
		block("There are no unpaid jobs for %s up to %s.", g.Name, through)
	}
	sh.Levy = roundBP(levyExact)

	sh.DeductionCap, _ = st.SettingFor(KeyDeductionCap, "", through)
	sh.FineCap, _ = st.SettingFor(KeyFineCap, "", through)

	ids := make([]int, 0, len(gross))
	for id := range gross {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		sh.Lines = append(sh.Lines, st.line(id, gross[id], jobsOf[id], days[id], through, &sh))
	}
	for _, l := range sh.Lines {
		sh.Deducted += l.Gross - l.Net
		sh.Net += l.Net
		if len(l.BelowMinDays) > 0 {
			warn("%s earned less than the minimum daily wage you entered on %s. A piece-rated worker is owed at least the minimum wage: check whether these were full working days.", l.Name, joinDates(l.BelowMinDays))
		}
	}
	sh.ToRemit = sh.Gross + sh.Levy
	for _, a := range append(append(append([]Applied{}, sh.LevyRates...), sh.MinWage...), sh.DeductionCap, sh.FineCap) {
		if a.Seq != 0 && a.Source == "" {
			warn("A figure entered under Rules (entry %d, from %s) has no source recorded. It is unverified until you note where you read it.", a.Seq, a.From)
		}
	}
	return sh, nil
}

// line works out one hamal: the deductions in a fixed order (fines, then
// damage or loss, then other, then advance recovery), each stopping at the
// legal limit, with what is left carried forward.
func (st *State) line(id int, gross Paise, jobs int, worked map[Date]bool, through Date, sh *Sheet) SheetLine {
	h := st.Hamals[id]
	l := SheetLine{PayLine: PayLine{Hamal: id, Name: h.Name, BoardNo: h.BoardNo, Gross: gross}, Jobs: jobs, Notes: []string{}}
	note := func(f string, a ...any) { l.Notes = append(l.Notes, fmt.Sprintf(f, a...)) }
	used := st.consumedBy(id)
	pending := func(kind string, taken Paise) Paise {
		if p := st.moneyTotal(id, kind, through) - taken; p > 0 {
			return p
		}
		return 0
	}
	fine, stale := st.finesDue(id, through, sh.PaidOn)
	damage, other := pending(Damage, used.damage), pending(Other, used.other)
	advance := st.moneyTotal(id, Advance, through) - st.moneyTotal(id, Repaid, "") - used.advance
	if advance < 0 {
		advance = 0
	}
	room := pctFloor(gross, sh.DeductionCap.Value)
	fineRoom := pctFloor(gross, sh.FineCap.Value)
	take := func(want, limit Paise) Paise {
		if want > limit {
			want = limit
		}
		if want > room {
			want = room
		}
		room -= want
		return want
	}
	l.Fine = take(fine, fineRoom)
	l.Damage = take(damage, room)
	l.Other = take(other, room)
	l.Advance = take(advance, room)
	l.Net = gross - l.Fine - l.Damage - l.Other - l.Advance
	l.AdvanceLeft = st.AdvanceOwed(id) - l.Advance
	l.PendingLeft = damage + other - l.Damage - l.Other // a fine is never carried

	capText := fmt.Sprintf("%d%% of %s is %s", sh.DeductionCap.Value, gross, pctFloor(gross, sh.DeductionCap.Value))
	if fine > l.Fine {
		note("Fines held to %s (the fine limit is %d%% of wages). The other %s is not carried to a later sheet: the Code on Wages, 2019, s. 19(6) bars recovering a fine in instalments.", l.Fine, sh.FineCap.Value, fine-l.Fine)
	}
	for _, seq := range stale {
		m := st.Money[seq]
		note("Fine entry %d (%s, dated %s) is not recovered: the pay day is more than 90 days after it, and the Code on Wages, 2019, s. 19(6) bars recovering a fine after 90 days.", seq, m.Paise, m.Date)
	}
	if left := damage + other + advance - (l.Damage + l.Other + l.Advance); left > 0 && room == 0 {
		note("Deductions stopped at the legal limit (%s); %s is carried to the next sheet, still owed.", capText, left)
	}
	if advance+fine+damage+other > 0 && l.Gross-l.Net == 0 {
		note("Nothing could be deducted: the limit for this sheet comes to %s.", pctFloor(gross, sh.DeductionCap.Value))
	}
	if later := st.AdvanceOwed(id) - advance; later > 0 {
		note("%s of advances is dated after %s and is not recovered on this sheet.", later, through)
	}

	var dates []Date
	for d := range worked {
		dates = append(dates, d)
	}
	sort.Slice(dates, func(a, b int) bool { return dates[a] < dates[b] })
	for _, d := range dates {
		min, ok := st.SettingFor(KeyMinWage, "", d)
		if !ok {
			sh.Blockers = appendOnce(sh.Blockers, fmt.Sprintf("No minimum daily wage is entered in force on %s, so earnings cannot be checked against it. Enter your State's current rate under Rules.", d))
			continue
		}
		sh.MinWage = addApplied(sh.MinWage, min)
		if earned := st.earnedOn(id, d); earned < Paise(min.Value) {
			l.BelowMinDays = append(l.BelowMinDays, d)
			note("%s: earned %s across all gangs, below the minimum daily wage of %s.", d, earned, Paise(min.Value))
		}
	}
	return l
}

// finesDue is what of a hamal's fines dated up to upTo ("" = every date) a
// sheet paid on payDay may recover. The Code on Wages, 2019, s. 19(6) bars
// recovering a fine in instalments or more than 90 days after it was imposed,
// so a fine is taken once, by the first posted payment that counts it, and what
// that payment could not take is not owed; stale lists fines past 90 days.
func (st *State) finesDue(hamal int, upTo, payDay Date) (due Paise, stale []int) {
	for seq, m := range st.Money {
		if m.Hamal != hamal || m.Kind != Fine || upTo != "" && m.Date > upTo {
			continue
		}
		if _, touched := st.moneyTouched(seq, m); touched {
			continue
		}
		if payDay > addDays(m.Date, 90) {
			stale = append(stale, seq)
			continue
		}
		due += m.Paise
	}
	sort.Ints(stale)
	return due, stale
}

func addDays(d Date, n int) Date {
	t, err := time.Parse("2006-01-02", string(d))
	if err != nil {
		return d
	}
	return Date(t.AddDate(0, 0, n).Format("2006-01-02"))
}

// earnedOn is everything a hamal earned on a day, in every gang, paid or not.
func (st *State) earnedOn(id int, d Date) Paise {
	var sum Paise
	for _, j := range st.Jobs {
		if j.Date != d {
			continue
		}
		for i, part := range Split(j.Amount(), len(j.Members)) {
			if j.Members[i] == id {
				sum += part
			}
		}
	}
	return sum
}

func appendOnce(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}

func joinDates(ds []Date) string {
	parts := make([]string, len(ds))
	for i, d := range ds {
		parts[i] = string(d)
	}
	return strings.Join(parts, ", ")
}

// Post freezes a sheet as a payment. It refuses while anything blocks the
// sheet, while the operator has not confirmed the figures it was worked
// against, and when the register has moved on since the operator looked.
func (b *Book) Post(gang int, through, paidOn Date, confirmedBy string, seenGross, seenNet Paise, now time.Time) (Entry, error) {
	st := b.State()
	sh, err := st.ComputeSheet(gang, through, paidOn, DateOf(now))
	if err != nil {
		return Entry{}, err
	}
	if len(sh.Blockers) > 0 {
		return Entry{}, fmt.Errorf("the sheet cannot be posted yet: %s", strings.Join(sh.Blockers, " "))
	}
	if confirmedBy, err = clean("the name of who checked the figures", confirmedBy, true, 80); err != nil {
		return Entry{}, fmt.Errorf("%w: tick that you have checked the levy rate, the minimum wage and the limits against the current notifications, and give your name", err)
	}
	if seenGross != sh.Gross || seenNet != sh.Net {
		return Entry{}, errors.New("the register changed since this sheet was shown (another window may have added a job or a deduction); look at the sheet again before posting")
	}
	p := Payment{Gang: gang, GangName: sh.GangName, Board: sh.Board, From: sh.From, Through: through, PaidOn: paidOn,
		Gross: sh.Gross, Deducted: sh.Deducted, Net: sh.Net, Levy: sh.Levy, LevyRates: sh.LevyRates, MinWage: sh.MinWage,
		DeductionCapPct: sh.DeductionCap.Value, FineCapPct: sh.FineCap.Value, Confirmed: confirmedBy}
	for _, j := range sh.Jobs {
		p.Jobs = append(p.Jobs, j.Seq)
	}
	for _, l := range sh.Lines {
		p.Lines = append(p.Lines, l.PayLine)
	}
	return b.add(Entry{Kind: KindPayment, Payment: &p}, now)
}

// Balance is where a hamal stands today.
type Balance struct {
	Hamal       int    `json:"hamal"`
	Name        string `json:"name"`
	Gang        string `json:"gang"`
	Unpaid      Paise  `json:"unpaid"`
	AdvanceOwed Paise  `json:"advanceOwed"`
	Pending     Paise  `json:"pending"`
	Left        bool   `json:"left"`
}

// Balances lists every hamal: unpaid earnings, advances owed, deductions
// waiting (fines only while still recoverable on today's date). All three are
// worked out from the entries, never stored.
func (st *State) Balances(today Date) []Balance {
	out := []Balance{}
	for id, h := range st.Hamals {
		b := Balance{Hamal: id, Name: h.Name, Gang: st.Gangs[h.Gang].Name, AdvanceOwed: st.AdvanceOwed(id), Left: h.Left}
		used := st.consumedBy(id)
		fines, _ := st.finesDue(id, "", today)
		b.Pending = fines + st.moneyTotal(id, Damage, "") + st.moneyTotal(id, Other, "") - used.damage - used.other
		for seq, j := range st.Jobs {
			if _, paid := st.PaidBy[seq]; paid {
				continue
			}
			for i, part := range Split(j.Amount(), len(j.Members)) {
				if j.Members[i] == id {
					b.Unpaid += part
				}
			}
		}
		out = append(out, b)
	}
	sort.Slice(out, func(a, c int) bool { return out[a].Hamal < out[c].Hamal })
	return out
}

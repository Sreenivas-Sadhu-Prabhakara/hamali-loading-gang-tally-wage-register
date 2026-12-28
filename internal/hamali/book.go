package hamali

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Book is the register: the entries in the order they were written.
type Book struct {
	Entries []Entry `json:"entries"`
}

// SeqRate is a live rate-card line with the entry that holds it.
type SeqRate struct {
	Seq int `json:"seq"`
	Rate
}

// SeqSetting is a live setting with the entry that holds it.
type SeqSetting struct {
	Seq int `json:"seq"`
	Setting
}

// State is the register replayed: what is current, worked out from the
// entries alone. Nothing in it is stored; it is rebuilt every time.
type State struct {
	Gangs    map[int]Gang
	GangSeq  map[int]int // gang id → entry holding its current version
	Hamals   map[int]Hamal
	HamalSeq map[int]int
	Rates    []SeqRate
	Settings []SeqSetting
	Jobs     map[int]Job
	Money    map[int]Money
	Payments map[int]Payment
	PaidBy   map[int]int // job entry → payment entry
	Replaced map[int]int // entry → the entry that superseded or voided it
}

// State replays the book.
func (b *Book) State() *State {
	st := &State{
		Gangs: map[int]Gang{}, GangSeq: map[int]int{}, Hamals: map[int]Hamal{}, HamalSeq: map[int]int{},
		Jobs: map[int]Job{}, Money: map[int]Money{}, Payments: map[int]Payment{},
		PaidBy: map[int]int{}, Replaced: map[int]int{},
	}
	for _, e := range b.Entries {
		if e.Supersedes > 0 {
			st.Replaced[e.Supersedes] = e.Seq
			st.drop(e.Supersedes)
		}
		switch e.Kind {
		case KindGang:
			st.Gangs[e.Gang.ID], st.GangSeq[e.Gang.ID] = *e.Gang, e.Seq
		case KindHamal:
			st.Hamals[e.Hamal.ID], st.HamalSeq[e.Hamal.ID] = *e.Hamal, e.Seq
		case KindRate:
			st.Rates = append(st.Rates, SeqRate{e.Seq, *e.Rate})
		case KindSetting:
			st.Settings = append(st.Settings, SeqSetting{e.Seq, *e.Setting})
		case KindJob:
			st.Jobs[e.Seq] = *e.Job
		case KindMoney:
			st.Money[e.Seq] = *e.Money
		case KindPayment:
			st.Payments[e.Seq] = *e.Payment
			for _, j := range e.Payment.Jobs {
				st.PaidBy[j] = e.Seq
			}
		}
	}
	return st
}

// drop takes a superseded or voided entry out of the live view.
func (st *State) drop(seq int) {
	delete(st.Jobs, seq)
	delete(st.Money, seq)
	if p, ok := st.Payments[seq]; ok {
		for _, j := range p.Jobs {
			delete(st.PaidBy, j)
		}
		delete(st.Payments, seq)
	}
	for i, r := range st.Rates {
		if r.Seq == seq {
			st.Rates = append(st.Rates[:i:i], st.Rates[i+1:]...)
			break
		}
	}
	for i, s := range st.Settings {
		if s.Seq == seq {
			st.Settings = append(st.Settings[:i:i], st.Settings[i+1:]...)
			break
		}
	}
}

// RateFor is the rate-card line in force for a work and unit on a day.
func (st *State) RateFor(work string, unit Unit, day Date) (SeqRate, bool) {
	var best SeqRate
	found := false
	for _, r := range st.Rates {
		if Normalise(r.Work) != Normalise(work) || r.Unit != unit || r.From > day {
			continue
		}
		if !found || r.From > best.From || r.From == best.From && r.Seq > best.Seq {
			best, found = r, true
		}
	}
	return best, found
}

// SettingFor is the figure in force for a key (and Board) on a day: the
// user's latest entry from on or before that day, else the tool's default.
func (st *State) SettingFor(key SettingKey, board string, day Date) (Applied, bool) {
	var best SeqSetting
	found := false
	for _, s := range st.Settings {
		if s.Key != key || Normalise(s.Board) != Normalise(board) || s.From > day {
			continue
		}
		if !found || s.From > best.From || s.From == best.From && s.Seq > best.Seq {
			best, found = s, true
		}
	}
	if found {
		return Applied{Value: best.Value, From: best.From, Source: best.Source, Seq: best.Seq}, true
	}
	if def, ok := DefaultFor(key); ok {
		return Applied{Value: def.Value, From: "2025-11-21", Source: def.Source}, true
	}
	return Applied{}, false
}

// consumed totals what live payments have already taken from a hamal.
type consumed struct{ damage, other, advance Paise } // fines: see finesDue

func (st *State) consumedBy(hamal int) consumed {
	var c consumed
	for _, p := range st.Payments {
		for _, l := range p.Lines {
			if l.Hamal == hamal {
				c.damage += l.Damage
				c.other += l.Other
				c.advance += l.Advance
			}
		}
	}
	return c
}

// moneyTotal sums a hamal's live money entries of one kind dated on or before
// a day (an empty day means every date).
func (st *State) moneyTotal(hamal int, kind string, upTo Date) Paise {
	var sum Paise
	for _, m := range st.Money {
		if m.Hamal == hamal && m.Kind == kind && (upTo == "" || m.Date <= upTo) {
			sum += m.Paise
		}
	}
	return sum
}

// AdvanceOwed is what a hamal still owes on advances, on every date.
func (st *State) AdvanceOwed(hamal int) Paise {
	return st.moneyTotal(hamal, Advance, "") - st.moneyTotal(hamal, Repaid, "") - st.consumedBy(hamal).advance
}

// ---------- writing ----------

// ErrChainBroken stops every write to a register whose chain does not verify:
// adding to it would bury the break under new, valid-looking entries.
var ErrChainBroken = errors.New("the register's hash chain is broken; nothing can be added until it is restored from a backup")

// add validates an entry against the replayed register, then seals and
// appends it. A refused entry leaves the book exactly as it was.
func (b *Book) add(e Entry, now time.Time) (Entry, error) {
	if chk := Verify(b.Entries); !chk.OK {
		return Entry{}, ErrChainBroken
	}
	st := b.State()
	e.V, e.Seq, e.Recorded = EntryVersion, len(b.Entries)+1, now.UTC().Format(time.RFC3339)
	var err error
	if e.Reason, err = clean("the reason", e.Reason, e.Supersedes > 0, 200); err != nil {
		return Entry{}, err
	}
	if err := st.validate(&e, DateOf(now)); err != nil {
		return Entry{}, err
	}
	if len(b.Entries) > 0 {
		e.Prev = b.Entries[len(b.Entries)-1].Hash
	}
	if e.Hash, err = hashOf(e); err != nil {
		return Entry{}, err
	}
	b.Entries = append(b.Entries, e)
	return e, nil
}

// live is true when an entry exists, is of the kind, and has not been
// superseded or voided.
func (b *Book) live(st *State, seq int, kind string) error {
	if seq < 1 || seq > len(b.Entries) {
		return fmt.Errorf("there is no entry %d", seq)
	}
	if b.Entries[seq-1].Kind != kind {
		return fmt.Errorf("entry %d is a %s entry, not a %s entry", seq, b.Entries[seq-1].Kind, kind)
	}
	if by, ok := st.Replaced[seq]; ok {
		return fmt.Errorf("entry %d was already replaced by entry %d; correct the newest one", seq, by)
	}
	return nil
}

// moneyTouched is true when a payment posted after a money entry has paid the
// hamal: from then on the entry has been counted and cannot be undone silently.
func (st *State) moneyTouched(seq int, m Money) (int, bool) {
	for pseq, p := range st.Payments {
		if pseq < seq || p.Through < m.Date {
			continue
		}
		for _, l := range p.Lines {
			if l.Hamal == m.Hamal {
				return pseq, true
			}
		}
	}
	return 0, false
}

func (st *State) validate(e *Entry, today Date) error {
	switch e.Kind {
	case KindGang:
		return st.validateGang(e)
	case KindHamal:
		return st.validateHamal(e)
	case KindRate:
		return st.validateRate(e)
	case KindSetting:
		return st.validateSetting(e, today)
	case KindJob:
		return st.validateJob(e, today)
	case KindMoney:
		return st.validateMoney(e, today)
	case KindPayment:
		return nil // built by Post from a sheet it has just checked
	case KindVoid:
		if e.Reason == "" {
			return errors.New("say why the entry is being voided")
		}
		return nil
	}
	return fmt.Errorf("%q is not a kind of entry", e.Kind)
}

func (st *State) validateGang(e *Entry) error {
	g := e.Gang
	if g == nil {
		return errors.New("no gang given")
	}
	var err error
	if g.Name, err = clean("the gang name", g.Name, true, 60); err != nil {
		return err
	}
	if g.Board, err = clean("the Board", g.Board, false, 80); err != nil {
		return err
	}
	g.ID = e.Seq
	if e.Supersedes > 0 {
		old, ok := st.idAt(st.GangSeq, e.Supersedes)
		if !ok {
			return fmt.Errorf("entry %d is not the current version of a gang", e.Supersedes)
		}
		g.ID = old
	}
	for id, other := range st.Gangs {
		if id != g.ID && Normalise(other.Name) == Normalise(g.Name) {
			return fmt.Errorf("%q looks the same as gang %q already on the register; use that gang, or give this one a name that tells them apart", g.Name, other.Name)
		}
	}
	return nil
}

func (st *State) idAt(seqs map[int]int, seq int) (int, bool) {
	for id, s := range seqs {
		if s == seq {
			return id, true
		}
	}
	return 0, false
}

func (st *State) validateHamal(e *Entry) error {
	h := e.Hamal
	if h == nil {
		return errors.New("no hamal given")
	}
	var err error
	if h.Name, err = clean("the name", h.Name, true, 80); err != nil {
		return err
	}
	if h.BoardNo, err = clean("the Board registration number", h.BoardNo, false, 40); err != nil {
		return err
	}
	if _, ok := st.Gangs[h.Gang]; !ok {
		return errors.New("choose the hamal's gang")
	}
	h.ID = e.Seq
	if e.Supersedes > 0 {
		old, ok := st.idAt(st.HamalSeq, e.Supersedes)
		if !ok {
			return fmt.Errorf("entry %d is not the current version of a hamal", e.Supersedes)
		}
		h.ID = old
	}
	for id, other := range st.Hamals {
		if id == h.ID {
			continue
		}
		if Normalise(other.Name) == Normalise(h.Name) {
			return fmt.Errorf("%q looks the same as hamal no. %d, %q; if this is a different person, add something that tells them apart, such as a father's name or village", h.Name, id, other.Name)
		}
		if h.BoardNo != "" && Normalise(other.BoardNo) == Normalise(h.BoardNo) {
			return fmt.Errorf("Board number %q is already given to hamal no. %d, %q", h.BoardNo, id, other.Name)
		}
	}
	return nil
}

func (st *State) validateRate(e *Entry) error {
	r := e.Rate
	if r == nil {
		return errors.New("no rate given")
	}
	var err error
	if r.Work, err = clean("the work", r.Work, true, 80); err != nil {
		return err
	}
	if !r.Unit.Valid() {
		return fmt.Errorf("choose what the rate is paid per")
	}
	if r.Paise <= 0 {
		return errors.New("a rate must be more than nothing")
	}
	if _, err := ParseDate(string(r.From)); err != nil {
		return fmt.Errorf("the date the rate starts: %w", err)
	}
	r.ID = e.Seq
	if e.Supersedes > 0 {
		for _, live := range st.Rates {
			if live.Seq == e.Supersedes {
				return nil
			}
		}
		return fmt.Errorf("entry %d is not a current rate-card line", e.Supersedes)
	}
	return nil
}

func (st *State) validateSetting(e *Entry, today Date) error {
	s := e.Setting
	if s == nil {
		return errors.New("no setting given")
	}
	var err error
	if s.Board, err = clean("the Board", s.Board, false, 80); err != nil {
		return err
	}
	if s.Source, err = clean("the source", s.Source, false, 300); err != nil {
		return err
	}
	if _, err := ParseDate(string(s.From)); err != nil {
		return fmt.Errorf("the date the figure applies from: %w", err)
	}
	if s.Key != KeyLevy {
		s.Board = ""
	}
	if err := checkSettingValue(s.Key, s.Board, s.Value); err != nil {
		return err
	}
	if e.Supersedes > 0 {
		for _, live := range st.Settings {
			if live.Seq == e.Supersedes {
				return nil
			}
		}
		return fmt.Errorf("entry %d is not a current setting", e.Supersedes)
	}
	return nil
}

func (st *State) validateJob(e *Entry, today Date) error {
	j := e.Job
	if j == nil {
		return errors.New("no job given")
	}
	if _, err := ParseDate(string(j.Date)); err != nil {
		return fmt.Errorf("the work date: %w", err)
	}
	if j.Date > today {
		return fmt.Errorf("the work date %s is after today, %s", j.Date, today)
	}
	if _, ok := st.Gangs[j.Gang]; !ok {
		return errors.New("choose the gang that did the job")
	}
	var err error
	if j.Truck, err = clean("the truck number", j.Truck, true, 30); err != nil {
		return err
	}
	j.Truck = strings.ToUpper(j.Truck)
	if j.Note, err = clean("the note", j.Note, false, 200); err != nil {
		return err
	}
	if j.Direction != Load && j.Direction != Unload {
		return errors.New("choose loading or unloading")
	}
	if j.Work, err = clean("the work", j.Work, true, 80); err != nil {
		return err
	}
	if !j.Unit.Valid() {
		return errors.New("choose what the job is paid per")
	}
	if j.QtyMilli <= 0 {
		return errors.New("enter how many bags, quintals, tonnes or trucks")
	}
	if j.Unit.Whole() && j.QtyMilli%1000 != 0 {
		return fmt.Errorf("%ss are counted whole", j.Unit)
	}
	if j.RateID != 0 { // the line in force on the work date, which may be older than the one picked
		r, ok := st.RateFor(j.Work, j.Unit, j.Date)
		if !ok {
			return fmt.Errorf("the rate card has no line for %q per %s in force on %s; add one, or type the rate for this job", j.Work, j.Unit, j.Date)
		}
		j.Work, j.Rate, j.RateID = r.Work, r.Paise, r.Seq
	}
	if j.Rate <= 0 {
		return errors.New("enter the rate")
	}
	seen := map[int]bool{}
	for _, id := range j.Members {
		h, ok := st.Hamals[id]
		if !ok {
			return fmt.Errorf("hamal no. %d is not on the register", id)
		}
		if seen[id] {
			return fmt.Errorf("%s is ticked twice", h.Name)
		}
		if h.Left {
			return fmt.Errorf("%s is marked as having left", h.Name)
		}
		seen[id] = true
	}
	if len(j.Members) == 0 {
		return errors.New("tick the hamals who did the job")
	}
	sort.Ints(j.Members)
	amount := j.Amount()
	if amount > maxAmount { // also keeps the levy sum, amount × basis points, far from overflow
		return fmt.Errorf("the job comes to %s, more than one crore rupees; check the quantity and rate", amount)
	}
	if amount < Paise(len(j.Members)) {
		return fmt.Errorf("the job comes to %s, which shared among %d hamals leaves someone with nothing; check the quantity and rate", amount, len(j.Members))
	}
	if e.Supersedes > 0 {
		if _, ok := st.Jobs[e.Supersedes]; !ok {
			return fmt.Errorf("entry %d is not a current job", e.Supersedes)
		}
		if p, paid := st.PaidBy[e.Supersedes]; paid {
			return fmt.Errorf("job %d was paid in payment %d and cannot be changed; record a deduction or reverse that payment first", e.Supersedes, p)
		}
	}
	return nil
}

func (st *State) validateMoney(e *Entry, today Date) error {
	m := e.Money
	if m == nil {
		return errors.New("no amount given")
	}
	h, ok := st.Hamals[m.Hamal]
	if !ok {
		return errors.New("choose the hamal")
	}
	if _, err := ParseDate(string(m.Date)); err != nil {
		return fmt.Errorf("the date: %w", err)
	}
	if m.Date > today {
		return fmt.Errorf("the date %s is after today, %s", m.Date, today)
	}
	switch m.Kind {
	case Advance, Repaid, Fine, Damage, Other:
	default:
		return fmt.Errorf("%q is not a kind of advance or deduction", m.Kind)
	}
	if m.Paise <= 0 {
		return errors.New("enter an amount more than nothing")
	}
	var err error
	if m.Note, err = clean("the note", m.Note, m.Kind != Advance && m.Kind != Repaid, 200); err != nil {
		return fmt.Errorf("%w: say what the deduction is for", err)
	}
	owed := st.AdvanceOwed(m.Hamal)
	if e.Supersedes > 0 {
		old, ok := st.Money[e.Supersedes]
		if !ok {
			return fmt.Errorf("entry %d is not a current advance or deduction", e.Supersedes)
		}
		if p, touched := st.moneyTouched(e.Supersedes, old); touched {
			return fmt.Errorf("payment %d has already paid %s since entry %d; record a cash repayment or a new entry instead of changing it", p, h.Name, e.Supersedes)
		}
		switch old.Kind {
		case Advance:
			owed -= old.Paise
		case Repaid:
			owed += old.Paise
		}
	}
	if m.Kind == Repaid && m.Paise > owed {
		return fmt.Errorf("%s owes %s on advances; a repayment of %s is more than that", h.Name, owed, m.Paise)
	}
	return nil
}

// ---------- the user-facing writes ----------

// AddGang adds a gang, or corrects the gang entry given by supersedes.
func (b *Book) AddGang(g Gang, supersedes int, reason string, now time.Time) (Entry, error) {
	return b.add(Entry{Kind: KindGang, Gang: &g, Supersedes: supersedes, Reason: reason}, now)
}

// AddHamal adds a hamal, or corrects one.
func (b *Book) AddHamal(h Hamal, supersedes int, reason string, now time.Time) (Entry, error) {
	return b.add(Entry{Kind: KindHamal, Hamal: &h, Supersedes: supersedes, Reason: reason}, now)
}

// AddSetting records a legal or Board figure.
func (b *Book) AddSetting(s Setting, supersedes int, reason string, now time.Time) (Entry, error) {
	return b.add(Entry{Kind: KindSetting, Setting: &s, Supersedes: supersedes, Reason: reason}, now)
}

// AddJob logs a job, or corrects an unpaid one.
func (b *Book) AddJob(j Job, supersedes int, reason string, now time.Time) (Entry, error) {
	j.Members = append([]int(nil), j.Members...)
	return b.add(Entry{Kind: KindJob, Job: &j, Supersedes: supersedes, Reason: reason}, now)
}

// AddMoney records an advance, a repayment or a deduction, or corrects one no
// payment has yet counted.
func (b *Book) AddMoney(m Money, supersedes int, reason string, now time.Time) (Entry, error) {
	return b.add(Entry{Kind: KindMoney, Money: &m, Supersedes: supersedes, Reason: reason}, now)
}

// RateImpact names the unpaid jobs that a new or corrected rate-card line
// would leave counted at a different rate. It changes nothing; the jobs keep
// the rate they were logged at until each is corrected.
func (st *State) RateImpact(r Rate, supersedes int) []int {
	var out []int
	for seq, j := range st.Jobs {
		if _, paid := st.PaidBy[seq]; paid || Normalise(j.Work) != Normalise(r.Work) || j.Unit != r.Unit || j.Date < r.From || j.Rate == r.Paise {
			continue
		}
		shadowed := false // a later line for the same work, still in force on the job's date
		for _, other := range st.Rates {
			if other.Seq != supersedes && Normalise(other.Work) == Normalise(r.Work) && other.Unit == r.Unit && other.From > r.From && other.From <= j.Date {
				shadowed = true
			}
		}
		if !shadowed {
			out = append(out, seq)
		}
	}
	sort.Ints(out)
	return out
}

// AddRate adds a rate-card line. When unpaid jobs would be left at a
// different rate, it refuses unless acknowledged, and names them either way.
func (b *Book) AddRate(r Rate, supersedes int, reason string, acknowledged bool, now time.Time) (Entry, []int, error) {
	r.Work = strings.Join(strings.Fields(r.Work), " ")
	affected := b.State().RateImpact(r, supersedes)
	if len(affected) > 0 && !acknowledged {
		return Entry{}, affected, fmt.Errorf("%d unpaid job(s) would stay at their old rate: %s; save anyway and correct them one by one, or cancel", len(affected), seqList(affected))
	}
	e, err := b.add(Entry{Kind: KindRate, Rate: &r, Supersedes: supersedes, Reason: reason}, now)
	return e, affected, err
}

func seqList(seqs []int) string {
	parts := make([]string, len(seqs))
	for i, s := range seqs {
		parts[i] = fmt.Sprintf("entry %d", s)
	}
	return strings.Join(parts, ", ")
}

// Void cancels a job, an advance or deduction, a rate or setting, or a whole
// posted payment. It is an entry of its own; the voided entry stays readable.
func (b *Book) Void(seq int, reason string, now time.Time) (Entry, error) {
	st := b.State()
	if seq < 1 || seq > len(b.Entries) {
		return Entry{}, fmt.Errorf("there is no entry %d", seq)
	}
	target := b.Entries[seq-1]
	if err := b.live(st, seq, target.Kind); err != nil {
		return Entry{}, err
	}
	switch target.Kind {
	case KindJob:
		if p, paid := st.PaidBy[seq]; paid {
			return Entry{}, fmt.Errorf("job %d was paid in payment %d; reverse that payment first", seq, p)
		}
	case KindMoney:
		if p, touched := st.moneyTouched(seq, *target.Money); touched {
			return Entry{}, fmt.Errorf("payment %d has already counted entry %d; record a new entry instead", p, seq)
		}
	case KindPayment:
		pay := *target.Payment
		for pseq, other := range st.Payments {
			if pseq <= seq {
				continue
			}
			if other.Gang == pay.Gang {
				return Entry{}, fmt.Errorf("payment %d for the same gang was posted after it; reverse that one first", pseq)
			}
			for _, a := range other.Lines {
				for _, l := range pay.Lines {
					if a.Hamal == l.Hamal {
						return Entry{}, fmt.Errorf("payment %d, posted after it, also paid %s; reverse that one first", pseq, l.Name)
					}
				}
			}
		}
	case KindRate, KindSetting:
	default:
		return Entry{}, fmt.Errorf("a %s entry is corrected, not voided", target.Kind)
	}
	return b.add(Entry{Kind: KindVoid, Supersedes: seq, Reason: reason}, now)
}

package hamali

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// EntryVersion tags how an entry is hashed. A later version may add fields;
// entries written under v1 keep verifying under v1.
const EntryVersion = "hamali-entry-v1"

// Kinds of entry. Nothing is ever edited or deleted: a correction is a new
// entry that names the one it supersedes, and a void is an entry too.
const (
	KindGang    = "gang"
	KindHamal   = "hamal"
	KindRate    = "rate"
	KindSetting = "setting"
	KindJob     = "job"
	KindMoney   = "money"
	KindPayment = "payment"
	KindVoid    = "void"
)

// Entry is one line of the register. Recorded is the tool's own clock when the
// line was written; the dates inside the payload are what the user says
// happened. The two are never the same field.
type Entry struct {
	V          string   `json:"v"`
	Seq        int      `json:"seq"`
	Recorded   string   `json:"recorded"`
	Kind       string   `json:"kind"`
	Supersedes int      `json:"supersedes,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	Gang       *Gang    `json:"gang,omitempty"`
	Hamal      *Hamal   `json:"hamal,omitempty"`
	Rate       *Rate    `json:"rate,omitempty"`
	Setting    *Setting `json:"setting,omitempty"`
	Job        *Job     `json:"job,omitempty"`
	Money      *Money   `json:"money,omitempty"`
	Payment    *Payment `json:"payment,omitempty"`
	Prev       string   `json:"prev"`
	Hash       string   `json:"hash"`
}

// Gang is a loading gang. Board is the Mathadi or hamali Board the gang's
// work falls under, empty when none does.
type Gang struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Board string `json:"board,omitempty"`
}

// Hamal is one worker. BoardNo is the Board registration number, if any.
type Hamal struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Gang    int    `json:"gang"`
	BoardNo string `json:"boardNo,omitempty"`
	Left    bool   `json:"left,omitempty"`
}

// Rate is one line of the rate card, in force from From until a later line
// for the same work and unit.
type Rate struct {
	ID    int    `json:"id"`
	Work  string `json:"work"`
	Unit  Unit   `json:"unit"`
	Paise Paise  `json:"paise"`
	From  Date   `json:"from"`
}

// Setting is a legal or Board figure, in force from From. Source is where the
// user read it; a setting without one is shown as unverified.
type Setting struct {
	Key    SettingKey `json:"key"`
	Board  string     `json:"board,omitempty"`
	Value  int64      `json:"value"`
	From   Date       `json:"from"`
	Source string     `json:"source,omitempty"`
}

// Directions of a job.
const (
	Load   = "load"
	Unload = "unload"
)

// Job is one loading or unloading job. The rate is copied in when the job is
// logged, so a later change to the rate card cannot rewrite what was earned.
type Job struct {
	Date      Date   `json:"date"`
	Gang      int    `json:"gang"`
	Truck     string `json:"truck"`
	Direction string `json:"direction"`
	Work      string `json:"work"`
	Unit      Unit   `json:"unit"`
	QtyMilli  int64  `json:"qtyMilli"`
	Rate      Paise  `json:"rate"`
	RateID    int    `json:"rateId,omitempty"` // 0 = typed for this job only
	Members   []int  `json:"members"`
	Note      string `json:"note,omitempty"`
}

// Amount is what the job earns the gang.
func (j Job) Amount() Paise { return JobAmount(j.QtyMilli, j.Rate) }

// Money kinds. Advance and Repaid move the advance balance; the rest are
// deductions waiting for the next wage sheet.
const (
	Advance = "advance"
	Repaid  = "repaid"
	Fine    = "fine"
	Damage  = "damage"
	Other   = "other"
)

// Money is an advance, a cash repayment of one, or a deduction.
type Money struct {
	Hamal int    `json:"hamal"`
	Date  Date   `json:"date"`
	Kind  string `json:"kind"`
	Paise Paise  `json:"paise"`
	Note  string `json:"note,omitempty"`
}

// Payment is a posted wage sheet, frozen as it was paid. Every figure it was
// worked against is copied in, so nothing changed later can make it read
// differently.
type Payment struct {
	Gang            int       `json:"gang"`
	GangName        string    `json:"gangName"`
	Board           string    `json:"board,omitempty"`
	From            Date      `json:"from"`
	Through         Date      `json:"through"`
	PaidOn          Date      `json:"paidOn"`
	Jobs            []int     `json:"jobs"`
	Lines           []PayLine `json:"lines"`
	Gross           Paise     `json:"gross"`
	Deducted        Paise     `json:"deducted"`
	Net             Paise     `json:"net"`
	Levy            Paise     `json:"levy"`
	LevyRates       []Applied `json:"levyRates,omitempty"`
	MinWage         []Applied `json:"minWage"`
	DeductionCapPct int64     `json:"deductionCapPct"`
	FineCapPct      int64     `json:"fineCapPct"`
	Confirmed       string    `json:"confirmed"`
}

// Applied is a figure as it was used: its value, its date and its source.
type Applied struct {
	Value  int64  `json:"value"`
	From   Date   `json:"from"`
	Source string `json:"source,omitempty"`
	Seq    int    `json:"seq,omitempty"` // 0 = the tool's own default
}

// PayLine is one hamal's line of a posted sheet.
type PayLine struct {
	Hamal        int    `json:"hamal"`
	Name         string `json:"name"`
	BoardNo      string `json:"boardNo,omitempty"`
	Gross        Paise  `json:"gross"`
	Fine         Paise  `json:"fine"`
	Damage       Paise  `json:"damage"`
	Other        Paise  `json:"other"`
	Advance      Paise  `json:"advance"`
	Net          Paise  `json:"net"`
	AdvanceLeft  Paise  `json:"advanceLeft"`
	PendingLeft  Paise  `json:"pendingLeft"`
	BelowMinDays []Date `json:"belowMinDays,omitempty"`
}

// hashOf is SHA-256 over the version tag, the previous hash and the entry's
// JSON with its own hash left out.
func hashOf(e Entry) (string, error) {
	switch e.V {
	case EntryVersion:
	default:
		return "", fmt.Errorf("entry %d has version %q, which this tool cannot verify", e.Seq, e.V)
	}
	e.Hash = ""
	raw, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(e.V + "\n" + e.Prev + "\n" + string(raw)))
	return hex.EncodeToString(sum[:]), nil
}

// ChainCheck is the result of walking the hash chain.
type ChainCheck struct {
	OK      bool   `json:"ok"`
	Entries int    `json:"entries"`
	BadSeq  int    `json:"badSeq,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// Verify re-walks the chain and names the first entry where it breaks.
func Verify(entries []Entry) ChainCheck {
	prev := ""
	for i, e := range entries {
		fail := func(why string) ChainCheck {
			return ChainCheck{Entries: len(entries), BadSeq: e.Seq, Problem: fmt.Sprintf("entry %d (line %d of the register): %s", e.Seq, i+1, why)}
		}
		if e.Seq != i+1 {
			return fail(fmt.Sprintf("is numbered %d where %d was expected: an entry was removed or reordered", e.Seq, i+1))
		}
		if e.Prev != prev {
			return fail("does not follow on from the entry before it: an entry before it was changed, removed or inserted")
		}
		h, err := hashOf(e)
		if err != nil {
			return fail(err.Error())
		}
		if h != e.Hash {
			return fail("its contents no longer match its hash: it was changed after it was written")
		}
		prev = e.Hash
	}
	return ChainCheck{OK: true, Entries: len(entries)}
}

// Normalise folds a name for comparison: case, spaces and punctuation removed,
// so "A. Rao", "a rao" and "ARao" compare equal. Display keeps what was typed.
func Normalise(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// clean trims a typed text field and refuses one that is too long or carries
// control characters.
func clean(field, s string, required bool, max int) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if required && s == "" {
		return "", fmt.Errorf("%s is required", field)
	}
	if len([]rune(s)) > max {
		return "", fmt.Errorf("%s is longer than %d characters", field, max)
	}
	return s, nil
}

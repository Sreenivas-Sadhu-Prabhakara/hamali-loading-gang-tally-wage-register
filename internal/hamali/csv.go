package hamali

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"sort"
	"strings"
)

// RegisterNotice heads every export. The layout is this tool's own.
const RegisterNotice = "Working wage register from the Hamali Loading-Gang Tally (Open MSME). This is the tool's OWN layout, not the prescribed form: check it against the current Form IV (wages register) of your State's Code on Wages rules and your Board's register before you rely on it or file it."

// cell keeps a typed name from being read as a spreadsheet formula.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// RegisterCSV is every posted payment, one row per hamal per payment, oldest
// first. A payment that was later reversed is kept and marked, never dropped.
func (b *Book) RegisterCSV() ([]byte, error) {
	st := b.State()
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	rows := [][]string{}
	if chk := Verify(b.Entries); !chk.OK { // an export must not read as a clean register
		rows = append(rows, []string{"WARNING: the register's hash chain is broken at " + chk.Problem + ". The figures below may have been changed after they were written; restore the data file from a backup."})
	}
	rows = append(rows, [][]string{
		{RegisterNotice},
		{"Payment entry", "Status", "Paid on", "Work from", "Work through", "Gang", "Board", "Hamal no.", "Hamal", "Board reg. no.",
			"Gross wages (Rs)", "Fines (Rs)", "Damage or loss (Rs)", "Other deductions (Rs)", "Advance recovered (Rs)", "Net paid (Rs)",
			"Advance still owed (Rs)", "Deductions carried (Rs)", "Days below minimum wage", "Levy on this payment (Rs)", "Figures checked by"},
	}...)
	var seqs []int
	for _, e := range b.Entries {
		if e.Kind == KindPayment {
			seqs = append(seqs, e.Seq)
		}
	}
	sort.Ints(seqs)
	for _, seq := range seqs {
		p := b.Entries[seq-1].Payment
		status := "paid"
		if by, ok := st.Replaced[seq]; ok {
			status = fmt.Sprintf("REVERSED by entry %d", by)
		}
		for i, l := range p.Lines {
			levy := ""
			if i == 0 {
				levy = p.Levy.Plain()
			}
			rows = append(rows, []string{fmt.Sprint(seq), status, string(p.PaidOn), string(p.From), string(p.Through), cell(p.GangName), cell(p.Board),
				fmt.Sprint(l.Hamal), cell(l.Name), cell(l.BoardNo), l.Gross.Plain(), l.Fine.Plain(), l.Damage.Plain(), l.Other.Plain(),
				l.Advance.Plain(), l.Net.Plain(), l.AdvanceLeft.Plain(), l.PendingLeft.Plain(), joinDates(l.BelowMinDays), levy, cell(p.Confirmed)})
		}
	}
	if err := w.WriteAll(rows); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

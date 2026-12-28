package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/hamali-loading-gang-tally-wage-register/internal/hamali"
)

const maxBodyBytes = 1 << 20

// Server wires the local interface and the JSON API over one Store. Every
// typed number arrives as text and is parsed here, by the one strict parser.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router. now is the clock, so tests can fix the day.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/jobs", s.handleJobs)
	s.mux.HandleFunc("GET /api/entries", s.handleEntries)
	s.mux.HandleFunc("GET /api/sheet", s.handleSheet)
	s.mux.HandleFunc("GET /api/register.csv", s.handleCSV)
	s.mux.HandleFunc("POST /api/gang", s.handleGang)
	s.mux.HandleFunc("POST /api/hamal", s.handleHamal)
	s.mux.HandleFunc("POST /api/rate", s.handleRate)
	s.mux.HandleFunc("POST /api/setting", s.handleSetting)
	s.mux.HandleFunc("POST /api/job", s.handleJob)
	s.mux.HandleFunc("POST /api/money", s.handleMoney)
	s.mux.HandleFunc("POST /api/void", s.handleVoid)
	s.mux.HandleFunc("POST /api/pay", s.handlePay)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

// ---------- reads ----------

type gangView struct {
	ID    int    `json:"id"`
	Seq   int    `json:"seq"`
	Name  string `json:"name"`
	Board string `json:"board"`
}

type hamalView struct {
	hamali.Hamal
	Seq      int    `json:"seq"`
	GangName string `json:"gangName"`
}

type stateResponse struct {
	Today    hamali.Date         `json:"today"`
	DataFile string              `json:"dataFile"`
	Chain    hamali.ChainCheck   `json:"chain"`
	Gangs    []gangView          `json:"gangs"`
	Hamals   []hamalView         `json:"hamals"`
	Rates    []hamali.SeqRate    `json:"rates"`
	Settings []hamali.SeqSetting `json:"settings"`
	Defaults []hamali.Rule       `json:"defaults"`
	Balances []hamali.Balance    `json:"balances"`
	Units    []hamali.Unit       `json:"units"`
	Notice   string              `json:"notice"`
	Payments []paymentView       `json:"payments"`
	Money    []moneyView         `json:"money"`
}

type paymentView struct {
	Seq        int            `json:"seq"`
	Recorded   string         `json:"recorded"`
	ReversedBy int            `json:"reversedBy,omitempty"`
	Payment    hamali.Payment `json:"payment"`
}

type moneyView struct {
	Seq      int          `json:"seq"`
	Recorded string       `json:"recorded"`
	Money    hamali.Money `json:"money"`
	Name     string       `json:"name"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Today: hamali.DateOf(s.now()), DataFile: s.store.Path(), Defaults: hamali.Defaults,
		Units: hamali.Units(), Notice: hamali.RegisterNotice, Gangs: []gangView{}, Hamals: []hamalView{},
		Payments: []paymentView{}, Money: []moneyView{}}
	s.store.Read(func(b *hamali.Book) {
		out.Chain = hamali.Verify(b.Entries)
		st := b.State()
		for id, g := range st.Gangs {
			out.Gangs = append(out.Gangs, gangView{ID: id, Seq: st.GangSeq[id], Name: g.Name, Board: g.Board})
		}
		sort.Slice(out.Gangs, func(i, j int) bool { return out.Gangs[i].ID < out.Gangs[j].ID })
		for id, h := range st.Hamals {
			out.Hamals = append(out.Hamals, hamalView{Hamal: h, Seq: st.HamalSeq[id], GangName: st.Gangs[h.Gang].Name})
		}
		sort.Slice(out.Hamals, func(i, j int) bool { return out.Hamals[i].ID < out.Hamals[j].ID })
		out.Rates = append([]hamali.SeqRate{}, st.Rates...)
		out.Settings = append([]hamali.SeqSetting{}, st.Settings...)
		out.Balances = st.Balances(out.Today)
		for _, e := range b.Entries {
			if e.Kind == hamali.KindPayment {
				out.Payments = append(out.Payments, paymentView{Seq: e.Seq, Recorded: e.Recorded, ReversedBy: st.Replaced[e.Seq], Payment: *e.Payment})
			}
		}
		for seq, m := range st.Money {
			out.Money = append(out.Money, moneyView{Seq: seq, Recorded: b.Entries[seq-1].Recorded, Money: m, Name: st.Hamals[m.Hamal].Name})
		}
		sort.Slice(out.Money, func(i, j int) bool { return out.Money[i].Seq > out.Money[j].Seq })
	})
	writeJSON(w, http.StatusOK, out)
}

type jobView struct {
	Seq      int            `json:"seq"`
	Recorded string         `json:"recorded"`
	Job      hamali.Job     `json:"job"`
	Amount   hamali.Paise   `json:"amount"`
	Shares   []hamali.Share `json:"shares"`
	GangName string         `json:"gangName"`
	PaidBy   int            `json:"paidBy,omitempty"`
}

func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	day, err := hamali.ParseDate(r.URL.Query().Get("date"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := []jobView{}
	s.store.Read(func(b *hamali.Book) {
		st := b.State()
		for seq, j := range st.Jobs {
			if j.Date != day {
				continue
			}
			v := jobView{Seq: seq, Recorded: b.Entries[seq-1].Recorded, Job: j, Amount: j.Amount(), GangName: st.Gangs[j.Gang].Name, PaidBy: st.PaidBy[seq]}
			for i, part := range hamali.Split(v.Amount, len(j.Members)) {
				v.Shares = append(v.Shares, hamali.Share{Hamal: j.Members[i], Name: st.Hamals[j.Members[i]].Name, Paise: part})
			}
			out = append(out, v)
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Seq > out[j].Seq })
	writeJSON(w, http.StatusOK, out)
}

type entryView struct {
	hamali.Entry
	ReplacedBy int    `json:"replacedBy,omitempty"`
	Summary    string `json:"summary"`
}

func (s *Server) handleEntries(w http.ResponseWriter, r *http.Request) {
	out := []entryView{}
	s.store.Read(func(b *hamali.Book) {
		st := b.State()
		for i := len(b.Entries) - 1; i >= 0; i-- {
			e := b.Entries[i]
			out = append(out, entryView{Entry: e, ReplacedBy: st.Replaced[e.Seq], Summary: summary(e, st)})
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func summary(e hamali.Entry, st *hamali.State) string {
	name := func(id int) string { return st.Hamals[id].Name }
	switch e.Kind {
	case hamali.KindGang:
		return fmt.Sprintf("Gang %q%s", e.Gang.Name, map[bool]string{true: ", Board: " + e.Gang.Board}[e.Gang.Board != ""])
	case hamali.KindHamal:
		return fmt.Sprintf("Hamal no. %d %q, gang %q%s", e.Hamal.ID, e.Hamal.Name, st.Gangs[e.Hamal.Gang].Name, map[bool]string{true: ", marked as left"}[e.Hamal.Left])
	case hamali.KindRate:
		return fmt.Sprintf("Rate: %s, %s per %s from %s", e.Rate.Work, e.Rate.Paise, e.Rate.Unit, e.Rate.From)
	case hamali.KindSetting:
		return fmt.Sprintf("Figure %s%s = %s from %s; source: %s", e.Setting.Key, map[bool]string{true: " (" + e.Setting.Board + ")"}[e.Setting.Board != ""], settingText(*e.Setting), e.Setting.From, orNone(e.Setting.Source))
	case hamali.KindJob:
		j := e.Job
		names := make([]string, len(j.Members))
		for i, id := range j.Members {
			names[i] = name(id)
		}
		return fmt.Sprintf("Job %s, truck %s, %s %s × %s = %s, by %s", j.Date, j.Truck, hamali.FormatQty(j.QtyMilli), j.Unit, j.Rate, j.Amount(), strings.Join(names, ", "))
	case hamali.KindMoney:
		return fmt.Sprintf("%s %s for %s on %s%s", e.Money.Kind, e.Money.Paise, name(e.Money.Hamal), e.Money.Date, map[bool]string{true: ": " + e.Money.Note}[e.Money.Note != ""])
	case hamali.KindPayment:
		p := e.Payment
		return fmt.Sprintf("Payment to %s for %s to %s, paid %s: gross %s, net %s, levy %s; figures checked by %s", p.GangName, p.From, p.Through, p.PaidOn, p.Gross, p.Net, p.Levy, p.Confirmed)
	case hamali.KindVoid:
		return fmt.Sprintf("Voids entry %d", e.Supersedes)
	}
	return e.Kind
}

func settingText(s hamali.Setting) string {
	if s.Key == hamali.KeyMinWage {
		return hamali.Paise(s.Value).String() + " a day"
	}
	if s.Key == hamali.KeyLevy {
		return hamali.BPString(s.Value) + "% of gross wages"
	}
	return fmt.Sprintf("%d%%", s.Value)
}

func orNone(s string) string {
	if s == "" {
		return "NONE RECORDED (unverified)"
	}
	return s
}

func (s *Server) handleSheet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	gang, _ := strconv.Atoi(q.Get("gang"))
	today := hamali.DateOf(s.now())
	through, paidOn := hamali.Date(q.Get("through")), hamali.Date(q.Get("paidOn"))
	if through == "" {
		through = today
	}
	if paidOn == "" {
		paidOn = today
	}
	var out hamali.Sheet
	var err error
	s.store.Read(func(b *hamali.Book) { out, err = b.State().ComputeSheet(gang, through, paidOn, today) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCSV(w http.ResponseWriter, r *http.Request) {
	var raw []byte
	var err error
	s.store.Read(func(b *hamali.Book) { raw, err = b.RegisterCSV() })
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// The filename carries the date only: never a name or a number of a worker.
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="wage-register-%s.csv"`, hamali.DateOf(s.now())))
	_, _ = w.Write(raw)
}

// ---------- writes ----------

type correction struct {
	Supersedes int    `json:"supersedes"`
	Reason     string `json:"reason"`
}

func (s *Server) write(w http.ResponseWriter, r *http.Request, body any, fn func(b *hamali.Book, now time.Time) (hamali.Entry, error)) {
	if err := decodeBody(r, body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved hamali.Entry
	err := s.store.Write(func(b *hamali.Book) error {
		var err error
		saved, err = fn(b, s.now())
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"seq": saved.Seq, "entry": saved})
}

func (s *Server) handleGang(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string `json:"name"`
		Board string `json:"board"`
		correction
	}
	s.write(w, r, &in, func(b *hamali.Book, now time.Time) (hamali.Entry, error) {
		return b.AddGang(hamali.Gang{Name: in.Name, Board: in.Board}, in.Supersedes, in.Reason, now)
	})
}

func (s *Server) handleHamal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    string `json:"name"`
		Gang    int    `json:"gang"`
		BoardNo string `json:"boardNo"`
		Left    bool   `json:"left"`
		correction
	}
	s.write(w, r, &in, func(b *hamali.Book, now time.Time) (hamali.Entry, error) {
		return b.AddHamal(hamali.Hamal{Name: in.Name, Gang: in.Gang, BoardNo: in.BoardNo, Left: in.Left}, in.Supersedes, in.Reason, now)
	})
}

func (s *Server) handleRate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Work        string `json:"work"`
		Unit        string `json:"unit"`
		Rate        string `json:"rate"`
		From        string `json:"from"`
		Acknowledge bool   `json:"acknowledge"`
		correction
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rate, err := hamali.ParseRupees(in.Rate)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the rate: %w", err))
		return
	}
	var saved hamali.Entry
	var affected []int
	err = s.store.Write(func(b *hamali.Book) error {
		var err error
		saved, affected, err = b.AddRate(hamali.Rate{Work: in.Work, Unit: hamali.Unit(in.Unit), Paise: rate, From: hamali.Date(strings.TrimSpace(in.From))}, in.Supersedes, in.Reason, in.Acknowledge, s.now())
		return err
	})
	if affected == nil {
		affected = []int{}
	}
	if err != nil {
		status := http.StatusBadRequest
		if len(affected) > 0 && !in.Acknowledge {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]any{"error": err.Error(), "affected": affected})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"seq": saved.Seq, "affected": affected})
}

func (s *Server) handleSetting(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key    string `json:"key"`
		Board  string `json:"board"`
		Value  string `json:"value"`
		From   string `json:"from"`
		Source string `json:"source"`
		correction
	}
	s.write(w, r, &in, func(b *hamali.Book, now time.Time) (hamali.Entry, error) {
		key := hamali.SettingKey(in.Key)
		var value int64
		switch key {
		case hamali.KeyMinWage:
			p, err := hamali.ParseRupees(in.Value)
			if err != nil {
				return hamali.Entry{}, fmt.Errorf("the minimum daily wage: %w", err)
			}
			value = int64(p)
		case hamali.KeyLevy:
			bp, err := hamali.ParseBP(in.Value)
			if err != nil {
				return hamali.Entry{}, fmt.Errorf("the levy rate: %w", err)
			}
			value = bp
		default:
			v, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(in.Value), "%"), 10, 64)
			if err != nil {
				return hamali.Entry{}, fmt.Errorf("%q is not a whole percentage", in.Value)
			}
			value = v
		}
		return b.AddSetting(hamali.Setting{Key: key, Board: in.Board, Value: value, From: hamali.Date(strings.TrimSpace(in.From)), Source: in.Source}, in.Supersedes, in.Reason, now)
	})
}

func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date      string `json:"date"`
		Gang      int    `json:"gang"`
		Truck     string `json:"truck"`
		Direction string `json:"direction"`
		RateID    int    `json:"rateId"`
		Work      string `json:"work"`
		Unit      string `json:"unit"`
		Qty       string `json:"qty"`
		Rate      string `json:"rate"`
		Members   []int  `json:"members"`
		Note      string `json:"note"`
		correction
	}
	s.write(w, r, &in, func(b *hamali.Book, now time.Time) (hamali.Entry, error) {
		j := hamali.Job{Date: hamali.Date(strings.TrimSpace(in.Date)), Gang: in.Gang, Truck: in.Truck, Direction: in.Direction,
			RateID: in.RateID, Work: in.Work, Unit: hamali.Unit(in.Unit), Members: in.Members, Note: in.Note}
		if in.RateID != 0 {
			var line *hamali.SeqRate
			for _, rl := range b.State().Rates {
				if rl.Seq == in.RateID {
					line = &rl
				}
			}
			if line == nil {
				return hamali.Entry{}, errors.New("that rate-card line is no longer current; pick the rate again")
			}
			j.Work, j.Unit = line.Work, line.Unit
		} else {
			rate, err := hamali.ParseRupees(in.Rate)
			if err != nil {
				return hamali.Entry{}, fmt.Errorf("the rate: %w", err)
			}
			j.Rate = rate
		}
		qty, err := hamali.ParseQty(in.Qty, j.Unit)
		if err != nil {
			return hamali.Entry{}, fmt.Errorf("the quantity: %w", err)
		}
		j.QtyMilli = qty
		return b.AddJob(j, in.Supersedes, in.Reason, now)
	})
}

func (s *Server) handleMoney(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hamal  int    `json:"hamal"`
		Date   string `json:"date"`
		Kind   string `json:"kind"`
		Amount string `json:"amount"`
		Note   string `json:"note"`
		correction
	}
	s.write(w, r, &in, func(b *hamali.Book, now time.Time) (hamali.Entry, error) {
		p, err := hamali.ParseRupees(in.Amount)
		if err != nil {
			return hamali.Entry{}, fmt.Errorf("the amount: %w", err)
		}
		return b.AddMoney(hamali.Money{Hamal: in.Hamal, Date: hamali.Date(strings.TrimSpace(in.Date)), Kind: in.Kind, Paise: p, Note: in.Note}, in.Supersedes, in.Reason, now)
	})
}

func (s *Server) handleVoid(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Seq    int    `json:"seq"`
		Reason string `json:"reason"`
	}
	s.write(w, r, &in, func(b *hamali.Book, now time.Time) (hamali.Entry, error) { return b.Void(in.Seq, in.Reason, now) })
}

func (s *Server) handlePay(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Gang        int          `json:"gang"`
		Through     string       `json:"through"`
		PaidOn      string       `json:"paidOn"`
		Checked     bool         `json:"checked"`
		ConfirmedBy string       `json:"confirmedBy"`
		SeenGross   hamali.Paise `json:"seenGross"`
		SeenNet     hamali.Paise `json:"seenNet"`
	}
	s.write(w, r, &in, func(b *hamali.Book, now time.Time) (hamali.Entry, error) {
		if !in.Checked {
			return hamali.Entry{}, errors.New("tick that you have checked the levy rate, the minimum wage and the limits against the current notifications")
		}
		return b.Post(in.Gang, hamali.Date(in.Through), hamali.Date(in.PaidOn), in.ConfirmedBy, in.SeenGross, in.SeenNet, now)
	})
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

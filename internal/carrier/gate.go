package carrier

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// Line states. Only ok, soon and off let a load through.
const (
	LineOK       = "ok"
	LineSoon     = "soon" // covered, but expires within the warning window
	LineOff      = "off"  // switched off in settings, not checked
	LineMissing  = "missing"
	LinePending  = "pending"
	LineRejected = "rejected"
	LineLapsed   = "lapsed" // a verified document exists but does not cover the dates
)

// Line is one checklist requirement judged for one subject (the carrier, or
// one of its vehicles) over a window of days.
type Line struct {
	Group          string   `json:"group"`
	Label          string   `json:"label"`
	Basis          string   `json:"basis"`
	Scope          Scope    `json:"scope"`
	Subject        string   `json:"subject"` // "carrier" or a plate key
	State          string   `json:"state"`
	Detail         string   `json:"detail"`
	CoveredThrough string   `json:"coveredThrough,omitempty"` // last day of unbroken verified cover from the window's start
	Using          []string `json:"using"`                    // verified documents that make up the cover
}

// Passes is true when this line does not stop a load.
func (l Line) Passes() bool { return l.State == LineOK || l.State == LineSoon || l.State == LineOff }

type interval struct{ from, to, sub string }

// coveredThrough walks verified intervals in start order and returns the last
// day of unbroken cover from start, or "" if start itself is not covered.
// Two documents join when the second starts on or before the day after the
// first ends: a policy to the 15th and its renewal from the 16th is cover.
func coveredThrough(ivs []interval, start string) (string, []string) {
	sort.Slice(ivs, func(i, j int) bool { return ivs[i].from < ivs[j].from })
	need, through, using := start, "", []string{}
	for _, iv := range ivs {
		if iv.from > need {
			break
		}
		if iv.to >= need {
			if iv.to > through {
				through = iv.to
			}
			using = append(using, iv.sub)
			need = nextDay(through)
			if through == openEnd {
				break
			}
		}
	}
	return through, using
}

// judge works out one requirement for one subject over [start, end].
func (r *Register) judge(c Carrier, req Requirement, subject, start, end, today string) Line {
	l := Line{Group: req.Group, Label: req.Label, Basis: req.Basis, Scope: req.Scope, Subject: subject, Using: []string{}}
	var ivs []interval
	pending, refused, lastReason := []string{}, 0, ""
	for _, s := range r.Submissions {
		if s.CarrierID != c.ID || !slices.Contains(req.Types, s.Type) {
			continue
		}
		t, _ := FindDocType(s.Type)
		status, d := r.State(s.ID)
		plates := s.Plates
		if d != nil {
			plates = d.Plates // the verifier's reading of which vehicles it names
		}
		if req.Scope == ScopeVehicle && !slices.Contains(plates, subject) {
			continue
		}
		switch status {
		case StVerified:
			iv := interval{from: d.ValidFrom, to: d.Expiry, sub: s.ID}
			if iv.from == "" {
				iv.from = openStart
			}
			if !t.Expires || d.NoExpiry {
				iv.to = openEnd
			}
			ivs = append(ivs, iv)
		case StPending:
			pending = append(pending, s.ID)
		default:
			refused++
			for _, x := range r.Decisions {
				if x.SubmissionID == s.ID && x.Reason != "" {
					lastReason = x.Reason
				}
			}
		}
	}

	through, using := coveredThrough(ivs, start)
	l.CoveredThrough, l.Using = through, using
	waiting := ""
	if len(pending) > 0 {
		waiting = fmt.Sprintf("; %s waiting for review", strings.Join(pending, ", "))
	}
	switch {
	case through != "" && through >= end:
		l.State = LineOK
		if through == openEnd {
			l.Detail = "verified; no expiry"
		} else {
			days := DaysBetween(today, through)
			l.Detail = fmt.Sprintf("verified, valid through %s (%d days from today)", through, days)
			if days <= r.Settings.WarnDays {
				l.State = LineSoon
				l.Detail += waiting
			}
		}
	case len(ivs) > 0:
		l.State = LineLapsed
		l.Detail = lapsedDetail(ivs, through, start, end) + waiting
	case len(pending) > 0:
		l.State = LinePending
		l.Detail = "uploaded, not yet verified: " + strings.Join(pending, ", ")
	case refused > 0:
		l.State = LineRejected
		l.Detail = "every upload was rejected or revoked"
		if lastReason != "" {
			l.Detail += ": " + lastReason
		}
	default:
		l.State = LineMissing
		l.Detail = "not uploaded"
	}
	if !r.Required(req.Group) {
		l.Detail = "not checked (switched off in settings); would be: " + l.State + ", " + l.Detail
		l.State = LineOff
	}
	return l
}

func lapsedDetail(ivs []interval, through, start, end string) string {
	if through != "" {
		return fmt.Sprintf("verified cover ends %s, before the last day needed (%s)", through, end)
	}
	latestEnd, laterStart := "", ""
	for _, iv := range ivs {
		if iv.to < start && iv.to > latestEnd {
			latestEnd = iv.to
		}
		if iv.from > start && (laterStart == "" || iv.from < laterStart) {
			laterStart = iv.from
		}
	}
	parts := []string{}
	if latestEnd != "" {
		parts = append(parts, "expired on "+latestEnd)
	}
	if laterStart != "" {
		parts = append(parts, fmt.Sprintf("the next verified document starts only on %s, after %s", laterStart, start))
	}
	return strings.Join(parts, "; ")
}

// Verdict is the gate's answer for one carrier, one vehicle and one trip.
type Verdict struct {
	CarrierID   string   `json:"carrierId"`
	CarrierName string   `json:"carrierName"`
	Market      Market   `json:"market"`
	Plate       string   `json:"plate"`
	Start       string   `json:"start"`
	End         string   `json:"end"`
	Today       string   `json:"today"`
	WarnDays    int      `json:"warnDays"`
	Allowed     bool     `json:"allowed"`
	Reasons     []string `json:"reasons"`
	Lines       []Line   `json:"lines"`
	Warnings    []string `json:"warnings"`
}

// Check runs the dispatch gate. Every switched-on requirement for the
// carrier, and for the named vehicle, must be covered by verified documents
// on every day from the trip's first day to its last, inclusive. A document
// valid today but expiring mid-trip does not pass.
func (r *Register) Check(carrierID, plate, start, end, today string) (Verdict, error) {
	c, ok := r.Carrier(carrierID)
	if !ok {
		return Verdict{}, errorf("choose a carrier: %q is not on the register", carrierID)
	}
	var err error
	if start, err = ParseDate("Trip start", start); err != nil {
		return Verdict{}, err
	}
	if end, err = ParseDate("Trip end", end); err != nil {
		return Verdict{}, err
	}
	if start == "" || end == "" {
		return Verdict{}, errorf("give the trip's first and last day")
	}
	if end < start {
		return Verdict{}, errorf("the trip ends on %s, before it starts on %s", end, start)
	}
	if start < today {
		return Verdict{}, errorf("the trip starts on %s, before today (%s): a load is tendered for today or later", start, today)
	}
	pk, err := PlateKey(plate)
	if err != nil {
		return Verdict{}, err
	}
	if _, ok := r.vehicle(c.ID, pk); !ok {
		return Verdict{}, errorf("%s is not on %s's vehicle list", pk, c.Name)
	}

	v := Verdict{CarrierID: c.ID, CarrierName: c.Name, Market: c.Market, Plate: pk, Start: start, End: end, Today: today,
		WarnDays: r.Settings.WarnDays, Reasons: []string{}, Lines: []Line{}, Warnings: r.Warnings(c.ID, pk)}
	checked := 0
	for _, req := range Requirements() {
		if req.Market != c.Market {
			continue
		}
		subject := "carrier"
		if req.Scope == ScopeVehicle {
			subject = pk
		}
		l := r.judge(c, req, subject, start, end, today)
		v.Lines = append(v.Lines, l)
		if l.State != LineOff {
			checked++
		}
		if !l.Passes() {
			v.Reasons = append(v.Reasons, fmt.Sprintf("%s (%s): %s", l.Label, subject, l.Detail))
		}
	}
	// The verifier's reading wins, but a reading that differs from what the
	// carrier itself uploaded is shown beside the verdict that relies on it.
	for _, l := range v.Lines {
		if l.State == LineOff {
			continue
		}
		for _, id := range l.Using {
			if _, d := r.State(id); d != nil && len(d.Mismatch) > 0 {
				v.Warnings = append(v.Warnings, fmt.Sprintf("%s (%s) relies on %s, whose verified reading differs from the carrier's upload (%s): open the document and check it",
					l.Label, l.Subject, id, strings.Join(d.Mismatch, "; ")))
			}
		}
	}
	if checked == 0 {
		v.Reasons = append(v.Reasons, "every checklist line for "+c.Market.Label()+" is switched off in settings, so the gate would be checking nothing")
	}
	if r.Suspended(c.ID) {
		v.Reasons = append([]string{"the carrier is suspended: " + r.suspendReason(c.ID)}, v.Reasons...)
	}
	v.Allowed = len(v.Reasons) == 0
	return v, nil
}

func (r *Register) suspendReason(id string) string {
	reason := ""
	for _, e := range r.Events {
		if e.CarrierID == id && e.Action == EvSuspend {
			reason = e.Reason
		}
	}
	return reason
}

// Warnings names look-alikes that do not stop the load but that a dispatcher
// must see: the same plate declared by another carrier, and the same verified
// PAN, GSTIN, TIN or bank account on another carrier.
func (r *Register) Warnings(carrierID, plateKey string) []string {
	out := []string{}
	if plateKey != "" {
		for _, other := range r.OtherCarriersWithPlate(carrierID, plateKey) {
			oc, _ := r.Carrier(other)
			out = append(out, fmt.Sprintf("%s is also on the vehicle list of %s %s: check which carrier really runs it", plateKey, oc.ID, oc.Name))
		}
	}
	mine := r.verifiedIDs(carrierID)
	for _, c := range r.Carriers {
		if c.ID == carrierID {
			continue
		}
		for k, label := range r.verifiedIDs(c.ID) {
			if _, ok := mine[k]; ok {
				out = append(out, fmt.Sprintf("%s is also verified for %s %s", label, c.ID, c.Name))
			}
		}
	}
	sort.Strings(out)
	return out
}

func (r *Register) verifiedIDs(carrierID string) map[string]string {
	out := map[string]string{}
	for _, s := range r.Submissions {
		if s.CarrierID != carrierID {
			continue
		}
		t, _ := FindDocType(s.Type)
		if t.NumberKind == IDFree {
			continue
		}
		if status, d := r.State(s.ID); status == StVerified {
			id := d.Number
			if t.ExtraKind == IDIFSC {
				id += " / " + d.Extra
			}
			out[string(t.NumberKind)+":"+id] = t.NumberLabel + " " + id
		}
	}
	return out
}

// Checklist judges every requirement for the carrier and each of its
// vehicles for today only. It is what the carrier sees in the portal and what
// the expiry board is built from.
func (r *Register) Checklist(carrierID, today string) []Line {
	out := []Line{}
	c, ok := r.Carrier(carrierID)
	if !ok {
		return out
	}
	vehicles := r.VehiclesOf(c.ID)
	for _, req := range Requirements() {
		if req.Market != c.Market {
			continue
		}
		if req.Scope == ScopeCarrier {
			out = append(out, r.judge(c, req, "carrier", today, today, today))
			continue
		}
		for _, v := range vehicles {
			out = append(out, r.judge(c, req, v.PlateKey, today, today, today))
		}
	}
	return out
}

// Summary is a carrier's standing today, for the carrier list.
type Summary struct {
	Carrier   Carrier  `json:"carrier"`
	Suspended bool     `json:"suspended"`
	Vehicles  int      `json:"vehicles"`
	Cleared   []string `json:"cleared"` // plates that pass the gate for a trip today
	Pending   int      `json:"pending"`
	Soon      int      `json:"soon"`
	Blocking  int      `json:"blocking"` // checklist lines that fail today
}

func (r *Register) Summaries(today string) []Summary {
	out := []Summary{}
	for _, c := range r.Carriers {
		s := Summary{Carrier: c, Suspended: r.Suspended(c.ID), Cleared: []string{}}
		for _, l := range r.Checklist(c.ID, today) {
			switch {
			case l.State == LineSoon:
				s.Soon++
			case !l.Passes():
				s.Blocking++
			}
		}
		for _, sub := range r.Submissions {
			if st, _ := r.State(sub.ID); sub.CarrierID == c.ID && st == StPending {
				s.Pending++
			}
		}
		for _, v := range r.VehiclesOf(c.ID) {
			s.Vehicles++
			if verdict, err := r.Check(c.ID, v.PlateKey, today, today, today); err == nil && verdict.Allowed {
				s.Cleared = append(s.Cleared, v.PlateKey)
			}
		}
		out = append(out, s)
	}
	return out
}

// ClearedCount is how many vehicles across the register pass the gate today.
func (r *Register) ClearedCount(today string) int {
	n := 0
	for _, s := range r.Summaries(today) {
		n += len(s.Cleared)
	}
	return n
}

// BoardRow is one line of the expiry board.
type BoardRow struct {
	CarrierID   string `json:"carrierId"`
	CarrierName string `json:"carrierName"`
	Line
	DaysLeft *int `json:"daysLeft"`
}

var stateRank = map[string]int{LineLapsed: 0, LineMissing: 1, LineRejected: 2, LinePending: 3, LineSoon: 4, LineOK: 5, LineOff: 6}

// Board lists every requirement for every carrier and vehicle today, worst
// first, then soonest to expire.
func (r *Register) Board(today string) []BoardRow {
	out := []BoardRow{}
	for _, c := range r.Carriers {
		for _, l := range r.Checklist(c.ID, today) {
			row := BoardRow{CarrierID: c.ID, CarrierName: c.Name, Line: l}
			if l.CoveredThrough != "" && l.CoveredThrough != openEnd {
				d := DaysBetween(today, l.CoveredThrough)
				row.DaysLeft = &d
			}
			out = append(out, row)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if stateRank[a.State] != stateRank[b.State] {
			return stateRank[a.State] < stateRank[b.State]
		}
		return through(a) < through(b)
	})
	return out
}

func through(b BoardRow) string {
	if b.CoveredThrough == "" {
		return openStart
	}
	return b.CoveredThrough
}

// ---------- tenders ----------

// Tender is one attempt to give a load to a carrier, kept whether the gate
// let it through or not. It carries a copy of the verdict as it stood, so a
// later change to a document or to the checklist cannot rewrite it.
type Tender struct {
	Seq         int       `json:"seq"`
	ID          string    `json:"id"`
	RecordedAt  time.Time `json:"recordedAt"`
	By          string    `json:"by"`
	LoadRef     string    `json:"loadRef"`
	CarrierID   string    `json:"carrierId"`
	CarrierName string    `json:"carrierName"`
	Plate       string    `json:"plate"`
	Start       string    `json:"start"`
	End         string    `json:"end"`
	Allowed     bool      `json:"allowed"`
	Reasons     []string  `json:"reasons"`
	Lines       []Line    `json:"lines"`
	Warnings    []string  `json:"warnings"`
}

// TenderLoad runs the gate and records the attempt. A blocked attempt is
// recorded too, with its reasons; the load is not tendered.
func (r *Register) TenderLoad(carrierID, plate, start, end, loadRef, by string, now time.Time) (Tender, error) {
	by, err := who(by)
	if err != nil {
		return Tender{}, err
	}
	loadRef = strings.TrimSpace(loadRef)
	if loadRef == "" || len(loadRef) > 60 {
		return Tender{}, errorf("give the load's reference (up to 60 characters)")
	}
	v, err := r.Check(carrierID, plate, start, end, Today(now))
	if err != nil {
		return Tender{}, err
	}
	for _, t := range r.Tenders {
		if t.Allowed && key(t.LoadRef) == key(loadRef) {
			v.Warnings = append(v.Warnings, fmt.Sprintf("load %s was already tendered to %s %s (%s) on %s", t.LoadRef, t.CarrierID, t.CarrierName, t.Plate, t.RecordedAt.Format("2006-01-02 15:04")))
		}
	}
	t := Tender{Seq: r.next(), ID: fmt.Sprintf("T-%04d", len(r.Tenders)+1), RecordedAt: now, By: by, LoadRef: loadRef,
		CarrierID: v.CarrierID, CarrierName: v.CarrierName, Plate: v.Plate, Start: v.Start, End: v.End,
		Allowed: v.Allowed, Reasons: v.Reasons, Lines: v.Lines, Warnings: v.Warnings}
	r.Tenders = append(r.Tenders, t)
	return t, nil
}

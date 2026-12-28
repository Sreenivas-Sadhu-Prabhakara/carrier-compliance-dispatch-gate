package carrier

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The register is append-only. Carriers, vehicles and uploaded documents are
// added and never edited or deleted. Every verification, rejection, revocation,
// suspension, settings change and tender attempt is a new entry with its own
// recording time. What a document's status is, whether a carrier is suspended,
// and what the gate says are all worked out by replaying those entries.

// FileRef points at an uploaded file in the files folder, by its SHA-256. The
// original file name is not kept: it often carries a PAN or a plate number.
type FileRef struct {
	SHA256 string `json:"sha256"`
	Mime   string `json:"mime"`
	Size   int64  `json:"size"`
}

type Carrier struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Market    Market    `json:"market"`
	Contact   string    `json:"contact"`
	CreatedAt time.Time `json:"createdAt"`
	CreatedBy string    `json:"createdBy"`
}

type Vehicle struct {
	Seq        int       `json:"seq"`
	CarrierID  string    `json:"carrierId"`
	Plate      string    `json:"plate"` // as typed the first time
	PlateKey   string    `json:"plateKey"`
	DeclaredAt time.Time `json:"declaredAt"`
	By         string    `json:"by"`
}

// Submission is a document as the carrier (or staff on its behalf) uploaded
// it. Its numbers and dates are the uploader's claim and are never used by the
// gate: only a verifier's reading is.
type Submission struct {
	Seq         int       `json:"seq"`
	ID          string    `json:"id"`
	CarrierID   string    `json:"carrierId"`
	Type        string    `json:"type"`
	Plates      []string  `json:"plates,omitempty"` // plate keys
	Number      string    `json:"number"`
	Extra       string    `json:"extra,omitempty"`
	ValidFrom   string    `json:"validFrom,omitempty"`
	Expiry      string    `json:"expiry,omitempty"`
	File        FileRef   `json:"file"`
	SubmittedAt time.Time `json:"submittedAt"`
	By          string    `json:"by"`
	ViaPortal   bool      `json:"viaPortal"`
}

const (
	ActVerify = "verify"
	ActReject = "reject"
	ActRevoke = "revoke"
)

// Decision is a verifier's action on one submission.
type Decision struct {
	Seq          int       `json:"seq"`
	ID           string    `json:"id"`
	SubmissionID string    `json:"submissionId"`
	Action       string    `json:"action"`
	At           time.Time `json:"at"`
	By           string    `json:"by"`
	Reason       string    `json:"reason,omitempty"`
	// For a verification: what the verifier read off the document.
	Number    string   `json:"number,omitempty"`
	Extra     string   `json:"extra,omitempty"`
	ValidFrom string   `json:"validFrom,omitempty"`
	Expiry    string   `json:"expiry,omitempty"`
	NoExpiry  bool     `json:"noExpiry,omitempty"` // verifier: no expiry date is printed
	Plates    []string `json:"plates,omitempty"`
	Mismatch  []string `json:"mismatch,omitempty"` // where the verifier's reading differs from the upload
	Corrects  string   `json:"corrects,omitempty"` // the earlier verification this one replaces
}

const (
	EvSuspend   = "suspend"
	EvReinstate = "reinstate"
	EvLink      = "link" // a new portal link was issued; the old one stops working
)

type CarrierEvent struct {
	Seq       int       `json:"seq"`
	CarrierID string    `json:"carrierId"`
	Action    string    `json:"action"`
	At        time.Time `json:"at"`
	By        string    `json:"by"`
	Reason    string    `json:"reason,omitempty"`
	TokenHash string    `json:"tokenHash,omitempty"`
}

type SettingChange struct {
	Seq  int       `json:"seq"`
	At   time.Time `json:"at"`
	By   string    `json:"by"`
	What string    `json:"what"`
	From string    `json:"from"`
	To   string    `json:"to"`
}

type Settings struct {
	// Off lists the requirement groups the operator has switched off.
	// Everything in the catalog is required unless it is listed here.
	Off      []string `json:"off"`
	WarnDays int      `json:"warnDays"`
}

// DefaultWarnDays is the operator's own choice of how early to warn, not a rule.
const DefaultWarnDays = 30

type Register struct {
	Seq         int             `json:"seq"`
	Settings    Settings        `json:"settings"`
	Carriers    []Carrier       `json:"carriers"`
	Vehicles    []Vehicle       `json:"vehicles"`
	Submissions []Submission    `json:"submissions"`
	Decisions   []Decision      `json:"decisions"`
	Events      []CarrierEvent  `json:"events"`
	Changes     []SettingChange `json:"settingChanges"`
	Tenders     []Tender        `json:"tenders"`
}

func New() *Register {
	r := &Register{}
	r.Normalise()
	return r
}

// Normalise fills in what an older or hand-edited file may lack.
func (r *Register) Normalise() {
	if r.Settings.WarnDays <= 0 {
		r.Settings.WarnDays = DefaultWarnDays
	}
	if r.Settings.Off == nil {
		r.Settings.Off = []string{}
	}
	if r.Carriers == nil {
		r.Carriers = []Carrier{}
	}
	if r.Vehicles == nil {
		r.Vehicles = []Vehicle{}
	}
	if r.Submissions == nil {
		r.Submissions = []Submission{}
	}
	if r.Decisions == nil {
		r.Decisions = []Decision{}
	}
	if r.Events == nil {
		r.Events = []CarrierEvent{}
	}
	if r.Changes == nil {
		r.Changes = []SettingChange{}
	}
	if r.Tenders == nil {
		r.Tenders = []Tender{}
	}
}

func (r *Register) next() int { r.Seq++; return r.Seq }

func who(by string) (string, error) {
	by = strings.TrimSpace(by)
	if by == "" {
		return "", errorf("type your name: every action records who did it")
	}
	if len(by) > 80 {
		return "", errorf("a name of more than 80 characters is not a name")
	}
	return by, nil
}

// ---------- carriers ----------

func (r *Register) Carrier(id string) (Carrier, bool) {
	for _, c := range r.Carriers {
		if c.ID == id {
			return c, true
		}
	}
	return Carrier{}, false
}

// NewToken makes a portal secret and the hash the register keeps of it.
func NewToken() (token, hash string, err error) {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("could not make a link secret: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, TokenHash(token), nil
}

func TokenHash(token string) string {
	sum := sha256.Sum256([]byte("carrier-portal-v1\n" + token))
	return hex.EncodeToString(sum[:])
}

// CreateCarrier adds a carrier and issues its first portal link. A name that
// matches an existing carrier once case, spaces and punctuation are removed is
// refused unless allowSimilar is set, so one carrier is not onboarded twice.
func (r *Register) CreateCarrier(name string, market Market, contact, by string, allowSimilar bool, tokenHash string, now time.Time) (Carrier, error) {
	name = strings.TrimSpace(name)
	if key(name) == "" || len(name) > 120 {
		return Carrier{}, errorf("give the carrier's name (up to 120 characters)")
	}
	if _, err := ParseMarket(string(market)); err != nil {
		return Carrier{}, err
	}
	by, err := who(by)
	if err != nil {
		return Carrier{}, err
	}
	if len(contact) > 200 {
		return Carrier{}, errorf("the contact is longer than 200 characters")
	}
	if !allowSimilar {
		for _, c := range r.Carriers {
			if key(c.Name) == key(name) {
				return Carrier{}, errorf("%s is already on the register as %q: open that carrier, or tick \"add anyway\" if it really is a different business", c.ID, c.Name)
			}
		}
	}
	r.next()
	c := Carrier{ID: fmt.Sprintf("C-%04d", len(r.Carriers)+1), Name: name, Market: market, Contact: strings.TrimSpace(contact), CreatedAt: now, CreatedBy: by}
	r.Carriers = append(r.Carriers, c)
	r.Events = append(r.Events, CarrierEvent{Seq: r.Seq, CarrierID: c.ID, Action: EvLink, At: now, By: by, TokenHash: tokenHash})
	return c, nil
}

// IssueLink records a new portal link; the previous one stops working.
func (r *Register) IssueLink(carrierID, by, tokenHash string, now time.Time) error {
	if _, ok := r.Carrier(carrierID); !ok {
		return errorf("no carrier %s", carrierID)
	}
	by, err := who(by)
	if err != nil {
		return err
	}
	r.Events = append(r.Events, CarrierEvent{Seq: r.next(), CarrierID: carrierID, Action: EvLink, At: now, By: by, TokenHash: tokenHash})
	return nil
}

// CarrierByToken finds the carrier whose current link this is.
func (r *Register) CarrierByToken(token string) (Carrier, bool) {
	if token == "" {
		return Carrier{}, false
	}
	h := TokenHash(token)
	current := map[string]string{}
	for _, e := range r.Events {
		if e.Action == EvLink {
			current[e.CarrierID] = e.TokenHash
		}
	}
	for id, th := range current {
		if th == h {
			return r.Carrier(id)
		}
	}
	return Carrier{}, false
}

// SetSuspended suspends or reinstates a carrier. A suspended carrier fails
// the gate whatever its documents say.
func (r *Register) SetSuspended(carrierID string, suspend bool, by, reason string, now time.Time) error {
	if _, ok := r.Carrier(carrierID); !ok {
		return errorf("no carrier %s", carrierID)
	}
	by, err := who(by)
	if err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return errorf("give the reason: it is kept on the record")
	}
	if r.Suspended(carrierID) == suspend {
		if suspend {
			return errorf("%s is already suspended", carrierID)
		}
		return errorf("%s is not suspended", carrierID)
	}
	action := EvReinstate
	if suspend {
		action = EvSuspend
	}
	r.Events = append(r.Events, CarrierEvent{Seq: r.next(), CarrierID: carrierID, Action: action, At: now, By: by, Reason: reason})
	return nil
}

// Suspended replays the carrier's suspend and reinstate entries.
func (r *Register) Suspended(carrierID string) bool {
	s := false
	for _, e := range r.Events {
		if e.CarrierID == carrierID {
			switch e.Action {
			case EvSuspend:
				s = true
			case EvReinstate:
				s = false
			}
		}
	}
	return s
}

// ---------- vehicles ----------

// DeclareVehicle adds a plate to a carrier's fleet. The same plate on another
// carrier is allowed (trucks change hands) but is reported wherever it matters.
func (r *Register) DeclareVehicle(carrierID, plate, by string, now time.Time) (Vehicle, error) {
	if _, ok := r.Carrier(carrierID); !ok {
		return Vehicle{}, errorf("no carrier %s", carrierID)
	}
	k, err := PlateKey(plate)
	if err != nil {
		return Vehicle{}, err
	}
	by, err = who(by)
	if err != nil {
		return Vehicle{}, err
	}
	if v, ok := r.vehicle(carrierID, k); ok {
		return Vehicle{}, errorf("%s is already on this carrier's list (typed %q)", k, v.Plate)
	}
	v := Vehicle{Seq: r.next(), CarrierID: carrierID, Plate: strings.TrimSpace(plate), PlateKey: k, DeclaredAt: now, By: by}
	r.Vehicles = append(r.Vehicles, v)
	return v, nil
}

func (r *Register) vehicle(carrierID, plateKey string) (Vehicle, bool) {
	for _, v := range r.Vehicles {
		if v.CarrierID == carrierID && v.PlateKey == plateKey {
			return v, true
		}
	}
	return Vehicle{}, false
}

// VehiclesOf lists a carrier's plates in the order they were declared.
func (r *Register) VehiclesOf(carrierID string) []Vehicle {
	out := []Vehicle{}
	for _, v := range r.Vehicles {
		if v.CarrierID == carrierID {
			out = append(out, v)
		}
	}
	return out
}

// OtherCarriersWithPlate names every other carrier that has declared this plate.
func (r *Register) OtherCarriersWithPlate(carrierID, plateKey string) []string {
	out := []string{}
	for _, v := range r.Vehicles {
		if v.PlateKey == plateKey && v.CarrierID != carrierID && !slices.Contains(out, v.CarrierID) {
			out = append(out, v.CarrierID)
		}
	}
	return out
}

// ---------- submissions ----------

// SubmitInput is an upload as the carrier or staff typed it.
type SubmitInput struct {
	CarrierID string   `json:"carrierId"`
	Type      string   `json:"type"`
	Plates    []string `json:"plates"`
	Number    string   `json:"number"`
	Extra     string   `json:"extra"`
	ValidFrom string   `json:"validFrom"`
	Expiry    string   `json:"expiry"`
	By        string   `json:"by"`
	ViaPortal bool     `json:"viaPortal"`
}

// Submit records an uploaded document as pending review.
func (r *Register) Submit(in SubmitInput, file FileRef, now time.Time) (Submission, error) {
	c, ok := r.Carrier(in.CarrierID)
	if !ok {
		return Submission{}, errorf("no carrier %s", in.CarrierID)
	}
	t, ok := FindDocType(in.Type)
	if !ok || t.Market != c.Market {
		return Submission{}, errorf("%q is not a document this tool asks a %s carrier for", in.Type, c.Market.Label())
	}
	by, err := who(in.By)
	if err != nil {
		return Submission{}, err
	}
	if file.SHA256 == "" {
		return Submission{}, errorf("attach the document itself: a photo or a PDF")
	}
	plates, err := r.platesFor(c.ID, t, in.Plates)
	if err != nil {
		return Submission{}, err
	}
	number, extra, err := checkNumbers(t, in.Number, in.Extra)
	if err != nil {
		return Submission{}, err
	}
	from, err := ParseDate("Valid from", in.ValidFrom)
	if err != nil {
		return Submission{}, err
	}
	exp, err := ParseDate("Expiry date", in.Expiry)
	if err != nil {
		return Submission{}, err
	}
	if !t.Expires && exp != "" {
		return Submission{}, errorf("a %s does not carry an expiry date in this tool: leave it empty", t.Label)
	}
	if exp != "" && from != "" && exp < from {
		return Submission{}, errorf("the expiry date %s is before the valid-from date %s", exp, from)
	}
	if exp != "" && exp < Today(now) {
		return Submission{}, errorf("this document expired on %s: upload the current one", exp)
	}
	s := Submission{Seq: r.next(), ID: fmt.Sprintf("S-%04d", len(r.Submissions)+1), CarrierID: c.ID, Type: t.Code,
		Plates: plates, Number: number, Extra: extra, ValidFrom: from, Expiry: exp, File: file,
		SubmittedAt: now, By: by, ViaPortal: in.ViaPortal}
	r.Submissions = append(r.Submissions, s)
	return s, nil
}

func (r *Register) platesFor(carrierID string, t DocType, raw []string) ([]string, error) {
	if t.Scope == ScopeCarrier {
		if len(raw) > 0 {
			return nil, errorf("a %s belongs to the carrier, not to a vehicle: name no plates", t.Label)
		}
		return nil, nil
	}
	out := []string{}
	for _, p := range raw {
		k, err := PlateKey(p)
		if err != nil {
			return nil, err
		}
		if _, ok := r.vehicle(carrierID, k); !ok {
			return nil, errorf("%s is not on this carrier's vehicle list: add the vehicle first", k)
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		return nil, errorf("a %s belongs to a vehicle: tick the vehicle or vehicles it covers", t.Label)
	}
	return out, nil
}

func checkNumbers(t DocType, number, extra string) (string, string, error) {
	n, err := CheckID(t.NumberKind, t.NumberLabel, number)
	if err != nil {
		return "", "", err
	}
	if t.ExtraLabel == "" {
		return n, "", nil
	}
	e, err := CheckID(t.ExtraKind, t.ExtraLabel, extra)
	if err != nil {
		return "", "", err
	}
	return n, e, nil
}

func (r *Register) Submission(id string) (Submission, bool) {
	for _, s := range r.Submissions {
		if s.ID == id {
			return s, true
		}
	}
	return Submission{}, false
}

// Status of a submission, worked out by replaying its decisions in the order
// they were recorded.
const (
	StPending  = "pending"
	StVerified = "verified"
	StRejected = "rejected"
	StRevoked  = "revoked"
)

// State is a submission's status and the verification in force, if any.
func (r *Register) State(subID string) (status string, current *Decision) {
	status = StPending
	for i := range r.Decisions {
		d := &r.Decisions[i]
		if d.SubmissionID != subID {
			continue
		}
		switch d.Action {
		case ActVerify:
			status, current = StVerified, d
		case ActReject:
			status, current = StRejected, nil
		case ActRevoke:
			status, current = StRevoked, nil
		}
	}
	return status, current
}

// DecideInput is a verifier's action. For a verification the numbers, dates
// and plates are what the verifier reads off the document, typed without
// seeing the uploader's version.
type DecideInput struct {
	SubmissionID string   `json:"submissionId"`
	Action       string   `json:"action"`
	By           string   `json:"by"`
	Reason       string   `json:"reason"`
	Number       string   `json:"number"`
	Extra        string   `json:"extra"`
	ValidFrom    string   `json:"validFrom"`
	Expiry       string   `json:"expiry"`
	NoExpiry     bool     `json:"noExpiry"`
	Plates       []string `json:"plates"`
}

// Decide records a verification, rejection or revocation.
//
// Allowed moves: verify a pending document, or verify a verified one again
// to correct a misreading (the new entry names the one it replaces); reject a
// pending one; revoke a verified one. A rejected or revoked document is
// finished: the carrier uploads a fresh one.
func (r *Register) Decide(in DecideInput, now time.Time) (Decision, error) {
	s, ok := r.Submission(in.SubmissionID)
	if !ok {
		return Decision{}, errorf("no document %s", in.SubmissionID)
	}
	t, _ := FindDocType(s.Type)
	by, err := who(in.By)
	if err != nil {
		return Decision{}, err
	}
	status, current := r.State(s.ID)
	d := Decision{SubmissionID: s.ID, Action: in.Action, At: now, By: by}

	switch in.Action {
	case ActReject, ActRevoke:
		want := StPending
		if in.Action == ActRevoke {
			want = StVerified
		}
		if status != want {
			return Decision{}, errorf("%s is %s: only a %s document can be %sed", s.ID, status, want, strings.TrimSuffix(in.Action, "e"))
		}
		d.Reason = strings.TrimSpace(in.Reason)
		if d.Reason == "" {
			return Decision{}, errorf("give the reason: the carrier is shown it")
		}
		if len(d.Reason) > 300 {
			return Decision{}, errorf("keep the reason under 300 characters")
		}

	case ActVerify:
		if status != StPending && status != StVerified {
			return Decision{}, errorf("%s is %s: ask the carrier for a fresh upload", s.ID, status)
		}
		if current != nil {
			d.Corrects = current.ID
		}
		d.Number, d.Extra, err = checkNumbers(t, in.Number, in.Extra)
		if err != nil {
			return Decision{}, err
		}
		if d.ValidFrom, err = ParseDate("Valid from", in.ValidFrom); err != nil {
			return Decision{}, err
		}
		if d.Expiry, err = ParseDate("Expiry date", in.Expiry); err != nil {
			return Decision{}, err
		}
		if t.Expires {
			switch {
			case d.Expiry == "" && !in.NoExpiry:
				return Decision{}, errorf("type the expiry date printed on the document, or tick \"no expiry date is printed\"")
			case d.Expiry != "" && in.NoExpiry:
				return Decision{}, errorf("an expiry date and \"no expiry date is printed\" cannot both be true")
			}
			d.NoExpiry = in.NoExpiry
		} else if d.Expiry != "" || in.NoExpiry {
			return Decision{}, errorf("a %s has no expiry date in this tool: leave it empty", t.Label)
		}
		if t.FromRequired && d.ValidFrom == "" {
			return Decision{}, errorf("type the valid-from date printed on the %s: a policy covers no day before it starts", strings.ToLower(t.Label))
		}
		if d.Expiry != "" && d.ValidFrom != "" && d.Expiry < d.ValidFrom {
			return Decision{}, errorf("the expiry date %s is before the valid-from date %s", d.Expiry, d.ValidFrom)
		}
		if t.Scope == ScopeVehicle {
			for _, p := range in.Plates {
				k := key(p)
				if !slices.Contains(s.Plates, k) {
					return Decision{}, errorf("%s was not on the upload: the carrier must upload again to cover it", k)
				}
				if !slices.Contains(d.Plates, k) {
					d.Plates = append(d.Plates, k)
				}
			}
			if len(d.Plates) == 0 {
				return Decision{}, errorf("tick each vehicle the document names")
			}
		}
		d.Mismatch = mismatch(s, d)
	default:
		return Decision{}, errorf("%q is not verify, reject or revoke", in.Action)
	}
	d.Seq = r.next()
	d.ID = fmt.Sprintf("D-%04d", len(r.Decisions)+1)
	r.Decisions = append(r.Decisions, d)
	return d, nil
}

func mismatch(s Submission, d Decision) []string {
	out := []string{}
	t, _ := FindDocType(s.Type)
	if s.Number != d.Number {
		out = append(out, fmt.Sprintf("%s: uploaded %q, verified %q", t.NumberLabel, s.Number, d.Number))
	}
	if s.Extra != d.Extra {
		out = append(out, fmt.Sprintf("%s: uploaded %q, verified %q", t.ExtraLabel, s.Extra, d.Extra))
	}
	if s.ValidFrom != d.ValidFrom {
		out = append(out, fmt.Sprintf("valid from: uploaded %s, verified %s", orNone(s.ValidFrom), orNone(d.ValidFrom)))
	}
	exp := d.Expiry
	if d.NoExpiry {
		exp = "none printed"
	}
	if t.Expires && s.Expiry != exp {
		out = append(out, fmt.Sprintf("expiry: uploaded %s, verified %s", orNone(s.Expiry), orNone(exp)))
	}
	if !slices.Equal(s.Plates, d.Plates) {
		out = append(out, fmt.Sprintf("vehicles: uploaded %s, verified %s", strings.Join(s.Plates, ", "), strings.Join(d.Plates, ", ")))
	}
	return out
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// ---------- settings ----------

// Required says whether a requirement group is switched on.
func (r *Register) Required(group string) bool { return !slices.Contains(r.Settings.Off, group) }

// SetRequired switches one checklist line on or off, and logs the change.
func (r *Register) SetRequired(group string, on bool, by string, now time.Time) error {
	if _, ok := findRequirement(group); !ok {
		return errorf("%q is not a checklist line", group)
	}
	by, err := who(by)
	if err != nil {
		return err
	}
	was := r.Required(group)
	if was == on {
		return nil
	}
	if on {
		r.Settings.Off = slices.DeleteFunc(r.Settings.Off, func(g string) bool { return g == group })
	} else {
		r.Settings.Off = append(r.Settings.Off, group)
	}
	r.Changes = append(r.Changes, SettingChange{Seq: r.next(), At: now, By: by, What: "required: " + group, From: onOff(was), To: onOff(on)})
	return nil
}

func onOff(b bool) string {
	if b {
		return "required"
	}
	return "not required"
}

// SetWarnDays changes how many days ahead an expiry is flagged, and logs it.
func (r *Register) SetWarnDays(days int, by string, now time.Time) error {
	if days < 1 || days > 365 {
		return errorf("warn between 1 and 365 days ahead")
	}
	by, err := who(by)
	if err != nil {
		return err
	}
	if days == r.Settings.WarnDays {
		return nil
	}
	r.Changes = append(r.Changes, SettingChange{Seq: r.next(), At: now, By: by, What: "warn days", From: fmt.Sprint(r.Settings.WarnDays), To: fmt.Sprint(days)})
	r.Settings.WarnDays = days
	return nil
}

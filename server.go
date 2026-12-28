package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/carrier-compliance-dispatch-gate/internal/carrier"
)

const (
	maxBodyBytes   = 1 << 20  // JSON requests
	maxUploadBytes = 10 << 20 // one document: a phone photo or a scanned PDF
)

// allowedMime is what an upload may be, judged from its first bytes, not from
// what the browser claims.
var allowedMime = map[string]string{"application/pdf": ".pdf", "image/jpeg": ".jpg", "image/png": ".png"}

// Server wires the staff console, the carrier portal and their JSON API over
// one Store. The staff console answers only to this computer (loopback). The
// portal answers to anyone holding a carrier's current link secret, so that a
// carrier on the same network can upload when the tool is started with a
// non-loopback -addr. Nothing is ever sent out.
type Server struct {
	store *Store
	ui    fs.FS
	files http.Handler
	mux   *http.ServeMux
	now   func() time.Time
}

func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, files: http.FileServerFS(ui), mux: http.NewServeMux(), now: time.Now}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	// A page on another site must not be able to make this browser post to us.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			writeError(w, http.StatusForbidden, errors.New("request from another site refused"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /", s.handleStatic)

	staff := func(pattern string, h http.HandlerFunc) { s.mux.HandleFunc(pattern, s.staffOnly(h)) }
	staff("GET /api/state", s.handleState)
	staff("GET /api/carrier", s.handleCarrier)
	staff("POST /api/carrier", s.handleCreateCarrier)
	staff("POST /api/carrier/link", s.handleLink)
	staff("POST /api/carrier/suspend", s.handleSuspend)
	staff("POST /api/vehicle", s.handleVehicle)
	staff("POST /api/submit", s.handleStaffSubmit)
	staff("GET /api/queue", s.handleQueue)
	staff("POST /api/decision", s.handleDecision)
	staff("GET /api/file", s.handleFile)
	staff("GET /api/board", s.handleBoard)
	staff("POST /api/gate", s.handleGate)
	staff("POST /api/tender", s.handleTender)
	staff("GET /api/tenders", s.handleTenders)
	staff("GET /api/tenders.csv", s.handleTendersCSV)
	staff("PUT /api/settings", s.handleSettings)

	s.mux.HandleFunc("GET /api/portal/me", s.handlePortalMe)
	s.mux.HandleFunc("POST /api/portal/vehicle", s.handlePortalVehicle)
	s.mux.HandleFunc("POST /api/portal/submit", s.handlePortalSubmit)
}

// isLocal is true for a request made on this computer to a loopback name. The
// Host check stops a web page from reaching the console through a DNS name
// that points at 127.0.0.1.
func isLocal(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	h := r.Host
	if hh, _, err := net.SplitHostPort(r.Host); err == nil {
		h = hh
	}
	h = strings.Trim(h, "[]")
	return h == "localhost" || net.ParseIP(h) != nil && net.ParseIP(h).IsLoopback()
}

func (s *Server) staffOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLocal(r) {
			writeError(w, http.StatusForbidden, errors.New("the staff console answers only on the computer it runs on"))
			return
		}
		h(w, r)
	}
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if p == "/portal.html" || strings.HasPrefix(p, "/assets/") || isLocal(r) {
		s.files.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	fmt.Fprintln(w, "The staff console answers only on the computer it runs on. Carriers: open the full link you were sent.")
}

func (s *Server) today() string { return carrier.Today(s.now()) }

// ---------- staff reads ----------

type reqInfo struct {
	carrier.Requirement
	Required bool `json:"required"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"today": s.today(), "dataFile": s.store.Path(), "filesDir": s.store.FilesDir(), "docTypes": carrier.DocTypes()}
	s.store.Read(func(reg *carrier.Register) {
		reqs := []reqInfo{}
		for _, q := range carrier.Requirements() {
			reqs = append(reqs, reqInfo{q, reg.Required(q.Group)})
		}
		queue := 0
		for _, sub := range reg.Submissions {
			if st, _ := reg.State(sub.ID); st == carrier.StPending {
				queue++
			}
		}
		out["requirements"] = reqs
		out["settings"] = reg.Settings
		out["changes"] = reg.Changes
		out["carriers"] = reg.Summaries(s.today())
		out["queue"] = queue
	})
	writeJSON(w, http.StatusOK, out)
}

// subView is a submission as staff see it. While it is pending the
// uploader's numbers and dates are withheld, so the verifier reads them off
// the document rather than agreeing with what was typed.
type subView struct {
	ID          string              `json:"id"`
	CarrierID   string              `json:"carrierId"`
	CarrierName string              `json:"carrierName"`
	Type        string              `json:"type"`
	Label       string              `json:"label"`
	Status      string              `json:"status"`
	Plates      []string            `json:"plates"`
	Claim       *carrier.Submission `json:"claim,omitempty"`
	Current     *carrier.Decision   `json:"current,omitempty"`
	Decisions   []carrier.Decision  `json:"decisions"`
	SubmittedAt time.Time           `json:"submittedAt"`
	By          string              `json:"by"`
	ViaPortal   bool                `json:"viaPortal"`
	Mime        string              `json:"mime"`
}

func view(reg *carrier.Register, sub carrier.Submission) subView {
	c, _ := reg.Carrier(sub.CarrierID)
	t, _ := carrier.FindDocType(sub.Type)
	st, cur := reg.State(sub.ID)
	v := subView{ID: sub.ID, CarrierID: c.ID, CarrierName: c.Name, Type: sub.Type, Label: t.Label, Status: st,
		Plates: sub.Plates, Current: cur, Decisions: []carrier.Decision{}, SubmittedAt: sub.SubmittedAt, By: sub.By, ViaPortal: sub.ViaPortal, Mime: sub.File.Mime}
	if v.Plates == nil {
		v.Plates = []string{}
	}
	if st != carrier.StPending {
		claim := sub
		v.Claim = &claim
	}
	for _, d := range reg.Decisions {
		if d.SubmissionID == sub.ID {
			v.Decisions = append(v.Decisions, d)
		}
	}
	return v
}

type eventView struct {
	Seq    int       `json:"seq"`
	Action string    `json:"action"`
	At     time.Time `json:"at"`
	By     string    `json:"by"`
	Reason string    `json:"reason,omitempty"`
}

func (s *Server) handleCarrier(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	var out map[string]any
	s.store.Read(func(reg *carrier.Register) {
		c, ok := reg.Carrier(id)
		if !ok {
			return
		}
		subs, events, warnings := []subView{}, []eventView{}, []string{}
		for _, sub := range reg.Submissions {
			if sub.CarrierID == id {
				subs = append(subs, view(reg, sub))
			}
		}
		for _, e := range reg.Events {
			if e.CarrierID == id {
				events = append(events, eventView{e.Seq, e.Action, e.At, e.By, e.Reason})
			}
		}
		for _, w := range reg.Warnings(id, "") {
			warnings = append(warnings, w)
		}
		for _, v := range reg.VehiclesOf(id) {
			for _, w := range reg.Warnings(id, v.PlateKey) {
				if !slices.Contains(warnings, w) {
					warnings = append(warnings, w)
				}
			}
		}
		out = map[string]any{"carrier": c, "suspended": reg.Suspended(id), "vehicles": reg.VehiclesOf(id),
			"submissions": subs, "events": events, "checklist": reg.Checklist(id, s.today()), "warnings": warnings, "today": s.today()}
	})
	if out == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("no carrier %q", id))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleQueue(w http.ResponseWriter, r *http.Request) {
	out := []subView{}
	s.store.Read(func(reg *carrier.Register) {
		for _, sub := range reg.Submissions {
			if st, _ := reg.State(sub.ID); st == carrier.StPending {
				out = append(out, view(reg, sub))
			}
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	var sub carrier.Submission
	var ok bool
	s.store.Read(func(reg *carrier.Register) { sub, ok = reg.Submission(r.URL.Query().Get("id")) })
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("no such document"))
		return
	}
	raw, err := s.store.OpenFile(sub.File.SHA256)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	ext, known := allowedMime[sub.File.Mime]
	if !known {
		writeError(w, http.StatusInternalServerError, errors.New("the stored document has an unexpected type"))
		return
	}
	if sub.File.Mime != "application/pdf" {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'")
	}
	w.Header().Set("Content-Type", sub.File.Mime)
	w.Header().Set("Content-Disposition", `inline; filename="`+sub.ID+ext+`"`)
	_, _ = w.Write(raw)
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	var rows []carrier.BoardRow
	var warn int
	s.store.Read(func(reg *carrier.Register) { rows, warn = reg.Board(s.today()), reg.Settings.WarnDays })
	writeJSON(w, http.StatusOK, map[string]any{"today": s.today(), "warnDays": warn, "rows": rows})
}

func (s *Server) handleTenders(w http.ResponseWriter, r *http.Request) {
	var out []carrier.Tender
	s.store.Read(func(reg *carrier.Register) { out = slices.Clone(reg.Tenders) })
	slices.Reverse(out)
	if out == nil {
		out = []carrier.Tender{}
	}
	writeJSON(w, http.StatusOK, out)
}

// cell keeps a spreadsheet from running a value as a formula.
func cell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func (s *Server) handleTendersCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="tender-log.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"tender", "recorded_at", "recorded_by", "load_ref", "carrier_id", "carrier", "plate", "trip_first_day", "trip_last_day", "result", "reasons", "warnings"})
	s.store.Read(func(reg *carrier.Register) {
		for _, t := range reg.Tenders {
			result := "BLOCKED"
			if t.Allowed {
				result = "TENDERED"
			}
			row := []string{t.ID, t.RecordedAt.Format(time.RFC3339), t.By, t.LoadRef, t.CarrierID, t.CarrierName, t.Plate, t.Start, t.End, result,
				strings.Join(t.Reasons, " | "), strings.Join(t.Warnings, " | ")}
			for i := range row {
				row[i] = cell(row[i])
			}
			_ = cw.Write(row)
		}
	})
	cw.Flush()
}

// ---------- staff writes ----------

func (s *Server) handleCreateCarrier(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name         string `json:"name"`
		Market       string `json:"market"`
		Contact      string `json:"contact"`
		By           string `json:"by"`
		AllowSimilar bool   `json:"allowSimilar"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	token, hash, err := carrier.NewToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	var c carrier.Carrier
	if err := s.store.Write(func(reg *carrier.Register) error {
		var err error
		c, err = reg.CreateCarrier(in.Name, carrier.Market(in.Market), in.Contact, in.By, in.AllowSimilar, hash, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"carrier": c, "token": token})
}

func (s *Server) handleLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
		By string `json:"by"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	token, hash, err := carrier.NewToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.store.Write(func(reg *carrier.Register) error { return reg.IssueLink(in.ID, in.By, hash, s.now()) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token})
}

func (s *Server) handleSuspend(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID      string `json:"id"`
		Suspend bool   `json:"suspend"`
		By      string `json:"by"`
		Reason  string `json:"reason"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *carrier.Register) error {
		return reg.SetSuspended(in.ID, in.Suspend, in.By, in.Reason, s.now())
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"suspended": in.Suspend})
}

func (s *Server) handleVehicle(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CarrierID string `json:"carrierId"`
		Plate     string `json:"plate"`
		By        string `json:"by"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.declare(w, in.CarrierID, in.Plate, in.By)
}

func (s *Server) declare(w http.ResponseWriter, carrierID, plate, by string) {
	var v carrier.Vehicle
	var warnings []string
	if err := s.store.Write(func(reg *carrier.Register) error {
		var err error
		v, err = reg.DeclareVehicle(carrierID, plate, by, s.now())
		if err == nil {
			warnings = reg.Warnings(carrierID, v.PlateKey)
		}
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"vehicle": v, "warnings": warnings})
}

func (s *Server) handleStaffSubmit(w http.ResponseWriter, r *http.Request) {
	s.submit(w, r, "", false)
}

func (s *Server) handleDecision(w http.ResponseWriter, r *http.Request) {
	var in carrier.DecideInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var d carrier.Decision
	if err := s.store.Write(func(reg *carrier.Register) error {
		var err error
		d, err = reg.Decide(in, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

type tripRequest struct {
	CarrierID string `json:"carrierId"`
	Plate     string `json:"plate"`
	Start     string `json:"start"`
	End       string `json:"end"`
	LoadRef   string `json:"loadRef"`
	By        string `json:"by"`
}

func (s *Server) handleGate(w http.ResponseWriter, r *http.Request) {
	var in tripRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var v carrier.Verdict
	var err error
	s.store.Read(func(reg *carrier.Register) { v, err = reg.Check(in.CarrierID, in.Plate, in.Start, in.End, s.today()) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleTender(w http.ResponseWriter, r *http.Request) {
	var in tripRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var t carrier.Tender
	if err := s.store.Write(func(reg *carrier.Register) error {
		var err error
		t, err = reg.TenderLoad(in.CarrierID, in.Plate, in.Start, in.End, in.LoadRef, in.By, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		By       string `json:"by"`
		Group    string `json:"group"`
		Required *bool  `json:"required"`
		WarnDays *int   `json:"warnDays"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	before, after := 0, 0
	if err := s.store.Write(func(reg *carrier.Register) error {
		before = reg.ClearedCount(s.today())
		if in.Required != nil {
			if err := reg.SetRequired(in.Group, *in.Required, in.By, s.now()); err != nil {
				return err
			}
		}
		if in.WarnDays != nil {
			if err := reg.SetWarnDays(*in.WarnDays, in.By, s.now()); err != nil {
				return err
			}
		}
		after = reg.ClearedCount(s.today())
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"clearedBefore": before, "clearedAfter": after})
}

// ---------- carrier portal ----------

// portalCarrier finds the carrier whose link secret came with the request.
// The secret travels in a header, from the part of the link after #, so it
// never appears in a server log, a Referer or the address bar's query.
func (s *Server) portalCarrier(w http.ResponseWriter, r *http.Request) (carrier.Carrier, bool) {
	var c carrier.Carrier
	var ok bool
	s.store.Read(func(reg *carrier.Register) { c, ok = reg.CarrierByToken(r.Header.Get("X-Carrier-Token")) })
	if !ok {
		writeError(w, http.StatusUnauthorized, errors.New("this link is not valid: it may have been replaced by a newer one. Ask the company that sent it for the current link"))
	}
	return c, ok
}

type portalSub struct {
	carrier.Submission
	Label  string `json:"label"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	// What the company verified, so the carrier can see a misreading.
	VerifiedExpiry string `json:"verifiedExpiry,omitempty"`
	NoExpiry       bool   `json:"noExpiry,omitempty"`
}

func (s *Server) handlePortalMe(w http.ResponseWriter, r *http.Request) {
	c, ok := s.portalCarrier(w, r)
	if !ok {
		return
	}
	out := map[string]any{"today": s.today()}
	s.store.Read(func(reg *carrier.Register) {
		subs := []portalSub{}
		for _, sub := range reg.Submissions {
			if sub.CarrierID != c.ID {
				continue
			}
			t, _ := carrier.FindDocType(sub.Type)
			st, cur := reg.State(sub.ID)
			p := portalSub{Submission: sub, Label: t.Label, Status: st}
			p.File = carrier.FileRef{} // not needed by the carrier
			if cur != nil {
				p.VerifiedExpiry, p.NoExpiry = cur.Expiry, cur.NoExpiry
			}
			for _, d := range reg.Decisions {
				if d.SubmissionID == sub.ID && d.Reason != "" {
					p.Reason = d.Reason
				}
			}
			subs = append(subs, p)
		}
		types := []carrier.DocType{}
		for _, t := range carrier.DocTypes() {
			if t.Market == c.Market {
				types = append(types, t)
			}
		}
		out["carrier"] = map[string]any{"id": c.ID, "name": c.Name, "market": c.Market, "marketLabel": c.Market.Label()}
		out["suspended"] = reg.Suspended(c.ID)
		out["vehicles"] = reg.VehiclesOf(c.ID)
		out["checklist"] = reg.Checklist(c.ID, s.today())
		out["submissions"] = subs
		out["docTypes"] = types
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePortalVehicle(w http.ResponseWriter, r *http.Request) {
	c, ok := s.portalCarrier(w, r)
	if !ok {
		return
	}
	var in struct {
		Plate string `json:"plate"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.declare(w, c.ID, in.Plate, "carrier (portal)")
}

func (s *Server) handlePortalSubmit(w http.ResponseWriter, r *http.Request) {
	c, ok := s.portalCarrier(w, r)
	if !ok {
		return
	}
	s.submit(w, r, c.ID, true)
}

// submit takes one multipart upload. From the portal the carrier is fixed by
// the link; from the console it is a form field and the uploader is staff.
func (s *Server) submit(w http.ResponseWriter, r *http.Request, carrierID string, viaPortal bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+64<<10)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the upload could not be read (a document must be under %d MB): %w", maxUploadBytes>>20, err))
		return
	}
	defer r.MultipartForm.RemoveAll()
	f := r.MultipartForm
	get := func(k string) string {
		if v := f.Value[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	in := carrier.SubmitInput{CarrierID: get("carrierId"), Type: get("type"), Plates: f.Value["plates"], Number: get("number"),
		Extra: get("extra"), ValidFrom: get("validFrom"), Expiry: get("expiry"), By: get("by"), ViaPortal: viaPortal}
	if viaPortal {
		in.CarrierID, in.By = carrierID, "carrier (portal)"
	}
	files := f.File["file"]
	if len(files) != 1 {
		writeError(w, http.StatusBadRequest, errors.New("attach exactly one file: a photo or a PDF of the document"))
		return
	}
	fh, err := files[0].Open()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	content, err := io.ReadAll(io.LimitReader(fh, maxUploadBytes+1))
	fh.Close()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(content) == 0 || len(content) > maxUploadBytes {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the file is empty or over %d MB", maxUploadBytes>>20))
		return
	}
	mime := http.DetectContentType(content)
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = mime[:i]
	}
	if _, ok := allowedMime[mime]; !ok {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the file is %s: upload a PDF, JPEG or PNG", mime))
		return
	}
	// Check the form first so a refused upload leaves no file behind.
	ref := carrier.FileRef{SHA256: "pending", Mime: mime, Size: int64(len(content))}
	var probe error
	s.store.Read(func(reg *carrier.Register) {
		copyReg := *reg
		copyReg.Submissions = slices.Clone(reg.Submissions)
		_, probe = copyReg.Submit(in, ref, s.now())
	})
	if probe != nil {
		writeError(w, http.StatusBadRequest, probe)
		return
	}
	if ref.SHA256, err = s.store.PutFile(content); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	var sub carrier.Submission
	if err := s.store.Write(func(reg *carrier.Register) error {
		var err error
		sub, err = reg.Submit(in, ref, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": sub.ID, "status": carrier.StPending})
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
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

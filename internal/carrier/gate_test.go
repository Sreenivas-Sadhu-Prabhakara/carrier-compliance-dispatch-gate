package carrier

// The six ways this tool could mislead a dispatcher, each with its tests:
//
//  1. A document valid today that lapses mid-trip (or a renewal that only
//     starts after the trip does) reads as compliant.
//  2. The carrier's own typed expiry date or number is trusted, or a
//     document nobody has verified counts.
//  3. A document with no expiry date recorded is read as never expiring.
//  4. One truck or one carrier typed two ways, or a document uploaded by
//     another carrier, satisfies the gate.
//  5. A checklist switched off, or changed later, makes the gate pass
//     everything or rewrites past tender decisions.
//  6. A failure looks like success: a mistyped GSTIN, an unknown document
//     type, a trip dated in the past, a damaged data file (store tests).

import (
	"strings"
	"testing"
	"time"
)

var now = time.Date(2027, 1, 10, 9, 30, 0, 0, time.Local)

const today = "2027-01-10"

const validGSTIN = "29AAZCS9478E1Z7"

func file() FileRef { return FileRef{SHA256: "ab", Mime: "application/pdf", Size: 10} }

// fleet makes an Indian carrier with one truck and every document verified
// with the given vehicle expiry, open-ended carrier documents.
func fleet(t *testing.T, vehicleExpiry string) (*Register, Carrier) {
	t.Helper()
	r := New()
	c, err := r.CreateCarrier("Sharma Roadways", India, "98450 00000", "Asha", false, "h1", now)
	must(t, err)
	_, err = r.DeclareVehicle(c.ID, "KA 01 AB 1234", "carrier", now)
	must(t, err)
	add := func(typ, number, extra string, plates []string, exp string) {
		from := ""
		if typ == "in-insurance" {
			from = "2026-01-01"
		}
		s, err := r.Submit(SubmitInput{CarrierID: c.ID, Type: typ, Number: number, Extra: extra, Plates: plates, ValidFrom: from, Expiry: exp, By: "carrier"}, file(), now)
		must(t, err)
		_, err = r.Decide(DecideInput{SubmissionID: s.ID, Action: ActVerify, By: "Asha", Number: number, Extra: extra, Plates: plates, ValidFrom: from, Expiry: exp}, now)
		must(t, err)
	}
	add("in-pan", "AAZCS9478E", "", nil, "")
	add("in-gst-reg", validGSTIN, "", nil, "")
	add("in-bank", "001234567890", "SBIN0001234", nil, "")
	plates := []string{"KA01AB1234"}
	add("in-rc", "MA3ERLF1S00123456", "", plates, "2035-05-01")
	add("in-insurance", "POL-1", "", plates, vehicleExpiry)
	add("in-permit", "KA/NP/1", "", plates, "2029-03-31")
	return r, c
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func line(v Verdict, group string) Line {
	for _, l := range v.Lines {
		if l.Group == group {
			return l
		}
	}
	return Line{}
}

func TestAllVerifiedAllowsLoad(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	v, err := r.Check(c.ID, "ka01ab1234", today, "2027-01-12", today)
	must(t, err)
	if !v.Allowed || len(v.Reasons) != 0 {
		t.Fatalf("want allowed, got %+v", v.Reasons)
	}
	if len(v.Lines) != 6 {
		t.Fatalf("want 6 lines for India, got %d", len(v.Lines))
	}
}

// 1. Mid-trip lapse.
func TestExpiresMidTripBlocks(t *testing.T) {
	r, c := fleet(t, "2027-01-11")
	v, err := r.Check(c.ID, "KA01AB1234", today, "2027-01-12", today)
	must(t, err)
	if v.Allowed {
		t.Fatal("insurance expiring on the 11th must block a trip ending on the 12th")
	}
	l := line(v, "in-insurance")
	if l.State != LineLapsed || !strings.Contains(l.Detail, "2027-01-11") {
		t.Fatalf("got %s %q", l.State, l.Detail)
	}
}

func TestExpiryDayItselfIsCovered(t *testing.T) {
	r, c := fleet(t, "2027-01-12")
	v, _ := r.Check(c.ID, "KA01AB1234", today, "2027-01-12", today)
	if !v.Allowed {
		t.Fatalf("a document is valid through its expiry date: %v", v.Reasons)
	}
	if line(v, "in-insurance").State != LineSoon {
		t.Fatal("two days left must be flagged soon")
	}
}

func TestRenewalStartingLaterDoesNotCoverTrip(t *testing.T) {
	r, c := fleet(t, "2027-01-13")
	s, err := r.Submit(SubmitInput{CarrierID: c.ID, Type: "in-insurance", Number: "POL-2", Plates: []string{"KA01AB1234"}, ValidFrom: "2027-01-15", Expiry: "2028-01-14", By: "carrier"}, file(), now)
	must(t, err)
	_, err = r.Decide(DecideInput{SubmissionID: s.ID, Action: ActVerify, By: "Asha", Number: "POL-2", Plates: []string{"KA01AB1234"}, ValidFrom: "2027-01-15", Expiry: "2028-01-14"}, now)
	must(t, err)
	v, _ := r.Check(c.ID, "KA01AB1234", today, "2027-01-20", today)
	if v.Allowed {
		t.Fatal("a gap on the 14th must block: old policy ends the 13th, new one starts the 15th")
	}
	if got := line(v, "in-insurance").CoveredThrough; got != "2027-01-13" {
		t.Fatalf("cover should run to the 13th, got %s", got)
	}
	// A trip that starts after the gap is covered by the renewal alone.
	v, _ = r.Check(c.ID, "KA01AB1234", "2027-01-15", "2027-01-20", today)
	if !v.Allowed {
		t.Fatalf("trip inside the renewal should pass: %v", v.Reasons)
	}
}

func TestBackToBackDocumentsJoin(t *testing.T) {
	ivs := []interval{{"2027-01-14", "2028-01-13", "b"}, {openStart, "2027-01-13", "a"}}
	got, using := coveredThrough(ivs, today)
	if got != "2028-01-13" || len(using) != 2 {
		t.Fatalf("got %s %v", got, using)
	}
	got, _ = coveredThrough([]interval{{"2027-01-11", "2027-02-01", "x"}}, today)
	if got != "" {
		t.Fatal("cover starting tomorrow does not cover today")
	}
}

// 2. Only the verifier's reading counts.
func TestPendingNeverCounts(t *testing.T) {
	r := New()
	c, _ := r.CreateCarrier("Lakbay Trucking", Philippines, "", "Ben", false, "h", now)
	_, _ = r.DeclareVehicle(c.ID, "NBC 1234", "carrier", now)
	_, err := r.Submit(SubmitInput{CarrierID: c.ID, Type: "ph-tin", Number: "123-456-789-00000", By: "carrier"}, file(), now)
	must(t, err)
	v, _ := r.Check(c.ID, "NBC1234", today, today, today)
	if v.Allowed || line(v, "ph-tin").State != LinePending {
		t.Fatalf("an unverified upload must not count: %+v", line(v, "ph-tin"))
	}
}

func TestVerifierExpiryWinsOverCarrierClaim(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	s, err := r.Submit(SubmitInput{CarrierID: c.ID, Type: "in-permit", Number: "KA/NP/2", Plates: []string{"KA01AB1234"}, Expiry: "2030-01-01", By: "carrier"}, file(), now)
	must(t, err)
	d, err := r.Decide(DecideInput{SubmissionID: s.ID, Action: ActVerify, By: "Asha", Number: "KA/NP/2", Plates: []string{"KA01AB1234"}, Expiry: "2027-01-11"}, now)
	must(t, err)
	if len(d.Mismatch) != 1 || !strings.Contains(d.Mismatch[0], "2030-01-01") {
		t.Fatalf("the differing expiry must be recorded: %v", d.Mismatch)
	}
	// Revoke the original permit so only the new one stands.
	_, err = r.Decide(DecideInput{SubmissionID: "S-0006", Action: ActRevoke, By: "Asha", Reason: "cancelled by RTO"}, now)
	must(t, err)
	v, _ := r.Check(c.ID, "KA01AB1234", today, "2027-01-15", today)
	if v.Allowed {
		t.Fatal("the verifier read 11 Jan; the carrier's 2030 claim must not be used")
	}
}

func TestRejectedAndRevokedNeverCount(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	_, err := r.Decide(DecideInput{SubmissionID: "S-0005", Action: ActRevoke, By: "Asha", Reason: "policy cancelled"}, now)
	must(t, err)
	v, _ := r.Check(c.ID, "KA01AB1234", today, today, today)
	l := line(v, "in-insurance")
	if v.Allowed || l.State != LineRejected || !strings.Contains(l.Detail, "policy cancelled") {
		t.Fatalf("got %s %q", l.State, l.Detail)
	}
	if _, err := r.Decide(DecideInput{SubmissionID: "S-0005", Action: ActVerify, By: "Asha", Number: "POL-1", Plates: []string{"KA01AB1234"}, Expiry: "2027-12-31"}, now); err == nil {
		t.Fatal("a revoked document must not be verified again")
	}
}

func TestCorrectionSupersedes(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	d, err := r.Decide(DecideInput{SubmissionID: "S-0005", Action: ActVerify, By: "Ravi", Number: "POL-1", Plates: []string{"KA01AB1234"}, ValidFrom: "2026-01-01", Expiry: "2027-01-11"}, now)
	must(t, err)
	if d.Corrects == "" {
		t.Fatal("a second verification must name the one it corrects")
	}
	v, _ := r.Check(c.ID, "KA01AB1234", today, "2027-01-12", today)
	if v.Allowed {
		t.Fatal("the corrected (earlier) expiry must be the one used")
	}
	if len(r.Decisions) != 7 {
		t.Fatal("the original verification must still be on the record")
	}
}

func TestVerifyNeedsReasonForReject(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	s, _ := r.Submit(SubmitInput{CarrierID: c.ID, Type: "in-pan", Number: "AAZCS9478E", By: "carrier"}, file(), now)
	if _, err := r.Decide(DecideInput{SubmissionID: s.ID, Action: ActReject, By: "Asha"}, now); err == nil {
		t.Fatal("a rejection without a reason must be refused")
	}
	if _, err := r.Decide(DecideInput{SubmissionID: s.ID, Action: ActVerify, Number: "AAZCS9478E"}, now); err == nil {
		t.Fatal("a verification without a name must be refused")
	}
}

// 3. No expiry recorded is not "never expires".
func TestMissingExpiryRefusedUnlessDeclared(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	s, err := r.Submit(SubmitInput{CarrierID: c.ID, Type: "in-rc", Number: "CH2", Plates: []string{"KA01AB1234"}, By: "carrier"}, file(), now)
	must(t, err)
	_, err = r.Decide(DecideInput{SubmissionID: s.ID, Action: ActVerify, By: "Asha", Number: "CH2", Plates: []string{"KA01AB1234"}}, now)
	if err == nil {
		t.Fatal("an RC verified with no expiry and no 'none printed' tick must be refused")
	}
	d, err := r.Decide(DecideInput{SubmissionID: s.ID, Action: ActVerify, By: "Asha", Number: "CH2", Plates: []string{"KA01AB1234"}, NoExpiry: true}, now)
	must(t, err)
	if !d.NoExpiry || len(d.Mismatch) != 1 {
		t.Fatalf("explicit no-expiry should be recorded and shown as differing from the blank upload: %+v", d)
	}
	if _, err := r.Decide(DecideInput{SubmissionID: "S-0001", Action: ActVerify, By: "Asha", Number: "AAZCS9478E", Expiry: "2030-01-01"}, now); err == nil {
		t.Fatal("a PAN carries no expiry in this tool")
	}
}

// 4. Two spellings, other carriers, look-alikes.
func TestPlateSpellingsAreOneVehicle(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	if _, err := r.DeclareVehicle(c.ID, "ka-01-ab-1234", "carrier", now); err == nil {
		t.Fatal("the same plate typed differently must be recognised")
	}
	for _, p := range []string{"KA 01 AB 1234", "ka01ab1234", "KA-01-AB-1234"} {
		if v, err := r.Check(c.ID, p, today, today, today); err != nil || !v.Allowed {
			t.Fatalf("%q: %v %v", p, err, v.Reasons)
		}
	}
	if _, err := r.Check(c.ID, "KA01AB1284", today, today, today); err == nil {
		t.Fatal("a plate that is not on the list must be refused, not judged")
	}
}

func TestAnotherCarriersDocumentsDoNotCount(t *testing.T) {
	r, _ := fleet(t, "2027-12-31")
	b, _ := r.CreateCarrier("Other Movers", India, "", "Asha", false, "h2", now)
	_, err := r.DeclareVehicle(b.ID, "KA01AB1234", "carrier", now)
	must(t, err)
	v, _ := r.Check(b.ID, "KA01AB1234", today, today, today)
	if v.Allowed {
		t.Fatal("documents verified for Sharma Roadways must not clear Other Movers")
	}
	if len(v.Warnings) == 0 || !strings.Contains(v.Warnings[0], "C-0001") {
		t.Fatalf("the shared plate must be named: %v", v.Warnings)
	}
}

func TestVerifierChoosesWhichPlatesDocumentNames(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	_, _ = r.DeclareVehicle(c.ID, "KA01CD5678", "carrier", now)
	s, err := r.Submit(SubmitInput{CarrierID: c.ID, Type: "in-permit", Number: "NP9", Plates: []string{"KA01AB1234", "KA01CD5678"}, Expiry: "2028-01-01", By: "carrier"}, file(), now)
	must(t, err)
	_, err = r.Decide(DecideInput{SubmissionID: s.ID, Action: ActVerify, By: "Asha", Number: "NP9", Plates: []string{"KA01AB1234"}, Expiry: "2028-01-01"}, now)
	must(t, err)
	v, _ := r.Check(c.ID, "KA01CD5678", today, today, today)
	if l := line(v, "in-permit"); l.State == LineOK {
		t.Fatal("the verifier did not confirm the permit names KA01CD5678")
	}
}

func TestDuplicateCarrierNameAndID(t *testing.T) {
	r, _ := fleet(t, "2027-12-31")
	if _, err := r.CreateCarrier("sharma road-ways", India, "", "Asha", false, "h3", now); err == nil {
		t.Fatal("a look-alike name must be refused without 'add anyway'")
	}
	b, err := r.CreateCarrier("sharma road-ways", India, "", "Asha", true, "h3", now)
	must(t, err)
	_, _ = r.DeclareVehicle(b.ID, "KA02XY0001", "carrier", now)
	s, _ := r.Submit(SubmitInput{CarrierID: b.ID, Type: "in-pan", Number: "aazcs 9478 e", By: "carrier"}, file(), now)
	_, err = r.Decide(DecideInput{SubmissionID: s.ID, Action: ActVerify, By: "Asha", Number: "AAZCS9478E"}, now)
	must(t, err)
	v, _ := r.Check(b.ID, "KA02XY0001", today, today, today)
	found := false
	for _, w := range v.Warnings {
		found = found || strings.Contains(w, "PAN AAZCS9478E is also verified for C-0001")
	}
	if !found {
		t.Fatalf("a PAN shared with another carrier must be named: %v", v.Warnings)
	}
}

// 5. Checklist switched off or changed later.
func TestEverythingSwitchedOffBlocks(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	for _, req := range Requirements() {
		if req.Market == India {
			must(t, r.SetRequired(req.Group, false, "Asha", now))
		}
	}
	v, _ := r.Check(c.ID, "KA01AB1234", today, today, today)
	if v.Allowed {
		t.Fatal("a gate checking nothing must not say yes")
	}
	if len(r.Changes) != 6 {
		t.Fatalf("each switch must be logged, got %d", len(r.Changes))
	}
}

func TestOffLineShownNotHidden(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	_, _ = r.Decide(DecideInput{SubmissionID: "S-0003", Action: ActRevoke, By: "Asha", Reason: "account closed"}, now)
	must(t, r.SetRequired("in-bank", false, "Asha", now))
	v, _ := r.Check(c.ID, "KA01AB1234", today, today, today)
	l := line(v, "in-bank")
	if !v.Allowed || l.State != LineOff || !strings.Contains(l.Detail, "would be: rejected") {
		t.Fatalf("an off line passes but must say what it would have been: %+v", l)
	}
}

func TestTenderSnapshotSurvivesLaterChanges(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	tn, err := r.TenderLoad(c.ID, "KA01AB1234", today, "2027-01-11", "LR-501", "Asha", now)
	must(t, err)
	if !tn.Allowed {
		t.Fatal(tn.Reasons)
	}
	_, _ = r.Decide(DecideInput{SubmissionID: "S-0005", Action: ActRevoke, By: "Asha", Reason: "fake"}, now)
	must(t, r.SetRequired("in-permit", false, "Asha", now))
	if !r.Tenders[0].Allowed || line(Verdict{Lines: r.Tenders[0].Lines}, "in-insurance").State != LineOK {
		t.Fatal("a recorded tender must keep the verdict it was given")
	}
	blocked, err := r.TenderLoad(c.ID, "KA01AB1234", today, today, "lr 501", "Asha", now)
	must(t, err)
	if blocked.Allowed || len(r.Tenders) != 2 {
		t.Fatal("a blocked attempt must be recorded, and blocked")
	}
	if len(blocked.Warnings) == 0 || !strings.Contains(blocked.Warnings[len(blocked.Warnings)-1], "already tendered") {
		t.Fatalf("a load tendered before must be named: %v", blocked.Warnings)
	}
}

func TestSuspendedCarrierBlocked(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	must(t, r.SetSuspended(c.ID, true, "Asha", "damaged cargo twice", now))
	v, _ := r.Check(c.ID, "KA01AB1234", today, today, today)
	if v.Allowed || !strings.Contains(v.Reasons[0], "damaged cargo") {
		t.Fatal(v.Reasons)
	}
	must(t, r.SetSuspended(c.ID, false, "Asha", "reviewed", now))
	if v, _ := r.Check(c.ID, "KA01AB1234", today, today, today); !v.Allowed {
		t.Fatal(v.Reasons)
	}
}

// 6. Failures are loud.
func TestTripInThePastRefused(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	if _, err := r.Check(c.ID, "KA01AB1234", "2027-01-09", today, today); err == nil {
		t.Fatal("a trip dated before today must be refused, not judged")
	}
	if _, err := r.Check(c.ID, "KA01AB1234", "2027-01-12", "2027-01-11", today); err == nil {
		t.Fatal("end before start must be refused")
	}
	if _, err := r.Check(c.ID, "KA01AB1234", "12/01/2027", "2027-01-12", today); err == nil {
		t.Fatal("a date in another format must be refused")
	}
}

func TestUploadValidation(t *testing.T) {
	r, c := fleet(t, "2027-12-31")
	cases := []SubmitInput{
		{Type: "ph-tin", Number: "123456789000"},                                                  // wrong market
		{Type: "in-gst-reg", Number: "29AAZCS9478E1Z8"},                                           // wrong check character
		{Type: "in-pan", Number: "AAZCS9478"},                                                     // short PAN
		{Type: "in-pan", Number: "AAZCS9478E", Plates: []string{"KA01AB1234"}},                    // carrier doc with plates
		{Type: "in-permit", Number: "NP"},                                                         // vehicle doc with no plates
		{Type: "in-permit", Number: "NP", Plates: []string{"MH12ZZ9999"}},                         // undeclared plate
		{Type: "in-bank", Number: "00123", Extra: "SBIN1001234"},                                  // IFSC fifth char not 0
		{Type: "in-insurance", Number: "P", Plates: []string{"KA01AB1234"}, Expiry: "2027-01-09"}, // already expired
		{Type: "in-insurance", Number: "P", Plates: []string{"KA01AB1234"}, ValidFrom: "2027-06-01", Expiry: "2027-05-01"},
	}
	for i, in := range cases {
		in.CarrierID, in.By = c.ID, "carrier"
		if _, err := r.Submit(in, file(), now); err == nil {
			t.Errorf("case %d (%s) should be refused", i, in.Type)
		}
	}
	if _, err := r.Submit(SubmitInput{CarrierID: c.ID, Type: "in-pan", Number: "AAZCS9478E", By: "x"}, FileRef{}, now); err == nil {
		t.Error("an upload without a file must be refused")
	}
}

func TestPhilippineFranchiseOrProvisionalAuthority(t *testing.T) {
	r := New()
	c, _ := r.CreateCarrier("Lakbay Trucking", Philippines, "", "Ben", false, "h", now)
	_, _ = r.DeclareVehicle(c.ID, "NBC 1234", "carrier", now)
	p := []string{"NBC1234"}
	ok := func(typ, num, extra string, plates []string, exp string) {
		from := ""
		if typ == "ph-insurance" {
			from = "2026-09-01"
		}
		s, err := r.Submit(SubmitInput{CarrierID: c.ID, Type: typ, Number: num, Extra: extra, Plates: plates, ValidFrom: from, Expiry: exp, By: "carrier"}, file(), now)
		must(t, err)
		_, err = r.Decide(DecideInput{SubmissionID: s.ID, Action: ActVerify, By: "Ben", Number: num, Extra: extra, Plates: plates, ValidFrom: from, Expiry: exp}, now)
		must(t, err)
	}
	ok("ph-tin", "123 456 789 00000", "", nil, "")
	ok("ph-bank", "0012-3456-78", "BPI Ortigas", nil, "")
	ok("ph-lto", "1301-00000123456", "", p, "2027-08-31")
	ok("ph-insurance", "CTPL-9", "", p, "2027-08-31")
	v, _ := r.Check(c.ID, "NBC1234", today, today, today)
	if v.Allowed || line(v, "ph-ltfrb").State != LineMissing {
		t.Fatal("no LTFRB document must block")
	}
	ok("ph-pa", "2026-TH-0001", "", p, "2027-03-01")
	v, _ = r.Check(c.ID, "NBC1234", today, today, today)
	if !v.Allowed {
		t.Fatalf("an unexpired provisional authority must meet the LTFRB line: %v", v.Reasons)
	}
	v, _ = r.Check(c.ID, "NBC1234", "2027-03-01", "2027-03-02", today)
	if v.Allowed {
		t.Fatal("the provisional authority ends on 1 March")
	}
}

func TestPortalTokenRotation(t *testing.T) {
	r := New()
	tok1, h1, _ := NewToken()
	c, _ := r.CreateCarrier("Sharma Roadways", India, "", "Asha", false, h1, now)
	if got, ok := r.CarrierByToken(tok1); !ok || got.ID != c.ID {
		t.Fatal("first link should open the carrier")
	}
	tok2, h2, _ := NewToken()
	must(t, r.IssueLink(c.ID, "Asha", h2, now))
	if _, ok := r.CarrierByToken(tok1); ok {
		t.Fatal("a replaced link must stop working")
	}
	if _, ok := r.CarrierByToken(tok2); !ok {
		t.Fatal("the new link should work")
	}
	if _, ok := r.CarrierByToken(""); ok {
		t.Fatal("an empty token opens nothing")
	}
}

func TestBoardWorstFirst(t *testing.T) {
	r, c := fleet(t, "2027-01-20")
	_, _ = r.DeclareVehicle(c.ID, "KA01CD5678", "carrier", now)
	rows := r.Board(today)
	if rows[0].State != LineMissing || rows[0].Subject != "KA01CD5678" {
		t.Fatalf("missing documents first, got %+v", rows[0].Line)
	}
	var soon *BoardRow
	for i := range rows {
		if rows[i].State == LineSoon {
			soon = &rows[i]
			break
		}
	}
	if soon == nil || soon.Group != "in-insurance" || *soon.DaysLeft != 10 {
		t.Fatalf("insurance expiring in 10 days must be flagged soon: %+v", soon)
	}
}

// ---- Found in review ----

// A renewal verified with no start date counted from the beginning of time,
// so a trip across a one-day gap in insurance was cleared.
func TestInsuranceNeedsValidFrom(t *testing.T) {
	r, c := fleet(t, "2027-01-15")
	s, err := r.Submit(SubmitInput{CarrierID: c.ID, Type: "in-insurance", Number: "POL-2", Plates: []string{"KA01AB1234"}, ValidFrom: "2027-01-17", Expiry: "2028-01-16", By: "carrier"}, file(), now)
	must(t, err)
	verify := DecideInput{SubmissionID: s.ID, Action: ActVerify, By: "Asha", Number: "POL-2", Plates: []string{"KA01AB1234"}, Expiry: "2028-01-16"}
	if _, err := r.Decide(verify, now); err == nil || !strings.Contains(err.Error(), "valid-from date") {
		t.Fatalf("insurance verified without its start date: %v", err)
	}
	verify.ValidFrom = "2027-01-17"
	_, err = r.Decide(verify, now)
	must(t, err)
	v, _ := r.Check(c.ID, "KA01AB1234", "2027-01-14", "2027-01-18", today)
	if v.Allowed || line(v, "in-insurance").CoveredThrough != "2027-01-15" {
		t.Fatalf("no insurance on the 16th must block: %+v", v.Reasons)
	}
}

// The verifier's reading wins, but a dispatcher must see it differs from the
// carrier's own upload before tendering on it.
func TestVerdictWarnsWhenReadingDiffersFromUpload(t *testing.T) {
	r, c := fleet(t, "2027-01-11")
	s, err := r.Submit(SubmitInput{CarrierID: c.ID, Type: "in-insurance", Number: "POL-2", Plates: []string{"KA01AB1234"}, ValidFrom: "2027-01-12", Expiry: "2027-01-15", By: "carrier"}, file(), now)
	must(t, err)
	_, err = r.Decide(DecideInput{SubmissionID: s.ID, Action: ActVerify, By: "Asha", Number: "POL-2", Plates: []string{"KA01AB1234"}, ValidFrom: "2027-01-12", Expiry: "2027-01-25"}, now)
	must(t, err)
	v, _ := r.Check(c.ID, "KA01AB1234", today, "2027-01-20", today)
	w := strings.Join(v.Warnings, " | ")
	if !v.Allowed || !strings.Contains(w, s.ID) || !strings.Contains(w, "expiry: uploaded 2027-01-15, verified 2027-01-25") {
		t.Fatalf("allowed=%v warnings=%s", v.Allowed, w)
	}
	if strings.Contains(w, "S-0005") {
		t.Fatal("a reading that matches its upload must not warn")
	}
}

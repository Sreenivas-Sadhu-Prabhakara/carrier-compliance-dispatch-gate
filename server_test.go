package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/carrier-compliance-dispatch-gate/internal/carrier"
)

var clock = time.Date(2027, 1, 10, 9, 0, 0, 0, time.Local)

var pdf = []byte("%PDF-1.4\n1 0 obj << >> endobj\ntrailer << >>\n%%EOF\n")

func newTest(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "d-data.json"))
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	s := NewServer(store, ui)
	s.now = func() time.Time { return clock }
	return s, store
}

type call struct {
	method, path string
	body         io.Reader
	ctype        string
	remote, host string
	token        string
	origin       string
}

func (s *Server) do(t *testing.T, c call) (int, map[string]any, string) {
	t.Helper()
	req := httptest.NewRequest(c.method, c.path, c.body)
	req.RemoteAddr = "127.0.0.1:5555"
	if c.remote != "" {
		req.RemoteAddr = c.remote
	}
	req.Host = "127.0.0.1:20159"
	if c.host != "" {
		req.Host = c.host
	}
	if c.ctype != "" {
		req.Header.Set("Content-Type", c.ctype)
	}
	if c.token != "" {
		req.Header.Set("X-Carrier-Token", c.token)
	}
	if c.origin != "" {
		req.Header.Set("Origin", c.origin)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out, w.Body.String()
}

func jsonCall(method, path string, v any) call {
	b, _ := json.Marshal(v)
	return call{method: method, path: path, body: bytes.NewReader(b), ctype: "application/json"}
}

func upload(fields map[string][]string, content []byte) (io.Reader, string) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, vs := range fields {
		for _, v := range vs {
			_ = mw.WriteField(k, v)
		}
	}
	if content != nil {
		fw, _ := mw.CreateFormFile("file", "PAN-AAZCS9478E.pdf")
		_, _ = fw.Write(content)
	}
	mw.Close()
	return &buf, mw.FormDataContentType()
}

func addCarrier(t *testing.T, s *Server) (string, string) {
	t.Helper()
	code, out, body := s.do(t, jsonCall("POST", "/api/carrier", map[string]any{"name": "Sharma Roadways", "market": "IN", "by": "Asha"}))
	if code != 200 {
		t.Fatal(body)
	}
	return out["carrier"].(map[string]any)["id"].(string), out["token"].(string)
}

func TestStaffConsoleOnlyOnThisComputer(t *testing.T) {
	s, _ := newTest(t)
	for _, c := range []call{
		{method: "GET", path: "/api/state", remote: "192.168.1.20:4000"},
		{method: "GET", path: "/api/state", host: "evil.example:20159"}, // DNS rebinding
		{method: "GET", path: "/", remote: "192.168.1.20:4000"},
	} {
		if code, _, _ := s.do(t, c); code != http.StatusForbidden {
			t.Errorf("%s %s from %s host %s: got %d", c.method, c.path, c.remote, c.host, code)
		}
	}
	if code, _, _ := s.do(t, call{method: "GET", path: "/portal.html", remote: "192.168.1.20:4000"}); code != 200 {
		t.Fatal("the portal page must open from the network")
	}
	if code, _, _ := s.do(t, call{method: "GET", path: "/api/state"}); code != 200 {
		t.Fatal("the console must open on loopback")
	}
}

func TestCrossSitePostRefused(t *testing.T) {
	s, _ := newTest(t)
	c := jsonCall("POST", "/api/carrier", map[string]any{"name": "X", "market": "IN", "by": "Asha"})
	c.origin = "https://evil.example"
	if code, _, _ := s.do(t, c); code != http.StatusForbidden {
		t.Fatalf("got %d", code)
	}
}

func TestPortalFlowToTender(t *testing.T) {
	s, store := newTest(t)
	id, token := addCarrier(t, s)
	lan := "192.168.1.20:4000"

	if code, _, _ := s.do(t, call{method: "GET", path: "/api/portal/me", remote: lan, token: "wrong"}); code != http.StatusUnauthorized {
		t.Fatal("a wrong link must be refused")
	}
	c := jsonCall("POST", "/api/portal/vehicle", map[string]string{"plate": "ka 01 ab 1234"})
	c.remote, c.token = lan, token
	if code, _, body := s.do(t, c); code != 200 {
		t.Fatal(body)
	}

	// A refused upload leaves no file behind.
	body, ct := upload(map[string][]string{"type": {"in-pan"}, "number": {"AAZCS9478"}}, pdf)
	if code, out, _ := s.do(t, call{method: "POST", path: "/api/portal/submit", body: body, ctype: ct, remote: lan, token: token}); code != 400 || !strings.Contains(out["error"].(string), "PAN form") {
		t.Fatalf("bad PAN: %d %v", code, out)
	}
	if entries, _ := os.ReadDir(store.FilesDir()); len(entries) != 0 {
		t.Fatal("a refused upload must not store its file")
	}
	// Not a PDF or image.
	body, ct = upload(map[string][]string{"type": {"in-pan"}, "number": {"AAZCS9478E"}}, []byte("<html><script>alert(1)</script>"))
	if code, _, _ := s.do(t, call{method: "POST", path: "/api/portal/submit", body: body, ctype: ct, remote: lan, token: token}); code != 400 {
		t.Fatal("an HTML file must be refused")
	}

	type doc struct {
		typ, number, extra, exp string
		plates                  []string
	}
	docs := []doc{
		{"in-pan", "AAZCS9478E", "", "", nil},
		{"in-gst-reg", "29AAZCS9478E1Z7", "", "", nil},
		{"in-bank", "001234567890", "SBIN0001234", "", nil},
		{"in-rc", "CH1", "", "2035-01-01", []string{"KA01AB1234"}},
		{"in-insurance", "P1", "", "2027-06-30", []string{"KA01AB1234"}},
		{"in-permit", "NP1", "", "2028-03-31", []string{"KA01AB1234"}},
	}
	for i, d := range docs {
		f := map[string][]string{"type": {d.typ}, "number": {d.number}, "extra": {d.extra}, "expiry": {d.exp}, "plates": d.plates}
		body, ct := upload(f, append(pdf, byte(i)))
		code, out, raw := s.do(t, call{method: "POST", path: "/api/portal/submit", body: body, ctype: ct, remote: lan, token: token})
		if code != 200 {
			t.Fatal(raw)
		}
		subID := out["id"].(string)
		// The queue must not show the carrier's typing.
		_, _, q := s.do(t, call{method: "GET", path: "/api/queue"})
		if d.number != "" && strings.Contains(q, d.number) {
			t.Fatalf("the queue leaks the uploaded number %s", d.number)
		}
		from := "" // an insurance policy's start date must be read off it
		if d.typ == "in-insurance" {
			from = "2026-07-01"
		}
		code, _, raw = s.do(t, jsonCall("POST", "/api/decision", map[string]any{"submissionId": subID, "action": "verify", "by": "Asha",
			"number": d.number, "extra": d.extra, "validFrom": from, "expiry": d.exp, "plates": d.plates}))
		if code != 200 {
			t.Fatal(raw)
		}
	}
	code, out, raw := s.do(t, jsonCall("POST", "/api/tender", map[string]string{"carrierId": id, "plate": "KA01AB1234", "start": "2027-01-10", "end": "2027-01-14", "loadRef": "LR-1", "by": "Asha"}))
	if code != 200 || out["allowed"] != true {
		t.Fatal(raw)
	}
	// Past the insurance: blocked, and recorded.
	_, out, _ = s.do(t, jsonCall("POST", "/api/tender", map[string]string{"carrierId": id, "plate": "KA01AB1234", "start": "2027-06-29", "end": "2027-07-02", "loadRef": "LR-2", "by": "Asha"}))
	if out["allowed"] != false {
		t.Fatal("a trip past the insurance expiry must be blocked")
	}
	_, _, csv := s.do(t, call{method: "GET", path: "/api/tenders.csv"})
	if !strings.Contains(csv, "TENDERED") || !strings.Contains(csv, "BLOCKED") {
		t.Fatal(csv)
	}
	// The stored file is served back, and carries no identifier in its name.
	_, _, file := s.do(t, call{method: "GET", path: "/api/file?id=S-0001"})
	if !strings.HasPrefix(file, "%PDF") {
		t.Fatal("stored file not served")
	}
	entries, _ := os.ReadDir(store.FilesDir())
	for _, e := range entries {
		if strings.Contains(e.Name(), "AAZCS") {
			t.Fatal("a stored file name carries the PAN")
		}
	}
	// The portal cannot use staff routes, even with its token.
	if code, _, _ := s.do(t, call{method: "GET", path: "/api/carrier?id=" + id, remote: lan, token: token}); code != http.StatusForbidden {
		t.Fatal("the portal link must not open the staff API")
	}
}

func TestSettingsReportEffect(t *testing.T) {
	s, _ := newTest(t)
	id, _ := addCarrier(t, s)
	s.do(t, jsonCall("POST", "/api/vehicle", map[string]string{"carrierId": id, "plate": "KA01AB1234", "by": "Asha"}))
	for _, g := range []string{"in-pan", "in-gst", "in-bank", "in-rc", "in-insurance"} {
		s.do(t, jsonCall("PUT", "/api/settings", map[string]any{"by": "Asha", "group": g, "required": false}))
	}
	_, out, _ := s.do(t, jsonCall("PUT", "/api/settings", map[string]any{"by": "Asha", "group": "in-permit", "required": false}))
	if out["clearedBefore"].(float64) != 0 || out["clearedAfter"].(float64) != 0 {
		t.Fatalf("switching everything off must not clear a truck: %v", out)
	}
	if code, _, _ := s.do(t, jsonCall("PUT", "/api/settings", map[string]any{"by": "Asha", "group": "no-such", "required": false})); code != 400 {
		t.Fatal("an unknown checklist line must be refused")
	}
}

func TestCSVCellEscapesFormulas(t *testing.T) {
	if cell("=HYPERLINK(1)") != "'=HYPERLINK(1)" || cell("LR-1") != "LR-1" {
		t.Fatal("formula escape")
	}
}

func TestStoredFileChangeDetected(t *testing.T) {
	_, store := newTest(t)
	name, err := store.PutFile(pdf)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.FilesDir(), name), []byte("%PDF-forged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.OpenFile(name); err == nil {
		t.Fatal("a stored document changed after upload must be refused")
	}
}

func TestDamagedDataFileRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty": "", "cut": `{"carriers":[{"id":"C-0001"`} {
		p := filepath.Join(dir, name+"-data.json")
		_ = os.WriteFile(p, []byte(content), 0o600)
		if _, err := OpenStore(p); err == nil {
			t.Errorf("%s file must be refused, not opened as a new register", name)
		}
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	_, store := newTest(t)
	err := store.Write(func(r *carrier.Register) error {
		_, _ = r.CreateCarrier("Half Done", carrier.India, "", "Asha", false, "h", clock)
		return errors.New("stop")
	})
	if err == nil {
		t.Fatal("want the error back")
	}
	store.Read(func(r *carrier.Register) {
		if len(r.Carriers) != 0 {
			t.Fatal("a failed write must leave memory untouched")
		}
	})
	if _, err := os.Stat(store.Path()); !os.IsNotExist(err) {
		t.Fatal("a failed write must not create the file")
	}
}

func TestSavedRegisterReopens(t *testing.T) {
	s, store := newTest(t)
	addCarrier(t, s)
	again, err := OpenStore(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(r *carrier.Register) {
		if len(r.Carriers) != 1 || r.Carriers[0].Name != "Sharma Roadways" {
			t.Fatal("not reloaded")
		}
	})
	info, _ := os.Stat(store.Path())
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v", info.Mode().Perm())
	}
}

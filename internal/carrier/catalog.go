package carrier

// This file is the one place the document checklist lives: which documents
// a carrier is asked for in each market, which of them expire, and how the
// number on each is checked. Every other file reads it from here.
//
// Nothing here computes how long a document lasts. The expiry date is always
// read off the document itself by the person who verifies it, because the
// validity periods (a truck's LTFRB franchise, an Indian state permit, an
// insurance term) differ by case and were not confirmed for this tool.

// Market is the country whose rules a carrier is checked against.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// Label is the market's name as the interface shows it.
func (m Market) Label() string {
	switch m {
	case India:
		return "India"
	case Philippines:
		return "Philippines"
	}
	return string(m)
}

// Scope says what a document belongs to: the carrier as a business, or one
// or more of its vehicles.
type Scope string

const (
	ScopeCarrier Scope = "carrier"
	ScopeVehicle Scope = "vehicle"
)

// IDKind names the format check run on a document's number.
type IDKind string

const (
	IDFree   IDKind = ""       // any non-empty text
	IDPAN    IDKind = "pan"    // Indian PAN, AAAAA9999A
	IDGSTIN  IDKind = "gstin"  // Indian GSTIN, 15 characters with a check character
	IDTIN    IDKind = "tin"    // Philippine TIN, 9 digits and an optional branch code
	IDBankNo IDKind = "bankno" // a bank account number: digits only
	IDIFSC   IDKind = "ifsc"   // Indian IFSC, AAAA0XXXXXX
)

// DocType is one kind of document a carrier can upload.
type DocType struct {
	Code    string `json:"code"`
	Market  Market `json:"market"`
	Group   string `json:"group"` // the requirement this document satisfies
	Label   string `json:"label"`
	Scope   Scope  `json:"scope"`
	Expires bool   `json:"expires"` // the verifier must read an expiry date off it
	// The verifier must also type the start date: a policy bought after the
	// last one lapsed covers no day before it starts.
	FromRequired bool `json:"fromRequired,omitempty"`
	// The document's own number, and an optional second identifier.
	NumberLabel string `json:"numberLabel"`
	NumberKind  IDKind `json:"numberKind"`
	ExtraLabel  string `json:"extraLabel,omitempty"`
	ExtraKind   IDKind `json:"extraKind,omitempty"`
	Hint        string `json:"hint,omitempty"`
}

// Requirement is one line of the checklist. It is met by any one of its
// document types; most have exactly one.
type Requirement struct {
	Group  string   `json:"group"`
	Market Market   `json:"market"`
	Label  string   `json:"label"`
	Scope  Scope    `json:"scope"`
	Types  []string `json:"types"`
	Basis  string   `json:"basis"` // why it is on the list, in plain words
}

var docTypes = []DocType{
	// ---------- India ----------
	{Code: "in-pan", Market: India, Group: "in-pan", Label: "PAN card", Scope: ScopeCarrier,
		NumberLabel: "PAN", NumberKind: IDPAN,
		Hint: "Of the business or of the owner, as it appears on the card."},
	{Code: "in-gst-reg", Market: India, Group: "in-gst", Label: "GST registration certificate", Scope: ScopeCarrier,
		NumberLabel: "GSTIN", NumberKind: IDGSTIN},
	{Code: "in-gst-decl", Market: India, Group: "in-gst", Label: "Carrier's declaration that it is not registered under GST", Scope: ScopeCarrier, Expires: true,
		NumberLabel: "Declaration reference or date",
		Hint:        "Not a government document: your own form, signed by the carrier. Put the end of the period it covers as its expiry date, for example the end of the financial year, so it is asked for again."},
	{Code: "in-bank", Market: India, Group: "in-bank", Label: "Bank account proof (cancelled cheque or bank letter)", Scope: ScopeCarrier,
		NumberLabel: "Account number", NumberKind: IDBankNo, ExtraLabel: "IFSC", ExtraKind: IDIFSC},
	{Code: "in-rc", Market: India, Group: "in-rc", Label: "Registration certificate (RC)", Scope: ScopeVehicle, Expires: true,
		NumberLabel: "Chassis number or RC serial",
		Hint:        "Expiry is the registration validity printed on the RC. If none is printed, the verifier records that instead."},
	{Code: "in-insurance", Market: India, Group: "in-insurance", Label: "Motor insurance policy", Scope: ScopeVehicle, Expires: true, FromRequired: true,
		NumberLabel: "Policy number",
		Hint:        "Fill in valid from as well as expiry: a renewal bought early does not cover a trip before it starts."},
	{Code: "in-permit", Market: India, Group: "in-permit", Label: "Goods carriage permit (state or national permit)", Scope: ScopeVehicle, Expires: true,
		NumberLabel: "Permit number",
		Hint:        "Validity is read off the permit; this tool does not assume a period."},

	// ---------- Philippines ----------
	{Code: "ph-tin", Market: Philippines, Group: "ph-tin", Label: "BIR Certificate of Registration (TIN)", Scope: ScopeCarrier,
		NumberLabel: "TIN with branch code", NumberKind: IDTIN},
	{Code: "ph-bank", Market: Philippines, Group: "ph-bank", Label: "Bank account proof (bank certificate or passbook page)", Scope: ScopeCarrier,
		NumberLabel: "Account number", NumberKind: IDBankNo, ExtraLabel: "Bank and branch"},
	{Code: "ph-lto", Market: Philippines, Group: "ph-lto", Label: "LTO Certificate of Registration and latest Official Receipt", Scope: ScopeVehicle, Expires: true,
		NumberLabel: "MV file number or OR number",
		Hint:        "Expiry is the registration renewal date. Renewal needs an emission test (PETC) or a PMVIC inspection; this tool does not assume how long a test result stays valid."},
	{Code: "ph-cpc", Market: Philippines, Group: "ph-ltfrb", Label: "LTFRB Certificate of Public Convenience (franchise)", Scope: ScopeVehicle, Expires: true,
		NumberLabel: "Case number",
		Hint:        "Tick every truck the franchise lists. Validity is read off the certificate; how long a truck franchise lasts was not confirmed for this tool."},
	{Code: "ph-pa", Market: Philippines, Group: "ph-ltfrb", Label: "LTFRB Provisional Authority", Scope: ScopeVehicle, Expires: true,
		NumberLabel: "Case number",
		Hint:        "An older report says a truck's provisional authority runs one year (check current rules). The expiry date is read off the document, never computed."},
	{Code: "ph-insurance", Market: Philippines, Group: "ph-insurance", Label: "Motor vehicle insurance policy", Scope: ScopeVehicle, Expires: true, FromRequired: true,
		NumberLabel: "Policy or certificate of cover number",
		Hint:        "Fill in valid from as well as expiry: a renewal bought early does not cover a trip before it starts."},
}

var requirements = []Requirement{
	{Group: "in-pan", Market: India, Label: "PAN", Scope: ScopeCarrier, Basis: "Income-tax identity of the carrier, needed for TDS on freight."},
	{Group: "in-gst", Market: India, Label: "GST registration, or a declaration of non-registration", Scope: ScopeCarrier, Basis: "Decides how GST on freight is charged; either document meets it."},
	{Group: "in-bank", Market: India, Label: "Bank account for freight payment", Scope: ScopeCarrier, Basis: "Your own payment control, not a statutory document."},
	{Group: "in-rc", Market: India, Label: "Registration certificate", Scope: ScopeVehicle, Basis: "Motor Vehicles Act 1988, s.39: a vehicle must be registered before use in a public place."},
	{Group: "in-insurance", Market: India, Label: "Motor insurance", Scope: ScopeVehicle, Basis: "Motor Vehicles Act 1988, s.146: third-party insurance must be in force."},
	{Group: "in-permit", Market: India, Label: "Goods carriage permit", Scope: ScopeVehicle, Basis: "Motor Vehicles Act 1988, s.66: a transport vehicle needs a permit; some vehicles are exempt (check current rules)."},

	{Group: "ph-tin", Market: Philippines, Label: "BIR registration (TIN)", Scope: ScopeCarrier, Basis: "Tax identity of the carrier, needed for withholding on freight."},
	{Group: "ph-bank", Market: Philippines, Label: "Bank account for freight payment", Scope: ScopeCarrier, Basis: "Your own payment control, not a statutory document."},
	{Group: "ph-lto", Market: Philippines, Label: "LTO registration", Scope: ScopeVehicle, Basis: "LTO: a vehicle on the road must be registered and renewed."},
	{Group: "ph-ltfrb", Market: Philippines, Label: "LTFRB franchise or unexpired provisional authority", Scope: ScopeVehicle, Basis: "LTFRB: a truck for hire needs a CPC, or a provisional authority while it is pending. Either meets it."},
	{Group: "ph-insurance", Market: Philippines, Label: "Motor vehicle insurance", Scope: ScopeVehicle, Basis: "Insurance cover for the vehicle; check what your own contract requires."},
}

func init() {
	for i := range requirements {
		for _, t := range docTypes {
			if t.Group == requirements[i].Group {
				requirements[i].Types = append(requirements[i].Types, t.Code)
			}
		}
	}
}

// DocTypes is every document type, in checklist order.
func DocTypes() []DocType { return append([]DocType(nil), docTypes...) }

// Requirements is every checklist line, in checklist order.
func Requirements() []Requirement {
	out := make([]Requirement, len(requirements))
	for i, r := range requirements {
		r.Types = append([]string(nil), r.Types...)
		out[i] = r
	}
	return out
}

// FindDocType looks a document type up by its code.
func FindDocType(code string) (DocType, bool) {
	for _, t := range docTypes {
		if t.Code == code {
			return t, true
		}
	}
	return DocType{}, false
}

func findRequirement(group string) (Requirement, bool) {
	for _, r := range Requirements() {
		if r.Group == group {
			return r, true
		}
	}
	return Requirement{}, false
}

// ParseMarket accepts IN or PH and nothing else.
func ParseMarket(s string) (Market, error) {
	switch Market(s) {
	case India, Philippines:
		return Market(s), nil
	}
	return "", errorf("%q is not a market: use IN or PH", s)
}

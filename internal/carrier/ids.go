package carrier

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

func errorf(format string, args ...any) error { return fmt.Errorf(format, args...) }

// key strips case, spaces and punctuation, so "MH 12-AB 1234" and
// "mh12ab1234", or "A.B.C. Roadlines" and "abc roadlines", are one thing.
func key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// PlateKey is the form a plate number is matched in.
func PlateKey(plate string) (string, error) {
	k := key(plate)
	if len(k) < 4 || len(k) > 12 {
		return "", errorf("%q does not look like a plate number: it needs 4 to 12 letters and digits", plate)
	}
	return k, nil
}

func isUpper(c byte) bool { return c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// CheckID returns the number in its normal form, or an error that says what
// is wrong with it. A number that passes is well formed, nothing more: it has
// not been checked with the tax department, GSTN or the bank.
func CheckID(kind IDKind, label, raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errorf("%s is empty", label)
	}
	switch kind {
	case IDFree:
		if len(s) > 120 {
			return "", errorf("%s is longer than 120 characters", label)
		}
		return s, nil
	case IDPAN:
		k := key(s)
		if !pan(k) {
			return "", errorf("%s %q is not in PAN form: five letters, four digits, one letter (AAAAA9999A)", label, raw)
		}
		return k, nil
	case IDGSTIN:
		k := key(s)
		if len(k) != 15 || !isDigit(k[0]) || !isDigit(k[1]) || !pan(k[2:12]) || k[13] != 'Z' {
			return "", errorf("%s %q is not in GSTIN form: two-digit state code, the 10-character PAN, an entity character, Z, a check character", label, raw)
		}
		if !gstinCheck(k) {
			return "", errorf("%s %q has the wrong check character (the last one): a character has been mistyped", label, raw)
		}
		return k, nil
	case IDTIN:
		var digits strings.Builder
		for _, r := range s {
			switch {
			case r >= '0' && r <= '9':
				digits.WriteRune(r)
			case r == '-' || r == ' ':
			default:
				return "", errorf("%s %q may hold only digits, spaces and dashes", label, raw)
			}
		}
		d := digits.String()
		if len(d) < 9 || len(d) > 14 || (len(d) > 9 && len(d) < 12) {
			return "", errorf("%s %q needs 9 digits, then a branch code of 3 to 5 digits (000 or 00000 for the head office)", label, raw)
		}
		out := d[0:3] + "-" + d[3:6] + "-" + d[6:9]
		if len(d) > 9 {
			out += "-" + d[9:]
		}
		return out, nil
	case IDBankNo:
		d := strings.NewReplacer(" ", "", "-", "").Replace(s)
		if d == "" {
			return "", errorf("%s is empty", label)
		}
		for i := 0; i < len(d); i++ {
			if !isDigit(d[i]) {
				return "", errorf("%s %q may hold only digits (spaces and dashes are dropped)", label, raw)
			}
		}
		if len(d) > 34 {
			return "", errorf("%s %q is longer than any account number", label, raw)
		}
		return d, nil
	case IDIFSC:
		k := key(s)
		if len(k) != 11 || !isUpper(k[0]) || !isUpper(k[1]) || !isUpper(k[2]) || !isUpper(k[3]) || k[4] != '0' {
			return "", errorf("%s %q is not in IFSC form: four letters, a zero, six letters or digits", label, raw)
		}
		return k, nil
	}
	return "", errorf("unknown number kind %q", kind)
}

func pan(k string) bool {
	if len(k) != 10 {
		return false
	}
	for i := 0; i < 10; i++ {
		letter := i < 5 || i == 9
		if letter && !isUpper(k[i]) || !letter && !isDigit(k[i]) {
			return false
		}
	}
	return true
}

// gstinCheck validates the 15th character with the Luhn mod 36 algorithm
// over 0-9A-Z, as python-stdnum's in_.gstin does.
func gstinCheck(k string) bool {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	sum := 0
	for i := 0; i < 15; i++ {
		v := strings.IndexByte(alphabet, k[14-i])
		if v < 0 {
			return false
		}
		if i%2 == 1 {
			v *= 2
		}
		sum += v/36 + v%36
	}
	return sum%36 == 0
}

// ---------- dates ----------

// Dates are carried as YYYY-MM-DD strings, which compare correctly as text.
// A document is valid through the whole of its expiry date.
const (
	dateLayout = "2006-01-02"
	openStart  = "0001-01-01"
	openEnd    = "9999-12-31"
)

// ParseDate checks a YYYY-MM-DD date. Empty is allowed and returned empty.
func ParseDate(label, s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	t, err := time.Parse(dateLayout, s)
	if err != nil || t.Year() < 1990 || t.Year() > 2200 {
		return "", errorf("%s %q is not a date in the form YYYY-MM-DD", label, s)
	}
	return t.Format(dateLayout), nil
}

func nextDay(d string) string {
	if d == openEnd {
		return d
	}
	t, _ := time.Parse(dateLayout, d)
	return t.AddDate(0, 0, 1).Format(dateLayout)
}

// DaysBetween counts whole days from a to b (negative if b is before a).
func DaysBetween(a, b string) int {
	ta, _ := time.Parse(dateLayout, a)
	tb, _ := time.Parse(dateLayout, b)
	return int(tb.Sub(ta).Hours() / 24)
}

// Today is the calendar date on this machine's clock at t.
func Today(t time.Time) string { return t.Format(dateLayout) }

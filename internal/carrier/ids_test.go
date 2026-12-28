package carrier

import "testing"

func TestCheckID(t *testing.T) {
	good := []struct {
		kind     IDKind
		in, want string
	}{
		{IDPAN, "aazcs 9478 e", "AAZCS9478E"},
		{IDGSTIN, "29 AAZCS9478E 1Z7", validGSTIN}, // the worked example in Razorpay's GSTIN explainer
		{IDTIN, "123456789", "123-456-789"},
		{IDTIN, "123-456-789-000", "123-456-789-000"},
		{IDTIN, "123 456 789 00000", "123-456-789-00000"},
		{IDBankNo, "0012 3456-78", "0012345678"},
		{IDIFSC, "sbin0001234", "SBIN0001234"},
		{IDIFSC, "RBIS0CBDTER", "RBIS0CBDTER"}, // RBI's own Mumbai office
	}
	for _, g := range good {
		got, err := CheckID(g.kind, "x", g.in)
		if err != nil || got != g.want {
			t.Errorf("%s %q: got %q, %v", g.kind, g.in, got, err)
		}
	}
	bad := []struct {
		kind IDKind
		in   string
	}{
		{IDPAN, "AAZCS94781"}, {IDPAN, "1AZCS9478E"}, {IDPAN, ""},
		{IDGSTIN, "29AAZCS9478E1Z8"}, // one character off
		{IDGSTIN, "29AAZCS9478E1Y7"}, // 14th is not Z
		{IDGSTIN, "29AAZCS9478E1Z"},  // short
		{IDTIN, "12345678"}, {IDTIN, "1234567890"}, {IDTIN, "123456789O00"},
		{IDBankNo, "12A45"}, {IDIFSC, "SBIN1001234"}, {IDIFSC, "SBI00012345"},
	}
	for _, b := range bad {
		if got, err := CheckID(b.kind, "x", b.in); err == nil {
			t.Errorf("%s %q should be refused, got %q", b.kind, b.in, got)
		}
	}
}

func TestEveryCheckCharacterMistypeCaught(t *testing.T) {
	// Changing the check character to any other value must fail.
	for _, c := range "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ" {
		g := validGSTIN[:14] + string(c)
		if ok := gstinCheck(g); ok != (g == validGSTIN) {
			t.Errorf("%s: check says %v", g, ok)
		}
	}
}

func TestPlateKeyAndDates(t *testing.T) {
	if k, _ := PlateKey(" ka-01 ab.1234 "); k != "KA01AB1234" {
		t.Fatal(k)
	}
	if _, err := PlateKey("AB1"); err == nil {
		t.Fatal("too short")
	}
	if _, err := ParseDate("d", "2027-02-30"); err == nil {
		t.Fatal("30 February is not a date")
	}
	if nextDay("2027-12-31") != "2028-01-01" || nextDay(openEnd) != openEnd {
		t.Fatal("nextDay")
	}
	if DaysBetween("2027-01-10", "2027-03-10") != 59 {
		t.Fatal("days")
	}
}

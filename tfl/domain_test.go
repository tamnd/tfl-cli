package tfl

import (
	"testing"

	"github.com/tamnd/any-cli/kit"
)

// These tests are offline: they exercise the URI driver's pure string functions
// and the host wiring (resolve), which need no network. The client's
// HTTP behaviour is covered in tfl_test.go.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "tfl" {
		t.Errorf("Scheme = %q, want tfl", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "tfl" {
		t.Errorf("Identity.Binary = %q, want tfl", info.Identity.Binary)
	}
}

func TestClassifyLine(t *testing.T) {
	cases := []struct{ in, typ, id string }{
		{"jubilee", "line", "jubilee"},
		{"bakerloo", "line", "bakerloo"},
		{"elizabeth-line", "line", "elizabeth-line"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil || typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, typ, id, err, tc.typ, tc.id)
		}
	}
}

func TestClassifyStop(t *testing.T) {
	cases := []struct{ in, typ, id string }{
		{"940GZZLUASL", "stop", "940GZZLUASL"},
		{"1000034", "stop", "1000034"},
		{"1000197", "stop", "1000197"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil || typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, typ, id, err, tc.typ, tc.id)
		}
	}
}

func TestLocateLine(t *testing.T) {
	got, err := Domain{}.Locate("line", "jubilee")
	want := "https://tfl.gov.uk/tube/jubilee"
	if err != nil || got != want {
		t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestLocateStop(t *testing.T) {
	got, err := Domain{}.Locate("stop", "940GZZLUASL")
	want := BaseURL + "/StopPoint/940GZZLUASL"
	if err != nil || got != want {
		t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestLocateUnknownType(t *testing.T) {
	_, err := Domain{}.Locate("unknown", "foo")
	if err == nil {
		t.Error("Locate with unknown type should return error")
	}
}

func TestClassifyEmpty(t *testing.T) {
	_, _, err := Domain{}.Classify("")
	if err == nil {
		t.Error("Classify(\"\") should return error")
	}
}

// TestHostWiring mounts the driver in a kit Host and checks that the domain
// is registered and that Classify+Locate round-trips work via ResolveOn.
func TestHostWiring(t *testing.T) {
	h, err := kit.Open()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := h.Domain("tfl"); !ok {
		t.Fatal("tfl not mounted on host")
	}

	// ResolveOn classifies a bare input under the tfl scheme.
	got, err := h.ResolveOn("tfl", "jubilee")
	if err != nil {
		t.Fatalf("ResolveOn: %v", err)
	}
	if got.String() != "tfl://line/jubilee" {
		t.Errorf("ResolveOn = %q, want tfl://line/jubilee", got.String())
	}

	// A NaPTAN stop ID should resolve to a stop URI.
	got2, err := h.ResolveOn("tfl", "940GZZLUASL")
	if err != nil {
		t.Fatalf("ResolveOn stop: %v", err)
	}
	if got2.String() != "tfl://stop/940GZZLUASL" {
		t.Errorf("ResolveOn stop = %q, want tfl://stop/940GZZLUASL", got2.String())
	}
}

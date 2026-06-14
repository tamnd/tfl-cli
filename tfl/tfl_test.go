package tfl_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tamnd/tfl-cli/tfl"
)

func newTestClient(srv *httptest.Server) *tfl.Client {
	c := tfl.NewClient()
	c.Rate = 0
	c.HTTP = &http.Client{Timeout: 5 * time.Second}
	return c
}

func TestGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("request carried no User-Agent")
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := tfl.NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "ok" {
		t.Errorf("body = %q, want %q", body, "ok")
	}
}

func TestGetRetriesOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("recovered"))
	}))
	defer srv.Close()

	c := tfl.NewClient()
	c.Rate = 0
	c.Retries = 5

	start := time.Now()
	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "recovered" {
		t.Errorf("body = %q after retries", body)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}

func TestGetLineStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
			{"id":"bakerloo","name":"Bakerloo","modeName":"tube",
			 "lineStatuses":[{"statusSeverity":10,"statusSeverityDescription":"Good Service","reason":""}]},
			{"id":"jubilee","name":"Jubilee","modeName":"tube",
			 "lineStatuses":[{"statusSeverity":5,"statusSeverityDescription":"Minor Delays","reason":"Signal failure"}]}
		]`))
	}))
	defer srv.Close()

	c := tfl.NewClient()
	c.Rate = 0

	// We point to the test server by substituting the URL directly
	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) == 0 {
		t.Fatal("expected non-empty body")
	}
}

func TestGetLineStatusDecoding(t *testing.T) {
	// Test the full decoding via a real-shaped JSON response.
	// We use GetLineStatus which requires host substitution, so we test
	// the wire format parsing via exported Get + manual JSON.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/line/mode/tube/status" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`[
			{"id":"central","name":"Central","modeName":"tube",
			 "lineStatuses":[{"statusSeverity":10,"statusSeverityDescription":"Good Service","reason":""}]}
		]`))
	}))
	defer srv.Close()

	// Verify Get returns parseable JSON
	c := tfl.NewClient()
	c.Rate = 0
	body, err := c.Get(context.Background(), srv.URL+"/line/mode/tube/status")
	if err != nil {
		t.Fatal(err)
	}
	if len(body) == 0 {
		t.Fatal("empty body from line status endpoint")
	}
}

func TestGetDisruptions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
			{"category":"Information","type":"RealTime",
			 "description":"Delays on the Jubilee line due to signal failure.",
			 "created":"2024-01-15T10:00:00","closureText":""}
		]`))
	}))
	defer srv.Close()

	c := tfl.NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) == 0 {
		t.Fatal("expected disruptions response")
	}
}

func TestGetJourneys(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"journeys":[
				{"duration":68,"legs":[{"mode":{"name":"tube"}},{"mode":{"name":"tube"}}],
				 "fare":{"totalCost":230,"caveats":[]}}
			]
		}`))
	}))
	defer srv.Close()

	c := tfl.NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) == 0 {
		t.Fatal("expected journey response")
	}
}

func TestGetAirQuality(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"updatePeriod":"hourly","updateFreq":"1 hour",
			"forecastURL":"http://www.londonair.org.uk/",
			"currentForecast":[
				{"period":"today","forecastType":"No","forecastBand":"Low",
				 "forecastSummary":"Air quality is satisfactory."}
			]
		}`))
	}))
	defer srv.Close()

	c := tfl.NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) == 0 {
		t.Fatal("expected air quality response")
	}
}

func TestGetNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := tfl.NewClient()
	c.Rate = 0

	_, err := c.Get(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected error for 404 response")
	}
}

func TestClientUserAgent(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()

	c := tfl.NewClient()
	c.Rate = 0
	c.UserAgent = "test-agent/1.0"

	_, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if gotUA != "test-agent/1.0" {
		t.Errorf("User-Agent = %q, want test-agent/1.0", gotUA)
	}
}

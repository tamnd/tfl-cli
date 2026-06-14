// Package tfl is the library behind the tfl command line:
// the HTTP client, request shaping, and the typed data models for the
// Transport for London Unified API (api.tfl.gov.uk).
//
// The Client here is the spine every command shares. It sets a real
// User-Agent, paces requests so a busy session stays polite, and retries the
// transient failures (429 and 5xx) that any public API throws under load.
package tfl

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// DefaultUserAgent identifies the client to TfL.
const DefaultUserAgent = "tfl-cli/dev (+https://github.com/tamnd/tfl-cli)"

// Host is the TfL Unified API host.
const Host = "api.tfl.gov.uk"

// BaseURL is the root every request is built from.
const BaseURL = "https://" + Host

// Client talks to api.tfl.gov.uk over HTTP.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int

	last time.Time
}

// NewClient returns a Client with sensible defaults: a 30s timeout, a 200ms
// minimum gap between requests, and five retries on transient errors.
func NewClient() *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 30 * time.Second},
		UserAgent: DefaultUserAgent,
		Rate:      200 * time.Millisecond,
		Retries:   5,
	}
}

// Get fetches url and returns the response body. It paces and retries according
// to the client's settings.
func (c *Client) Get(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, url)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", url, lastErr)
}

func (c *Client) do(ctx context.Context, url string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}

// --- Output types ---

// LineStatus is one tube/bus/rail line with its current service status.
type LineStatus struct {
	ID         string `json:"id"          kit:"id"`
	Name       string `json:"name"`
	Mode       string `json:"mode"`
	Severity   int    `json:"severity"`
	StatusDesc string `json:"status"`
	Reason     string `json:"reason"`
}

// Disruption is an active service disruption on the TfL network.
type Disruption struct {
	Category    string `json:"category"     kit:"id"`
	Type        string `json:"type"`
	Description string `json:"description"`
	CreatedTime string `json:"created_time"`
	ClosureText string `json:"closure_text"`
}

// Journey is one journey option returned by the journey planner.
type Journey struct {
	Duration int    `json:"duration_min" kit:"id"`
	Legs     int    `json:"legs"`
	Fare     string `json:"fare"`
}

// AirQuality is the London air quality data.
type AirQuality struct {
	UpdatePeriod    string        `json:"update_period" kit:"id"`
	UpdateFreq      string        `json:"update_freq"`
	ForecastURL     string        `json:"forecast_url"`
	CurrentForecast []AirForecast `json:"current_forecast"`
}

// AirForecast is one period's air quality forecast.
type AirForecast struct {
	Period          string `json:"period"`
	ForecastType    string `json:"forecast_type"`
	ForecastBand    string `json:"forecast_band"`
	ForecastSummary string `json:"forecast_summary"`
}

// --- wire types (unexported, match TfL API JSON) ---

type wireLineStatus struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ModeName    string `json:"modeName"`
	LineStatuses []struct {
		StatusSeverity            int    `json:"statusSeverity"`
		StatusSeverityDescription string `json:"statusSeverityDescription"`
		Reason                    string `json:"reason"`
	} `json:"lineStatuses"`
}

type wireDisruption struct {
	Category    string `json:"category"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Created     string `json:"created"`
	ClosureText string `json:"closureText"`
}

type wireJourneyResult struct {
	Journeys []struct {
		Duration int `json:"duration"`
		Legs     []struct {
			Mode struct {
				Name string `json:"name"`
			} `json:"mode"`
		} `json:"legs"`
		Fare *struct {
			TotalCost int `json:"totalCost"`
		} `json:"fare"`
	} `json:"journeys"`
}

type wireAirQuality struct {
	UpdatePeriod    string `json:"updatePeriod"`
	UpdateFreq      string `json:"updateFreq"`
	ForecastURL     string `json:"forecastURL"`
	CurrentForecast []struct {
		Period          string `json:"period"`
		ForecastType    string `json:"forecastType"`
		ForecastBand    string `json:"forecastBand"`
		ForecastSummary string `json:"forecastSummary"`
	} `json:"currentForecast"`
}

// --- API methods ---

// GetLineStatus fetches line statuses for the given mode.
// mode can be "tube", "bus", "dlr", "overground", "elizabeth-line", or "all".
func (c *Client) GetLineStatus(ctx context.Context, mode string) ([]*LineStatus, error) {
	modeParam := mode
	if mode == "all" {
		modeParam = "bus,tube,dlr,overground,elizabeth-line"
	}
	url := BaseURL + "/line/mode/" + modeParam + "/status"
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var wire []wireLineStatus
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("decode line status: %w", err)
	}
	out := make([]*LineStatus, 0, len(wire))
	for _, w := range wire {
		ls := &LineStatus{
			ID:   w.ID,
			Name: w.Name,
			Mode: w.ModeName,
		}
		if len(w.LineStatuses) > 0 {
			ls.Severity = w.LineStatuses[0].StatusSeverity
			ls.StatusDesc = w.LineStatuses[0].StatusSeverityDescription
			ls.Reason = w.LineStatuses[0].Reason
		}
		out = append(out, ls)
	}
	return out, nil
}

// GetDisruptions fetches active disruptions for the given mode.
func (c *Client) GetDisruptions(ctx context.Context, mode string) ([]*Disruption, error) {
	url := BaseURL + "/line/" + mode + "/disruption"
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var wire []wireDisruption
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("decode disruptions: %w", err)
	}
	out := make([]*Disruption, 0, len(wire))
	for _, w := range wire {
		out = append(out, &Disruption{
			Category:    w.Category,
			Type:        w.Type,
			Description: w.Description,
			CreatedTime: w.Created,
			ClosureText: w.ClosureText,
		})
	}
	return out, nil
}

// GetJourneys fetches journey options between two points.
func (c *Client) GetJourneys(ctx context.Context, from, to, mode string) ([]*Journey, error) {
	url := fmt.Sprintf("%s/Journey/JourneyResults/%s/to/%s?mode=%s&timeIs=Departing",
		BaseURL, from, to, mode)
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var wire wireJourneyResult
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("decode journey: %w", err)
	}
	out := make([]*Journey, 0, len(wire.Journeys))
	for _, j := range wire.Journeys {
		fare := ""
		if j.Fare != nil && j.Fare.TotalCost > 0 {
			pence := j.Fare.TotalCost
			fare = fmt.Sprintf("£%d.%02d", pence/100, pence%100)
		}
		out = append(out, &Journey{
			Duration: j.Duration,
			Legs:     len(j.Legs),
			Fare:     fare,
		})
	}
	return out, nil
}

// GetAirQuality fetches the London air quality data.
func (c *Client) GetAirQuality(ctx context.Context) (*AirQuality, error) {
	url := BaseURL + "/AirQuality"
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var wire wireAirQuality
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("decode air quality: %w", err)
	}
	aq := &AirQuality{
		UpdatePeriod: wire.UpdatePeriod,
		UpdateFreq:   wire.UpdateFreq,
		ForecastURL:  wire.ForecastURL,
	}
	for _, f := range wire.CurrentForecast {
		aq.CurrentForecast = append(aq.CurrentForecast, AirForecast{
			Period:          f.Period,
			ForecastType:    f.ForecastType,
			ForecastBand:    f.ForecastBand,
			ForecastSummary: f.ForecastSummary,
		})
	}
	return aq, nil
}

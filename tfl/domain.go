package tfl

import (
	"context"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes tfl as a kit Domain: a driver that a multi-domain
// host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/tfl-cli/tfl"
//
// exactly as a database/sql program enables a driver with `import _
// "github.com/lib/pq"`. The init below registers it; the host then dereferences
// tfl:// URIs by routing to the operations Register installs.
func init() { kit.Register(Domain{}) }

// Domain is the TfL driver. It carries no state; the per-run client is
// built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against,
// and the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "tfl",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "tfl",
			Short:  "A command line for Transport for London.",
			Long: `A command line for Transport for London (api.tfl.gov.uk).

tfl reads public TfL data over plain HTTPS, shapes it into
clean records, and prints output that pipes into the rest of your tools. No API
key, nothing to run alongside it.`,
			Site: "tfl.gov.uk",
			Repo: "https://github.com/tamnd/tfl-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	kit.Handle(app, kit.OpMeta{
		Name:    "status",
		Group:   "read",
		List:    true,
		Summary: "Tube and other line service statuses",
		URIType: "line",
	}, getStatus)

	kit.Handle(app, kit.OpMeta{
		Name:    "disruptions",
		Group:   "read",
		List:    true,
		Summary: "Active service disruptions",
		URIType: "disruption",
	}, getDisruptions)

	kit.Handle(app, kit.OpMeta{
		Name:    "journey",
		Group:   "read",
		List:    true,
		Summary: "Plan a journey between two points",
		URIType: "journey",
		Args: []kit.Arg{
			{Name: "from", Help: "from NaptanId or postcode"},
			{Name: "to", Help: "to NaptanId or postcode"},
		},
	}, getJourney)

	kit.Handle(app, kit.OpMeta{
		Name:    "airquality",
		Group:   "read",
		Single:  true,
		Summary: "London air quality data",
		URIType: "airquality",
	}, getAirQuality)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- inputs ---

type statusInput struct {
	Mode   string  `kit:"flag" help:"mode: tube|bus|dlr|overground|elizabeth-line|all" default:"tube"`
	Client *Client `kit:"inject"`
}

type disruptionsInput struct {
	Mode   string  `kit:"flag" help:"mode e.g. tube,dlr" default:"tube"`
	Client *Client `kit:"inject"`
}

type journeyInput struct {
	From   string  `kit:"arg" help:"from NaptanId or postcode"`
	To     string  `kit:"arg" help:"to NaptanId or postcode"`
	Mode   string  `kit:"flag" help:"travel mode" default:"tube"`
	Client *Client `kit:"inject"`
}

type airqualityInput struct {
	Client *Client `kit:"inject"`
}

// --- handlers ---

func getStatus(ctx context.Context, in statusInput, emit func(*LineStatus) error) error {
	statuses, err := in.Client.GetLineStatus(ctx, in.Mode)
	if err != nil {
		return mapErr(err)
	}
	for _, s := range statuses {
		if err := emit(s); err != nil {
			return err
		}
	}
	return nil
}

func getDisruptions(ctx context.Context, in disruptionsInput, emit func(*Disruption) error) error {
	disruptions, err := in.Client.GetDisruptions(ctx, in.Mode)
	if err != nil {
		return mapErr(err)
	}
	for _, d := range disruptions {
		if err := emit(d); err != nil {
			return err
		}
	}
	return nil
}

func getJourney(ctx context.Context, in journeyInput, emit func(*Journey) error) error {
	journeys, err := in.Client.GetJourneys(ctx, in.From, in.To, in.Mode)
	if err != nil {
		return mapErr(err)
	}
	for _, j := range journeys {
		if err := emit(j); err != nil {
			return err
		}
	}
	return nil
}

func getAirQuality(ctx context.Context, in airqualityInput, emit func(*AirQuality) error) error {
	aq, err := in.Client.GetAirQuality(ctx)
	if err != nil {
		return mapErr(err)
	}
	return emit(aq)
}

// --- Resolver: the URI-native string functions, pure and network-free ---

// Classify turns any accepted input into (type, id).
// A NaPTAN ID like "940GZZLUASL" is classified as "stop";
// a line id like "jubilee" is classified as "line".
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("unrecognized tfl reference: %q", input)
	}
	// NaPTAN IDs start with 9400 or similar numeric patterns
	if looksLikeNaptan(input) {
		return "stop", input, nil
	}
	return "line", input, nil
}

// Locate is the inverse: the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "line":
		return "https://tfl.gov.uk/tube/" + id, nil
	case "stop":
		return BaseURL + "/StopPoint/" + id, nil
	default:
		return "", errs.Usage("tfl has no resource type %q", uriType)
	}
}

// looksLikeNaptan returns true if input looks like a NaPTAN stop ID
// (starts with digit or "940G").
func looksLikeNaptan(input string) bool {
	if len(input) == 0 {
		return false
	}
	// NaPTAN IDs typically start with digits (e.g. 940GZZLUASL, 1000034)
	return input[0] >= '0' && input[0] <= '9'
}

// mapErr converts a library error into the kit error kind.
func mapErr(err error) error {
	return err
}

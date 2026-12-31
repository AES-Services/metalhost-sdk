package metalhost

import (
	_ "embed"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/AES-Services/metalhost-sdk/metalhost/restclient"
)

const (
	DefaultUserAgent = "metalhost-sdk-go"
)

type Config struct {
	Endpoint   string
	APIKey     string
	HTTPClient *http.Client
	UserAgent  string
}

func (c Config) Client() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	// A card charge, an order and a disk attach can take up to 90 seconds. Who stops waiting earlier
	// does not learn whether they were done.
	return &http.Client{Timeout: 100 * time.Second}
}

func (c Config) BaseURL() string {
	return strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
}

func (c Config) RoundTripper(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &restclient.Transport{Table: RESTPaths(), Base: authTransport{
		apiKey:    strings.TrimSpace(c.APIKey),
		userAgent: c.userAgent(),
		base:      base,
	}}
}

//go:embed restclient/routes.json
var routes []byte

// RESTPaths is the REST path of every call. The generated clients name calls by their RPC, and each leaves as the REST
// request of its path: GetVirtualMachine is GET /v1/vms/{vm}.
var RESTPaths = sync.OnceValue(func() *restclient.Table {
	table, err := restclient.ReadTable(routes)
	if err != nil {
		panic(err) // the file is part of this package
	}
	return table
})

func (c Config) userAgent() string {
	if ua := strings.TrimSpace(c.UserAgent); ua != "" {
		return ua
	}
	return DefaultUserAgent
}

type authTransport struct {
	apiKey    string
	userAgent string
	base      http.RoundTripper
}

func (t authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	next := req.Clone(req.Context())
	if t.apiKey != "" {
		next.Header.Set("Authorization", "Bearer "+t.apiKey)
	}
	if t.userAgent != "" && next.Header.Get("User-Agent") == "" {
		next.Header.Set("User-Agent", t.userAgent)
	}
	return t.base.RoundTrip(next)
}

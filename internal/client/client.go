// Package client calls the TiDB Cloud API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hashicorp/go-cleanhttp"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/icholy/digest"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// Config configures a Client.
type Config struct {
	PublicKey  string
	PrivateKey string
	UserAgent  string
	// Endpoints overrides the base URLs of services.
	Endpoints map[apispec.Service]string
	// MaxRetries is the number of times that a request is repeated after a
	// transient failure.
	MaxRetries int
	// RetryWaitMin and RetryWaitMax limit the time between the attempts.
	RetryWaitMin time.Duration
	RetryWaitMax time.Duration
}

// Client is a client for all services of the TiDB Cloud API.
type Client struct {
	http      *retryablehttp.Client
	endpoints map[apispec.Service]string
	userAgent string
}

// Error is an unsuccessful response of the API.
type Error struct {
	Method     string
	URL        string
	StatusCode int
	Message    string
}

func (e *Error) Error() string {
	message := e.Message
	if message == "" {
		message = http.StatusText(e.StatusCode)
	}
	return fmt.Sprintf("%s %s: status %d: %s", e.Method, e.URL, e.StatusCode, message)
}

// IsNotFound indicates whether the API responded that an object does not exist.
func IsNotFound(err error) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

// New returns a client that authenticates with HTTP digest authentication, so
// that the private key is never sent over the network.
func New(config Config) (*Client, error) {
	endpoints := map[apispec.Service]string{}
	for _, source := range apispec.Sources() {
		doc := apispec.Get(source.Service)
		endpoint := "https://" + doc.Host + doc.BasePath
		if override := config.Endpoints[source.Service]; override != "" {
			if err := validateEndpoint(override); err != nil {
				return nil, fmt.Errorf("endpoint of %s: %w", source.Service, err)
			}
			endpoint = strings.TrimRight(override, "/")
		}
		endpoints[source.Service] = endpoint
	}

	retry := retryablehttp.NewClient()
	retry.Logger = nil
	retry.RetryMax = config.MaxRetries
	if config.RetryWaitMin > 0 {
		retry.RetryWaitMin = config.RetryWaitMin
	}
	if config.RetryWaitMax > 0 {
		retry.RetryWaitMax = config.RetryWaitMax
	}
	retry.CheckRetry = checkRetry
	retry.ErrorHandler = retryablehttp.PassthroughErrorHandler
	retry.HTTPClient = &http.Client{
		Timeout: 2 * time.Minute,
		Transport: &digest.Transport{
			Username:  config.PublicKey,
			Password:  config.PrivateKey,
			Transport: cleanhttp.DefaultPooledTransport(),
		},
		// The API does not redirect. Following a redirect could authenticate to
		// another host.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Client{http: retry, endpoints: endpoints, userAgent: config.UserAgent}, nil
}

// validateEndpoint requires TLS, because requests can contain passwords.
func validateEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return errors.New("must be an absolute URL")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("must not contain credentials, a query or a fragment")
	}
	ip := net.ParseIP(u.Hostname())
	isLoopback := u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
	if u.Scheme != "https" && (u.Scheme != "http" || !isLoopback) {
		return errors.New("must use https")
	}
	return nil
}

type methodKey struct{}

// checkRetry repeats requests that were rejected by the rate limit, and
// requests without side effects that failed for a transient reason. Other
// requests are not repeated, because that could, for example, create a second
// cluster.
func checkRetry(ctx context.Context, response *http.Response, err error) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if response != nil && response.StatusCode == http.StatusTooManyRequests {
		return true, nil
	}
	if method, _ := ctx.Value(methodKey{}).(string); method != http.MethodGet {
		return false, err
	}
	return retryablehttp.DefaultRetryPolicy(ctx, response, err)
}

// Do sends a request and returns the decoded response. Numbers in the response
// are of type json.Number. The result is nil if the response has no body.
func (c *Client) Do(ctx context.Context, service apispec.Service, method, path string, query url.Values, body any) (any, error) {
	endpoint := c.endpoints[service] + path
	target := endpoint
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	var payload any
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = encoded
	}
	ctx = context.WithValue(ctx, methodKey{}, method)
	request, err := retryablehttp.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", c.userAgent)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("%s %s: reading the response: %w", method, endpoint, err)
	}
	// Bodies are not logged, because they can contain credentials.
	tflog.Debug(ctx, "TiDB Cloud API request", map[string]any{
		"method": method, "url": target, "status": response.StatusCode,
	})

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, &Error{Method: method, URL: endpoint, StatusCode: response.StatusCode, Message: errorMessage(raw)}
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var result any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&result); err != nil {
		return nil, fmt.Errorf("%s %s: decoding the response: %w", method, endpoint, err)
	}
	return result, nil
}

// errorMessage extracts the message from the two error formats of the API.
func errorMessage(raw []byte) string {
	var body struct {
		Message   string `json:"message"`
		MsgPrefix string `json:"msgPrefix"`
		Error     any    `json:"error"`
	}
	if json.Unmarshal(raw, &body) == nil {
		if body.Message != "" {
			return body.Message
		}
		var parts []string
		if body.MsgPrefix != "" {
			parts = append(parts, body.MsgPrefix)
		}
		switch detail := body.Error.(type) {
		case nil:
		case string:
			parts = append(parts, detail)
		default:
			if encoded, err := json.Marshal(detail); err == nil && string(encoded) != "{}" {
				parts = append(parts, string(encoded))
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, ": ")
		}
	}
	const limit = 500
	text := strings.TrimSpace(string(raw))
	if len(text) > limit {
		text = text[:limit] + "..."
	}
	return text
}

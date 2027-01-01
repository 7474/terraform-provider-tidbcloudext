package client

import (
	"crypto/md5" //nolint:gosec // Digest authentication is defined with MD5.
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := New(Config{
		PublicKey: "public", PrivateKey: "private", UserAgent: "test-agent", MaxRetries: 3,
		RetryWaitMin: time.Millisecond, RetryWaitMax: time.Millisecond,
		Endpoints: map[apispec.Service]string{apispec.IAM: server.URL + "/v1beta1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func md5Hex(s string) string {
	return fmt.Sprintf("%x", md5.Sum([]byte(s))) //nolint:gosec // See above.
}

func TestDigestAuthentication(t *testing.T) {
	param := func(header, name string) string {
		match := regexp.MustCompile(`\b` + name + `="?([^",]+)`).FindStringSubmatch(header)
		if match == nil {
			return ""
		}
		return match[1]
	}
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		authorization := r.Header.Get("Authorization")
		if authorization == "" {
			w.Header().Set("WWW-Authenticate", `Digest realm="tidb.cloud", nonce="abc", qop="auth", algorithm=MD5`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		expected := md5Hex(strings.Join([]string{
			md5Hex("public:tidb.cloud:private"), "abc", param(authorization, "nc"), param(authorization, "cnonce"), "auth",
			md5Hex(r.Method + ":" + r.URL.RequestURI()),
		}, ":"))
		if param(authorization, "response") != expected {
			t.Errorf("unexpected digest in %q", authorization)
		}
		if strings.Contains(authorization, "private") {
			t.Errorf("the private key is in the header %q", authorization)
		}
		if got := r.Header.Get("User-Agent"); got != "test-agent" {
			t.Errorf("User-Agent = %q", got)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"displayName":"a"}` {
			t.Errorf("body = %s", body)
		}
		fmt.Fprint(w, `{"id": 9007199254740993}`)
	})
	result, err := client.Do(t.Context(), apispec.IAM, http.MethodPost, "/apikeys", url.Values{"a": {"b c"}}, map[string]any{"displayName": "a"})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(result); got != "map[id:9007199254740993]" {
		t.Errorf("result = %s", got)
	}
}

func TestRetries(t *testing.T) {
	tests := map[string]struct {
		method   string
		status   int
		attempts int
	}{
		"GET is repeated after a server error":      {http.MethodGet, http.StatusBadGateway, 4},
		"GET is repeated after the rate limit":      {http.MethodGet, http.StatusTooManyRequests, 4},
		"POST is repeated after the rate limit":     {http.MethodPost, http.StatusTooManyRequests, 4},
		"POST is not repeated after a server error": {http.MethodPost, http.StatusServiceUnavailable, 1},
		"GET is not repeated after a client error":  {http.MethodGet, http.StatusBadRequest, 1},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			attempts := 0
			client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				attempts++
				w.WriteHeader(test.status)
			})
			_, err := client.Do(t.Context(), apispec.IAM, test.method, "/apikeys", nil, map[string]any{})
			if err == nil {
				t.Fatal("expected an error")
			}
			if attempts != test.attempts {
				t.Errorf("attempts = %d, want %d", attempts, test.attempts)
			}
		})
	}
}

func TestErrors(t *testing.T) {
	tests := map[string]struct{ body, message string }{
		"gRPC":       {`{"code":49900001,"message":"public_key not found","details":[]}`, "public_key not found"},
		"IAM":        {`{"code":"1","error":"no such role","msgPrefix":"invalid","status":404}`, "invalid: no such role"},
		"plain text": {"no route", "no route"},
		"empty":      {"", "Not Found"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, test.body)
			})
			_, err := client.Do(t.Context(), apispec.IAM, http.MethodGet, "/apikeys", nil, nil)
			if !IsNotFound(err) {
				t.Fatalf("IsNotFound(%v) = false", err)
			}
			if !strings.HasSuffix(err.Error(), "status 404: "+test.message) {
				t.Errorf("error = %q", err)
			}
		})
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	requests := 0
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	if _, err := client.Do(t.Context(), apispec.IAM, http.MethodGet, "/apikeys", nil, nil); err == nil {
		t.Error("expected an error")
	}
	if requests != 1 {
		t.Errorf("requests = %d, want 1", requests)
	}
}

func TestEndpoints(t *testing.T) {
	for endpoint, valid := range map[string]bool{
		"https://iam.example.com/v1beta1":     true,
		"http://127.0.0.1:8080":               true,
		"http://localhost:8080":               true,
		"http://iam.example.com":              false,
		"https://user:secret@iam.example.com": false,
		"iam.example.com":                     false,
		"https://iam.example.com/?a=b":        false,
	} {
		_, err := New(Config{Endpoints: map[apispec.Service]string{apispec.IAM: endpoint}})
		if valid != (err == nil) {
			t.Errorf("endpoint %s: error = %v, want valid = %t", endpoint, err, valid)
		}
	}
}

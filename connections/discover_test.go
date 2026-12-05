package connections

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

const fixture = `{
 "name":"archive","audience":"archive-api","base_url":"https://example.org/api/archive",
 "public_url":"https://example.org/archive","openapi":"","future":123,"scopes":[
 {"id":"archive.read","description":"Read documents","default":true,"future":"ok"},
 {"id":"archive.write","description":"Edit documents","default":false}]
}`

func TestDiscover(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/api/archive/.well-known/service.json" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected discovery request: %s %s", r.Method, r.URL)
		}
		io.WriteString(w, fixture)
	}))
	defer s.Close()
	want := &Descriptor{Name: "archive", Audience: "archive-api", BaseURL: "https://example.org/api/archive", PublicURL: "https://example.org/archive", OpenAPI: "",
		Scopes: []Scope{{"archive.read", "Read documents", true}, {"archive.write", "Edit documents", false}}}
	for _, base := range []string{s.URL + "/api/archive", s.URL + "/api/archive/"} {
		got, err := Discover(context.Background(), base)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Discover = %+v, %v", got, err)
		}
	}
}

func TestRejectInvalidDescriptor(t *testing.T) {
	for name, body := range map[string]string{
		"syntax":              fixture + "{}",
		"absent/default":      strings.Replace(fixture, `,"default":false`, "", 1),
		"null/default":        strings.Replace(fixture, `"default":true`, `"default":null`, 1),
		"missing/description": strings.Replace(fixture, "Read documents", "", 1),
		"duplicate/id":        strings.Replace(fixture, "archive.write", "archive.read", 1),
		"missing/openapi":     strings.Replace(fixture, `"openapi":"",`, "", 1),
		"relative/base":       strings.Replace(fixture, "https://example.org/api/archive", "/api/archive", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if d, err := decodeDescriptor([]byte(body)); err == nil || d != nil {
				t.Fatalf("got %+v, %v", d, err)
			}
		})
	}
}

func TestDiscoverFailure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"unavailable", http.StatusServiceUnavailable, ""},
		{"redirect", http.StatusFound, ""},
		{"oversize", http.StatusOK, fixture + strings.Repeat(" ", maxDescriptorBytes)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/elsewhere" {
					t.Error("followed redirect")
				}
				w.Header().Set("Location", "/elsewhere")
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			if d, err := Discover(context.Background(), s.URL); err == nil || d != nil {
				t.Fatalf("got %+v, %v", d, err)
			}
		})
	}
	withUser := url.URL{Scheme: "https", Host: "example.org", User: url.User("fixture")}
	for _, base := range []string{"relative", withUser.String(), "https://example.org?q=private", "file:///service"} {
		if _, err := parseBase(base); err == nil {
			t.Error("accepted invalid base")
		}
	}
}

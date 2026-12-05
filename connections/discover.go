// Package connections reads the public discovery descriptor of a configured service.
package connections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Descriptor describes the service and the scopes it offers for selection.
type Descriptor struct {
	Name      string  `json:"name"`
	Audience  string  `json:"audience"`
	BaseURL   string  `json:"base_url"`
	PublicURL string  `json:"public_url"`
	Scopes    []Scope `json:"scopes"`
	OpenAPI   string  `json:"openapi"`
}

// Scope is an advertised permission. Default is the service's suggested selection.
type Scope struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Default     bool   `json:"default"`
}

const maxDescriptorBytes = 1 << 20

// Discover reads .well-known/service.json under a caller-configured HTTP(S) base.
// It performs one GET without application credentials, follows no redirects and
// returns the advertised metadata without fetching any URLs from the response.
func Discover(ctx context.Context, serviceBase string) (*Descriptor, error) {
	base, err := parseBase(serviceBase)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.JoinPath(".well-known/service.json").String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("service discovery returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDescriptorBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDescriptorBytes {
		return nil, errors.New("service descriptor exceeds 1 MiB")
	}
	return decodeDescriptor(data)
}

func parseBase(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("expected an absolute HTTP(S) service base without credentials, query or fragment")
	}
	return u, nil
}

func decodeDescriptor(data []byte) (*Descriptor, error) {
	// Pointers distinguish required fields from valid false and empty values.
	var wire struct {
		Name      string  `json:"name"`
		Audience  string  `json:"audience"`
		BaseURL   string  `json:"base_url"`
		PublicURL string  `json:"public_url"`
		OpenAPI   *string `json:"openapi"`
		Scopes    []struct {
			ID          string `json:"id"`
			Description string `json:"description"`
			Default     *bool  `json:"default"`
		} `json:"scopes"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return nil, fmt.Errorf("invalid service descriptor: %w", err)
	}
	if strings.TrimSpace(wire.Name) == "" || strings.TrimSpace(wire.Audience) == "" || wire.Scopes == nil || wire.OpenAPI == nil {
		return nil, errors.New("service descriptor requires name, audience, scopes and openapi")
	}
	if _, err := parseBase(wire.BaseURL); err != nil {
		return nil, fmt.Errorf("invalid base_url: %w", err)
	}
	if _, err := parseBase(wire.PublicURL); err != nil {
		return nil, fmt.Errorf("invalid public_url: %w", err)
	}
	scopes := make([]Scope, 0, len(wire.Scopes))
	seen := make(map[string]bool)
	for i, s := range wire.Scopes {
		if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.Description) == "" || s.Default == nil {
			return nil, fmt.Errorf("scope at index %d requires id, description and default", i)
		}
		if seen[s.ID] {
			return nil, fmt.Errorf("duplicate scope at index %d", i)
		}
		seen[s.ID] = true
		scopes = append(scopes, Scope{ID: s.ID, Description: s.Description, Default: *s.Default})
	}
	return &Descriptor{Name: wire.Name, Audience: wire.Audience, BaseURL: wire.BaseURL, PublicURL: wire.PublicURL, OpenAPI: *wire.OpenAPI, Scopes: scopes}, nil
}

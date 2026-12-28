package httpapp_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/VVivid/TrackApplyEasy/internal/store"
)

var (
	writerKey   = "tae_" + strings.Repeat("w", 43)
	readerKey   = "tae_" + strings.Repeat("r", 43)
	strangerKey = "tae_" + strings.Repeat("s", 43)
)

func digest(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (f *fixture) program(t *testing.T, method, path, body string, header http.Header) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, f.origin+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, values := range header {
		req.Header[name] = values
	}
	res, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func bearer(keys ...string) http.Header {
	h := http.Header{}
	for _, key := range keys {
		h.Add("Authorization", "Bearer "+key)
	}
	return h
}

func TestAPIKeyUsesTheOwnersData(t *testing.T) {
	f := newFixture(t, false)
	const draft = `{"idempotency_key":"program-create-01","url":"https://example.com/1","title":"Synthetic role","company":"Example","kind":"Internship","applied_at":"","rationale":"","status":"Preparing","cv_id":"","feedback":""}`
	var first, again store.Application
	for _, out := range []*store.Application{&first, &again} {
		res := f.program(t, "POST", "/api/v1/applications", draft, bearer(writerKey))
		if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(out) != nil {
			t.Fatalf("create %d", res.StatusCode)
		}
	}
	if first.ID == "" || first.ID != again.ID {
		t.Fatalf("a retry made another record: %q %q", first.ID, again.ID)
	}
	cookie, _ := f.login(t)
	res := f.request(t, "GET", "/api/v1/applications", nil, "", cookie, "")
	var page store.Page
	if json.NewDecoder(res.Body).Decode(&page) != nil || page.Total != 1 || page.Items[0].ID != first.ID {
		t.Fatalf("the owner does not see it: %+v", page)
	}
	if res = f.program(t, "GET", "/api/v1/applications", "", bearer(readerKey)); res.StatusCode != 200 {
		t.Fatalf("reader %d", res.StatusCode)
	}
	if res = f.program(t, "POST", "/api/v1/applications", draft, bearer(readerKey)); res.StatusCode != 403 {
		t.Fatalf("a reader wrote: %d", res.StatusCode)
	}
}

func TestAPIKeyBoundaries(t *testing.T) {
	f := newFixture(t, false)
	cookie, _ := f.login(t)
	withCookie := bearer("tae_" + strings.Repeat("x", 43))
	withCookie.Set("Cookie", cookie.String())
	elsewhere := bearer(writerKey)
	elsewhere.Set("Origin", "https://evil.example.test")
	for name, c := range map[string]struct {
		path   string
		header http.Header
		want   int
	}{
		"unknown key":            {"/api/v1/applications", bearer("tae_" + strings.Repeat("x", 43)), 401},
		"no fallback to session": {"/api/v1/applications", withCookie, 401},
		"the hash is no key":     {"/api/v1/applications", bearer(digest(writerKey)), 401},
		"two keys":               {"/api/v1/applications", bearer(writerKey, readerKey), 401},
		"other scheme":           {"/api/v1/applications", http.Header{"Authorization": {"Basic " + writerKey}}, 401},
		"owner not enrolled":     {"/api/v1/applications", bearer(strangerKey), 401},
		"another site":           {"/api/v1/applications", elsewhere, 403},
		"MCP":                    {"/mcp", bearer(writerKey), 401},
	} {
		t.Run(name, func(t *testing.T) {
			res := f.program(t, "GET", c.path, "", c.header)
			if res.StatusCode != c.want {
				raw, _ := io.ReadAll(res.Body)
				t.Fatalf("%d %s", res.StatusCode, raw)
			}
			if len(res.Cookies()) != 0 {
				t.Fatal("a failed key signed the browser out")
			}
		})
	}
}

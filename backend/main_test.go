package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
)

func TestGetCanonicalDocsVersion(t *testing.T) {
	cases := []struct {
		name           string
		currentRoot    string
		supportedRoots string
		in             string
		want           string
	}{
		{name: "empty", currentRoot: "v2", supportedRoots: "v2,v1.2", in: "", want: "v2"},
		{name: "latest", currentRoot: "v2", supportedRoots: "v2,v1.2", in: "latest", want: "v2"},
		{name: "pr", currentRoot: "v2", supportedRoots: "v2,v1.2", in: "pr-123", want: "pr-123"},
		{name: "v2 patch", currentRoot: "v2", supportedRoots: "v2,v1.2", in: "v2.10.3", want: "v2"},
		{name: "v1.2 patch", currentRoot: "v2", supportedRoots: "v2,v1.2", in: "v1.2.4-plus-fix1", want: "v1.2"},
		{name: "v3 patch from supported roots", currentRoot: "v2", supportedRoots: "v2,v1.2,v3", in: "v3.1.4", want: "v3"},
		{name: "v3 root from supported roots", currentRoot: "v2", supportedRoots: "v2,v1.2,v3", in: "v3", want: "v3"},
		{name: "unknown version fallback", currentRoot: "v2", supportedRoots: "v2,v1.2,v3", in: "v9.1", want: "v2"},
		{name: "prefer longest root match", currentRoot: "v1", supportedRoots: "v1,v1.2,v2", in: "v1.2.5", want: "v1.2"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(currentDocsRootEnv, tc.currentRoot)
			t.Setenv(supportedDocsRootsEnv, tc.supportedRoots)
			if got := getCanonicalDocsVersion(tc.in); got != tc.want {
				t.Fatalf("unexpected canonical version: got %q want %q", got, tc.want)
			}
		})
	}
}

func TestResolveRootVersionAlias(t *testing.T) {
	t.Setenv(currentDocsRootEnv, "v2")

	err, version := resolveRootVersionAlias("latest")
	if err != nil {
		t.Fatalf("unexpected error for latest alias: %v", err)
	}
	if version != "v2" {
		t.Fatalf("unexpected version for latest alias: got %q want %q", version, "v2")
	}

	err, _ = resolveRootVersionAlias("v2")
	if err == nil {
		t.Fatal("expected unsupported alias error for canonical version")
	}
}

func TestLatestAliasHandler(t *testing.T) {
	t.Setenv(currentDocsRootEnv, "v2")
	t.Setenv(supportedDocsRootsEnv, "v2,v1.2")
	t.Setenv(latestDocsAliasEnabledEnv, "true")

	r := newRouter()

	req, err := http.NewRequest(http.MethodGet, "/docs/latest/reference/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.RequestURI = "/docs/latest/reference/"
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("X-Accel-Redirect"); got != "/docs/v2/reference/" {
		t.Fatalf("unexpected redirect target: got %q want %q", got, "/docs/v2/reference/")
	}

	reqQuery, err := http.NewRequest(http.MethodGet, "/docs/latest/reference/?foo=bar", nil)
	if err != nil {
		t.Fatal(err)
	}
	reqQuery.RequestURI = "/docs/latest/reference/?foo=bar"
	recQuery := httptest.NewRecorder()
	r.ServeHTTP(recQuery, reqQuery)

	if recQuery.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d want %d", recQuery.Code, http.StatusOK)
	}
	if got := recQuery.Header().Get("X-Accel-Redirect"); got != "/docs/v2/reference/?foo=bar" {
		t.Fatalf("unexpected redirect target: got %q want %q", got, "/docs/v2/reference/?foo=bar")
	}
}

func TestStaticFileServer(t *testing.T) {
	r := newRouter()
	mockServer := httptest.NewServer(r)

	resp, err := http.Get(mockServer.URL + "/")
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Status should be 404, got %d", resp.StatusCode)
	}

	contentType := resp.Header.Get("Content-Type")
	expectedContentType := "text/html; charset=utf-8"

	if expectedContentType != contentType {
		t.Errorf("Wrong content type, expected %s, got %s", expectedContentType, contentType)
	}
}

func TestBackendPathIsNotReflected(t *testing.T) {
	r := newRouter()

	req := httptest.NewRequest(http.MethodGet, "/backend/%3Cscript%3Ealert(1)%3C%2Fscript%3E", nil)
	req.Header.Set("X-Test", "<img src=x onerror=alert(2)>")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("unexpected status: got %d want %d", rec.Code, http.StatusNotFound)
	}
	body := rec.Body.String()
	if strings.Contains(body, "alert(1)") || strings.Contains(body, "onerror=alert(2)") {
		t.Fatalf("request data reflected in response body: %s", body)
	}
}

func TestServeFilesHandler(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "page.html"), []byte("<html>page</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := serveFilesHandler(http.Dir(root))

	cases := []struct {
		name string
		path string
		want int
	}{
		{name: "existing file", path: "/page.html", want: http.StatusOK},
		{name: "missing file", path: "/missing.html", want: http.StatusNotFound},
		{name: "path below a regular file", path: "/page.html/foo", want: http.StatusNotFound},
		{name: "overlong path component", path: "/" + strings.Repeat("a", 300), want: http.StatusNotFound},
		{name: "directory without index", path: "/", want: http.StatusNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))

			if rec.Code != tc.want {
				t.Fatalf("unexpected status for %s: got %d want %d", tc.path, rec.Code, tc.want)
			}
		})
	}
}

func TestServeFilesHandlerAssetsCacheControl(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"assets/css/site.css", "assets/images/logo.svg", "page.html"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	modTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(root, "assets/css/site.css"), modTime, modTime); err != nil {
		t.Fatal(err)
	}

	h := serveFilesHandler(http.Dir(root))

	cases := []struct {
		name            string
		path            string
		ifModifiedSince string
		wantCode        int
		wantCache       string
	}{
		{name: "versioned css", path: "/assets/css/site.css?v=1", wantCode: http.StatusOK, wantCache: "no-cache"},
		{name: "unversioned image", path: "/assets/images/logo.svg", wantCode: http.StatusOK, wantCache: "no-cache"},
		{name: "revalidation", path: "/assets/css/site.css?v=1", ifModifiedSince: modTime.Format(http.TimeFormat), wantCode: http.StatusNotModified, wantCache: "no-cache"},
		{name: "missing asset", path: "/assets/css/missing.css", wantCode: http.StatusNotFound, wantCache: "no-cache"},
		{name: "page", path: "/page.html", wantCode: http.StatusOK, wantCache: ""},
		{name: "page via assets dot-dot", path: "/assets/../page.html", wantCode: http.StatusOK, wantCache: ""},
		{name: "assets prefix without slash", path: "/assetsx/site.css", wantCode: http.StatusNotFound, wantCache: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.ifModifiedSince != "" {
				req.Header.Set("If-Modified-Since", tc.ifModifiedSince)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			// Result() snapshots the headers at the time they were written.
			res := rec.Result()
			if res.StatusCode != tc.wantCode {
				t.Fatalf("unexpected status for %s: got %d want %d", tc.path, res.StatusCode, tc.wantCode)
			}
			if got := res.Header.Get("Cache-Control"); got != tc.wantCache {
				t.Fatalf("unexpected Cache-Control for %s: got %q want %q", tc.path, got, tc.wantCache)
			}
		})
	}
}

func TestLoggingMiddlewareLogsResponseStatus(t *testing.T) {
	var logs bytes.Buffer
	prevOut := log.StandardLogger().Out
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(prevOut) })

	cases := []struct {
		name    string
		handler http.HandlerFunc
		want    int
	}{
		{
			name:    "no body and no explicit status",
			handler: func(w http.ResponseWriter, r *http.Request) {},
			want:    http.StatusOK,
		},
		{
			name: "body without explicit status",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("ok"))
			},
			want: http.StatusOK,
		},
		{
			name: "explicit status",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte("not found"))
			},
			want: http.StatusNotFound,
		},
		{
			name: "status set after body is ignored",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("ok"))
				w.WriteHeader(http.StatusInternalServerError)
			},
			want: http.StatusOK,
		},
		{
			name: "panic",
			handler: func(w http.ResponseWriter, r *http.Request) {
				panic("boom")
			},
			want: http.StatusInternalServerError,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs.Reset()
			rec := httptest.NewRecorder()
			LoggingMiddleware(tc.handler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/page.html", nil))

			if rec.Code != tc.want {
				t.Fatalf("unexpected response status: got %d want %d", rec.Code, tc.want)
			}
			if want := fmt.Sprintf(" GET /page.html %d ", tc.want); !strings.Contains(logs.String(), want) {
				t.Fatalf("access log entry does not contain %q:\n%s", want, logs.String())
			}
		})
	}
}

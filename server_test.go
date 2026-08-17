package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blazium-games/example_crash_reporter_server/internal/discord"
	"github.com/blazium-games/example_crash_reporter_server/internal/store"
)

type fakeRunner struct {
	text string
	err  error
}

func (f fakeRunner) Run(_ context.Context, _, outPath, _ string) (string, error) {
	if f.err != nil {
		return f.err.Error(), f.err
	}
	if outPath != "" {
		_ = os.WriteFile(outPath, []byte(f.text), 0o644)
	}
	return "", nil
}

func newTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	dir := t.TempDir()
	s := &Server{
		store:  &store.Store{DataDir: dir},
		apiKey: "secret",
		runner: fakeRunner{text: "Crash reason: TEST\nCrash address: 0x1\nThread 0 (crashed)\n"},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/v1/reports", s.handleReports)
	mux.HandleFunc("/v1/reports/", s.handleReportByID)
	return s, httptest.NewServer(withCORS(mux))
}

func TestHealth(t *testing.T) {
	_, ts := newTestServer(t)
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestRejectsMissingKeyAndNonDump(t *testing.T) {
	_, ts := newTestServer(t)
	defer ts.Close()
	resp, err := http.Post(ts.URL+"/v1/reports", "text/plain", bytes.NewReader(nil))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
}

func postDump(t *testing.T, ts *httptest.Server, name, meta string) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("dump", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("MDMPTEST")); err != nil {
		t.Fatal(err)
	}
	if meta != "" {
		if err := w.WriteField("metadata", meta); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/v1/reports", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-API-Key", "secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestAcceptAndList(t *testing.T) {
	s, ts := newTestServer(t)
	defer ts.Close()

	resp := postDump(t, ts, "sample.dmp", `{"id":"sample","app_id":"mygame"}`)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status %d body %s", resp.StatusCode, body)
	}

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/v1/reports", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", "secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list []store.ReportMeta
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "sample" || list[0].AppID != "mygame" {
		t.Fatalf("unexpected list: %+v", list)
	}

	stack, err := os.ReadFile(filepath.Join(s.store.Dir("sample"), "stackwalk.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stack), "Crash reason: TEST") {
		t.Fatalf("stackwalk missing: %s", stack)
	}

	req, err = http.NewRequest(http.MethodGet, ts.URL+"/v1/reports/sample/stack", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", "secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("stack status %d", resp.StatusCode)
	}
}

func TestRejectsNonDumpExtension(t *testing.T) {
	_, ts := newTestServer(t)
	defer ts.Close()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("dump", "sample.txt")
	_, _ = fw.Write([]byte("nope"))
	_ = w.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/reports", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-API-Key", "secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", resp.StatusCode)
	}
}

func TestStorePath(t *testing.T) {
	s, ts := newTestServer(t)
	defer ts.Close()
	if _, err := os.Stat(s.store.DataDir); err != nil {
		t.Fatal(err)
	}
}

func TestDiscordWebhookAndIngestSurvives500(t *testing.T) {
	var mu sync.Mutex
	var gotTitle string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		payloadJSON := raw
		if strings.Contains(r.Header.Get("Content-Type"), "multipart/") {
			r.Body = io.NopCloser(bytes.NewReader(raw))
			if err := r.ParseMultipartForm(8 << 20); err == nil {
				payloadJSON = []byte(r.FormValue("payload_json"))
			}
		}
		var payload map[string]any
		_ = json.Unmarshal(payloadJSON, &payload)
		if embeds, ok := payload["embeds"].([]any); ok && len(embeds) > 0 {
			if em, ok := embeds[0].(map[string]any); ok {
				mu.Lock()
				gotTitle, _ = em["title"].(string)
				mu.Unlock()
			}
		}
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer hook.Close()

	dir := t.TempDir()
	s := &Server{
		store:  &store.Store{DataDir: dir},
		apiKey: "secret",
		runner: fakeRunner{text: "Crash reason: TEST\nThread 0 (crashed)\n 0  foo\n"},
		discord: discord.New(discord.Config{
			WebhookURL: hook.URL,
			HTTPClient: hook.Client(),
		}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/v1/reports", s.handleReports)
	mux.HandleFunc("/v1/reports/", s.handleReportByID)
	ts := httptest.NewServer(withCORS(mux))
	defer ts.Close()

	resp := postDump(t, ts, "boom.dmp", `{"id":"boom","app_id":"mygame","app_name":"My Game","app_version":"1.0"}`)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create should succeed, got %d %s", resp.StatusCode, body)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		title := gotTitle
		mu.Unlock()
		if title != "" {
			if !strings.Contains(title, "My Game") {
				t.Fatalf("title %q", title)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("discord webhook was not called")
}

func TestReanalyze(t *testing.T) {
	s, ts := newTestServer(t)
	defer ts.Close()
	resp := postDump(t, ts, "sample.dmp", `{"id":"sample","app_id":"mygame"}`)
	resp.Body.Close()
	s.runner = fakeRunner{text: "Crash reason: AGAIN\nCrash address: 0x2\n"}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/reports/sample/analyze", nil)
	req.Header.Set("X-API-Key", "secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("analyze status %d", resp.StatusCode)
	}
	stack, _ := os.ReadFile(filepath.Join(s.store.Dir("sample"), "stackwalk.txt"))
	if !strings.Contains(string(stack), "AGAIN") {
		t.Fatalf("expected reanalyze text, got %s", stack)
	}
}

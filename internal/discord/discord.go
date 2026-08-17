package discord

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	embedColor     = 0xE74C3C
	maxDesc        = 1500
	maxFieldValue  = 1024
	maxFieldName   = 256
	maxTitle       = 256
	maxAttachFiles = 10
)

type Config struct {
	WebhookURL    string
	Username      string
	AttachDump    bool
	MaxAttachMB   int
	HTTPClient    *http.Client
}

type Status string

const (
	StatusSkipped Status = "skipped"
	StatusPosted  Status = "posted"
	StatusFailed  Status = "failed"
)

type Client struct {
	cfg Config
}

func New(cfg Config) *Client {
	if cfg.Username == "" {
		cfg.Username = "Blazium Crash Reporter"
	}
	if cfg.MaxAttachMB <= 0 {
		cfg.MaxAttachMB = 8
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{cfg: cfg}
}

func (c *Client) Enabled() bool {
	return c != nil && strings.TrimSpace(c.cfg.WebhookURL) != ""
}

type Report struct {
	ID            string
	AppID         string
	AppName       string
	AppVersion    string
	OS            string
	Arch          string
	EngineVersion string
	BuildChannel  string
	ContactURL    string
	CrashReason   string
	CrashAddress  string
	ErrorText     string
	Stackwalk     string
	StackPath     string
	LogPath       string
	DumpPath      string
}

func metaString(meta map[string]any, key string) string {
	v, _ := meta[key].(string)
	return v
}

func ReportFromMeta(id string, meta map[string]any, stackwalk, stackPath, logPath, dumpPath string) Report {
	appName := metaString(meta, "app_name")
	if appName == "" {
		appName = metaString(meta, "app_id")
	}
	if appName == "" {
		appName = "unknown"
	}
	return Report{
		ID:            id,
		AppID:         metaString(meta, "app_id"),
		AppName:       appName,
		AppVersion:    metaString(meta, "app_version"),
		OS:            metaString(meta, "os"),
		Arch:          metaString(meta, "arch"),
		EngineVersion: metaString(meta, "engine_version"),
		BuildChannel:  metaString(meta, "build_channel"),
		ContactURL:    metaString(meta, "contact_url"),
		Stackwalk:     stackwalk,
		StackPath:     stackPath,
		LogPath:       logPath,
		DumpPath:      dumpPath,
	}
}

func (c *Client) Post(rep Report) error {
	if !c.Enabled() {
		return nil
	}
	payload := c.buildPayload(rep)
	files := c.collectFiles(rep)
	if len(files) == 0 {
		return c.postJSON(payload)
	}
	return c.postMultipart(payload, files)
}

func (c *Client) buildPayload(rep Report) map[string]any {
	title := "Crash: " + rep.AppName
	if rep.AppVersion != "" {
		title += " " + rep.AppVersion
	}
	title = Truncate(title, maxTitle)
	desc := crashingThreadExcerpt(rep.Stackwalk)
	if desc != "" {
		desc = "```\n" + Truncate(desc, maxDesc) + "\n```"
	}
	fields := []map[string]any{}
	add := func(name, value string, inline bool) {
		if value == "" {
			return
		}
		fields = append(fields, map[string]any{
			"name":   Truncate(name, maxFieldName),
			"value":  Truncate(value, maxFieldValue),
			"inline": inline,
		})
	}
	add("crash_reason", rep.CrashReason, true)
	add("crash_address", rep.CrashAddress, true)
	add("id", rep.ID, true)
	add("app_id", rep.AppID, true)
	osArch := strings.TrimSpace(rep.OS + " " + rep.Arch)
	add("os/arch", osArch, true)
	add("engine_version", rep.EngineVersion, true)
	add("build_channel", rep.BuildChannel, true)
	add("contact_url", rep.ContactURL, true)
	if errText := strings.TrimSpace(rep.ErrorText); errText != "" {
		add("errors", "```\n"+Truncate(errText, maxFieldValue-8)+"\n```", false)
	}

	return map[string]any{
		"username":         Truncate(c.cfg.Username, 80),
		"allowed_mentions": map[string]any{"parse": []string{}},
		"embeds": []map[string]any{{
			"title":       title,
			"description": desc,
			"color":       embedColor,
			"fields":      fields,
		}},
	}
}

func ExtractErrorText(log string) string {
	if log == "" {
		return ""
	}
	var out []string
	for _, line := range strings.Split(log, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if strings.Contains(t, "SCRIPT ERROR") ||
			strings.Contains(t, "USER ERROR") ||
			strings.Contains(t, "COMPILER ERROR") ||
			strings.Contains(t, "Parse Error") ||
			strings.HasPrefix(t, "ERROR:") {
			out = append(out, t)
		}
	}
	return strings.Join(out, "\n")
}

func crashingThreadExcerpt(stack string) string {
	if stack == "" {
		return ""
	}
	lines := strings.Split(stack, "\n")
	start := 0
	for i, line := range lines {
		if strings.Contains(line, "crashed") {
			start = i
			break
		}
	}
	var b strings.Builder
	for _, line := range lines[start:] {
		b.WriteString(line)
		b.WriteByte('\n')
		if b.Len() > maxDesc {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

type attachFile struct {
	field    string
	filename string
	path     string
}

func (c *Client) collectFiles(rep Report) []attachFile {
	maxBytes := int64(c.cfg.MaxAttachMB) << 20
	out := make([]attachFile, 0, 3)
	add := func(field, path string) {
		if path == "" || len(out) >= maxAttachFiles {
			return
		}
		st, err := os.Stat(path)
		if err != nil || st.Size() > maxBytes {
			return
		}
		out = append(out, attachFile{field: field, filename: filepath.Base(path), path: path})
	}
	add("files[0]", rep.StackPath)
	add("files[1]", rep.LogPath)
	if c.cfg.AttachDump {
		add("files[2]", rep.DumpPath)
	}
	return out
}

func (c *Client) postJSON(payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, c.cfg.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

func (c *Client) postMultipart(payload map[string]any, files []attachFile) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := w.WriteField("payload_json", string(raw)); err != nil {
		return err
	}
	for _, f := range files {
		part, err := w.CreateFormFile(f.field, f.filename)
		if err != nil {
			return err
		}
		in, err := os.Open(f.path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(part, in)
		_ = in.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, c.cfg.WebhookURL, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	return c.do(req)
}

func (c *Client) do(req *http.Request) error {
	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		slurp, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("discord webhook status %d: %s", resp.StatusCode, strings.TrimSpace(string(slurp)))
	}
	return nil
}

func RedactWebhook(url string) string {
	if url == "" {
		return ""
	}
	if i := strings.LastIndex(url, "/"); i >= 0 && i+6 < len(url) {
		return url[:i+1] + "…"
	}
	return "…"
}

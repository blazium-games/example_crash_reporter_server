package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/blazium-games/example_crash_reporter_server/internal/discord"
	"github.com/blazium-games/example_crash_reporter_server/internal/stackwalk"
	"github.com/blazium-games/example_crash_reporter_server/internal/store"
)

const maxBodyBytes = 64 << 20

type Server struct {
	store      *store.Store
	apiKey     string
	symbolsDir string
	runner     stackwalk.Runner
	discord    *discord.Client
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "listen address")
	dataDir := flag.String("data", "crash_store", "directory for stored reports")
	apiKey := flag.String("api-key", "", "optional X-API-Key")
	stackwalkBin := flag.String("stackwalk-bin", "", "path to minidump_reader (env CRASH_STACKWALK_BIN)")
	symbols := flag.String("symbols", "", "Breakpad symbol tree (env CRASH_SYMBOLS_DIR)")
	webhook := flag.String("discord-webhook", "", "Discord webhook URL (env DISCORD_WEBHOOK_URL)")
	discordUser := flag.String("discord-username", "Blazium Crash Reporter", "Discord webhook username")
	attachDump := flag.Bool("discord-attach-dump", false, "attach dump.dmp to Discord when under size cap")
	maxAttach := flag.Int("discord-max-attach-mb", 8, "max Discord attachment size in MiB")
	flag.Parse()

	if err := os.MkdirAll(*dataDir, 0o755); err != nil {
		log.Fatal(err)
	}

	bin := firstNonEmpty(*stackwalkBin, os.Getenv("CRASH_STACKWALK_BIN"), stackwalk.DefaultBin())
	symDir := firstNonEmpty(*symbols, os.Getenv("CRASH_SYMBOLS_DIR"), stackwalk.DefaultSymbolsDir())
	hook := firstNonEmpty(*webhook, os.Getenv("DISCORD_WEBHOOK_URL"))
	if *apiKey == "" {
		*apiKey = os.Getenv("CRASH_API_KEY")
	}

	s := &Server{
		store:      &store.Store{DataDir: *dataDir},
		apiKey:     *apiKey,
		symbolsDir: symDir,
		runner:     stackwalk.ExecRunner{Bin: bin, Timeout: 30 * time.Second},
		discord: discord.New(discord.Config{
			WebhookURL:  hook,
			Username:    *discordUser,
			AttachDump:  *attachDump,
			MaxAttachMB: *maxAttach,
		}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/v1/reports", s.handleReports)
	mux.HandleFunc("/v1/reports/", s.handleReportByID)
	log.Printf("crash reporter server listening on http://%s stackwalk=%s symbols=%s discord=%s",
		*addr, bin, symDir, discord.RedactWebhook(hook))
	log.Fatal(http.ListenAndServe(*addr, withCORS(mux)))
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) bool {
	if s.apiKey == "" {
		return true
	}
	if r.Header.Get("X-API-Key") != s.apiKey {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *Server) handleReports(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	switch r.Method {
	case http.MethodPost:
		s.createReport(w, r)
	case http.MethodGet:
		s.listReports(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) createReport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := r.ParseMultipartForm(maxBodyBytes); err != nil {
		http.Error(w, "invalid multipart body", http.StatusBadRequest)
		return
	}
	dump, dumpHeader, err := r.FormFile("dump")
	if err != nil {
		http.Error(w, "missing dump part", http.StatusBadRequest)
		return
	}
	defer dump.Close()
	filename := dumpHeader.Filename
	if !strings.HasSuffix(strings.ToLower(filename), ".dmp") {
		http.Error(w, "dump must be a .dmp file", http.StatusBadRequest)
		return
	}

	metaBytes := []byte(r.FormValue("metadata"))
	if len(metaBytes) == 0 {
		if mf, _, merr := r.FormFile("metadata"); merr == nil {
			defer mf.Close()
			metaBytes, _ = io.ReadAll(mf)
		}
	}
	var meta map[string]any
	if len(metaBytes) > 0 {
		_ = json.Unmarshal(metaBytes, &meta)
	}
	if meta == nil {
		meta = map[string]any{}
	}
	id, _ := meta["id"].(string)
	if id == "" {
		id = strings.TrimSuffix(filename, filepath.Ext(filename))
	}
	if id == "" {
		id = fmt.Sprintf("%d", time.Now().UnixNano())
	}
	if _, ok := meta["timestamp"]; !ok {
		meta["timestamp"] = time.Now().UTC().Format(time.RFC3339)
	}
	meta["id"] = id

	s.store.Lock()
	defer s.store.Unlock()
	dir := s.store.Dir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		http.Error(w, "store failed", http.StatusInternalServerError)
		return
	}
	if err := writeFileFromReader(filepath.Join(dir, "dump.dmp"), dump); err != nil {
		http.Error(w, "store dump failed", http.StatusInternalServerError)
		return
	}
	if err := s.store.WriteMetadata(id, meta); err != nil {
		http.Error(w, "store metadata failed", http.StatusInternalServerError)
		return
	}
	if lf, _, lerr := r.FormFile("log"); lerr == nil {
		defer lf.Close()
		_ = writeFileFromReader(filepath.Join(dir, "log.txt"), lf)
	}

	s.analyzeAndNotify(id, false)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"id": id})
}

func (s *Server) listReports(w http.ResponseWriter, r *http.Request) {
	s.store.Lock()
	defer s.store.Unlock()
	out, err := s.store.List()
	if err != nil {
		http.Error(w, "list failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (s *Server) handleReportByID(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/v1/reports/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	id := store.Sanitize(parts[0])
	if id == "" {
		http.NotFound(w, r)
		return
	}
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	if r.Method == http.MethodPost && action == "analyze" {
		s.store.Lock()
		defer s.store.Unlock()
		if !store.Exists(filepath.Join(s.store.Dir(id), "dump.dmp")) {
			http.NotFound(w, r)
			return
		}
		s.analyzeAndNotify(id, true)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "ok": true})
		return
	}

	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	dir := s.store.Dir(id)
	switch action {
	case "dump":
		http.ServeFile(w, r, filepath.Join(dir, "dump.dmp"))
		return
	case "log":
		http.ServeFile(w, r, filepath.Join(dir, "log.txt"))
		return
	case "stack":
		p := filepath.Join(dir, "stackwalk.txt")
		if !store.Exists(p) {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, p)
		return
	case "":
	default:
		http.NotFound(w, r)
		return
	}

	meta, err := s.store.ReadMetadata(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	meta["dump_url"] = "/v1/reports/" + id + "/dump"
	if store.Exists(filepath.Join(dir, "log.txt")) {
		meta["log_url"] = "/v1/reports/" + id + "/log"
	}
	if store.Exists(filepath.Join(dir, "stackwalk.txt")) {
		meta["stack_url"] = "/v1/reports/" + id + "/stack"
	}
	if analysis, aerr := stackwalk.ReadAnalysis(filepath.Join(dir, "analysis.json")); aerr == nil {
		meta["analysis"] = analysis
	}
	if raw, rerr := os.ReadFile(filepath.Join(dir, "discord.json")); rerr == nil {
		var d any
		if json.Unmarshal(raw, &d) == nil {
			meta["discord"] = d
		}
	} else {
		meta["discord"] = string(discord.StatusSkipped)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(meta)
}

func (s *Server) analyzeAndNotify(id string, notifyNow bool) {
	dir := s.store.Dir(id)
	dumpPath := filepath.Join(dir, "dump.dmp")
	stackPath := filepath.Join(dir, "stackwalk.txt")
	analysisPath := filepath.Join(dir, "analysis.json")
	res := stackwalk.Analyze(context.Background(), s.runner, dumpPath, stackPath, analysisPath, s.symbolsDir)
	if res.Error != "" {
		log.Printf("stackwalk %s: %s", id, res.Error)
	}
	go s.postDiscord(id, notifyNow)
}

func (s *Server) postDiscord(id string, force bool) {
	if s.discord == nil || !s.discord.Enabled() {
		_ = s.writeDiscordStatus(id, discord.StatusSkipped, "")
		return
	}
	meta, err := s.store.ReadMetadata(id)
	if err != nil {
		_ = s.writeDiscordStatus(id, discord.StatusFailed, err.Error())
		return
	}
	dir := s.store.Dir(id)
	stackPath := filepath.Join(dir, "stackwalk.txt")
	stackText, _ := os.ReadFile(stackPath)
	logPath := filepath.Join(dir, "log.txt")
	if !store.Exists(logPath) {
		logPath = ""
	}
	if !store.Exists(stackPath) {
		stackPath = ""
	}
	rep := discord.ReportFromMeta(id, meta, string(stackText), stackPath, logPath, filepath.Join(dir, "dump.dmp"))
	if analysis, aerr := stackwalk.ReadAnalysis(filepath.Join(dir, "analysis.json")); aerr == nil {
		rep.CrashReason = analysis.CrashReason
		rep.CrashAddress = analysis.CrashAddress
	}
	if logPath != "" {
		if raw, rerr := os.ReadFile(logPath); rerr == nil {
			rep.ErrorText = discord.ExtractErrorText(string(raw))
		}
	}
	if err := s.discord.Post(rep); err != nil {
		log.Printf("discord %s: webhook failed", id)
		_ = s.writeDiscordStatus(id, discord.StatusFailed, err.Error())
		return
	}
	_ = force
	_ = s.writeDiscordStatus(id, discord.StatusPosted, "")
}

func (s *Server) writeDiscordStatus(id string, status discord.Status, errMsg string) error {
	payload := map[string]any{"status": status}
	if errMsg != "" {
		payload["error"] = errMsg
	}
	return s.store.WriteJSON(filepath.Join(s.store.Dir(id), "discord.json"), payload)
}

func writeFileFromReader(path string, r io.Reader) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, r)
	return err
}

package stackwalk

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Result struct {
	OK           bool   `json:"ok"`
	Error        string `json:"error,omitempty"`
	CrashReason  string `json:"crash_reason,omitempty"`
	CrashAddress string `json:"crash_address,omitempty"`
	ThreadHint   string `json:"requesting_thread,omitempty"`
}

type Runner interface {
	Run(ctx context.Context, dumpPath, outPath, symbolsDir string) (string, error)
}

type ExecRunner struct {
	Bin     string
	Timeout time.Duration
}

func (r ExecRunner) Run(ctx context.Context, dumpPath, outPath, symbolsDir string) (string, error) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{}
	if symbolsDir != "" {
		args = append(args, "--symbols", symbolsDir)
	}
	if outPath != "" {
		args = append(args, "--out", outPath)
	}
	args = append(args, dumpPath)
	cmd := exec.CommandContext(ctx, r.Bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return msg, err
	}
	return strings.TrimSpace(stderr.String()), nil
}

func DefaultBin() string {
	if env := strings.TrimSpace(os.Getenv("CRASH_STACKWALK_BIN")); env != "" {
		return env
	}
	candidates := []string{
		"minidump_reader",
		"minidump_reader.exe",
		filepath.Join("build", "Release", "minidump_reader.exe"),
		filepath.Join("build", "minidump_reader"),
		filepath.Join(".", "minidump_reader"),
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append([]string{
			filepath.Join(dir, "minidump_reader"),
			filepath.Join(dir, "minidump_reader.exe"),
			filepath.Join(dir, "build", "Release", "minidump_reader.exe"),
			filepath.Join(dir, "build", "minidump_reader"),
		}, candidates...)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "build", "Release", "minidump_reader.exe"),
			filepath.Join(wd, "build", "minidump_reader"),
			filepath.Join(wd, "minidump_reader"),
		)
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("minidump_reader"); err == nil {
		return p
	}
	if p, err := exec.LookPath("minidump_reader.exe"); err == nil {
		return p
	}
	return "minidump_reader"
}

func DefaultSymbolsDir() string {
	if env := strings.TrimSpace(os.Getenv("CRASH_SYMBOLS_DIR")); env != "" {
		return env
	}
	candidates := []string{"testdata/symbols"}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "testdata", "symbols"))
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "testdata", "symbols"))
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return ""
}

func ParseAnalysis(stackwalkText string) Result {
	res := Result{OK: true}
	for _, line := range strings.Split(stackwalkText, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Crash reason:") {
			res.CrashReason = strings.TrimSpace(strings.TrimPrefix(line, "Crash reason:"))
		}
		if strings.HasPrefix(line, "Crash address:") {
			res.CrashAddress = strings.TrimSpace(strings.TrimPrefix(line, "Crash address:"))
		}
		if strings.Contains(line, "crashed") && res.ThreadHint == "" {
			res.ThreadHint = line
		}
	}
	return res
}

func WriteAnalysis(path string, res Result) error {
	raw, err := json.MarshalIndent(res, "", "\t")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func ReadAnalysis(path string) (Result, error) {
	var res Result
	raw, err := os.ReadFile(path)
	if err != nil {
		return res, err
	}
	err = json.Unmarshal(raw, &res)
	return res, err
}

func Analyze(ctx context.Context, runner Runner, dumpPath, outPath, analysisPath, symbolsDir string) Result {
	res := Result{}
	if runner == nil {
		res.Error = "stackwalk runner not configured"
		_ = WriteAnalysis(analysisPath, res)
		return res
	}
	stderr, err := runner.Run(ctx, dumpPath, outPath, symbolsDir)
	if err != nil {
		res.Error = err.Error()
		if stderr != "" {
			res.Error = stderr
		}
		_ = WriteAnalysis(analysisPath, res)
		return res
	}
	text, _ := os.ReadFile(outPath)
	res = ParseAnalysis(string(text))
	_ = WriteAnalysis(analysisPath, res)
	return res
}

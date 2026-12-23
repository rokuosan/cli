package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestIsTerminal(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	if IsTerminal(&buf) {
		t.Fatalf("expected IsTerminal(*bytes.Buffer) to be false")
	}
	if IsTerminal(nil) {
		t.Fatalf("expected IsTerminal(nil) to be false")
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer func() {
		_ = r.Close()
		_ = w.Close()
	}()
	if IsTerminal(w) {
		t.Fatalf("expected IsTerminal(pipe) to be false")
	}
}

func TestNewWithOptionsHandlerSelection(t *testing.T) {
	t.Parallel()

	t.Run("non-TTY auto-detects JSON", func(t *testing.T) {
		var buf bytes.Buffer
		log := NewWithOptions(Options{Writer: &buf})
		log.Info("hello", "key", "value")

		var parsed map[string]any
		if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
			t.Fatalf("expected valid JSON log output, got %q: %v", buf.String(), err)
		}
		if parsed["msg"] != "hello" || parsed["key"] != "value" || parsed["level"] != "INFO" {
			t.Fatalf("unexpected JSON log fields: %+v", parsed)
		}
	})

	t.Run("explicit JSON=false selects TextHandler", func(t *testing.T) {
		var buf bytes.Buffer
		useJSON := false
		log := NewWithOptions(Options{Writer: &buf, JSON: &useJSON})
		log.Info("hello", "key", "value")

		out := buf.String()
		if strings.HasPrefix(strings.TrimSpace(out), "{") {
			t.Fatalf("expected text log output, got JSON: %q", out)
		}
		if !strings.Contains(out, "level=INFO") || !strings.Contains(out, "msg=hello") || !strings.Contains(out, "key=value") {
			t.Fatalf("unexpected text log output: %q", out)
		}
	})

	t.Run("explicit JSON=true selects JSONHandler", func(t *testing.T) {
		var buf bytes.Buffer
		useJSON := true
		log := NewWithOptions(Options{Writer: &buf, JSON: &useJSON})
		log.Info("hello")

		var parsed map[string]any
		if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
			t.Fatalf("expected valid JSON log output, got %q: %v", buf.String(), err)
		}
		if parsed["msg"] != "hello" {
			t.Fatalf("unexpected JSON log fields: %+v", parsed)
		}
	})
}

func TestNewWithOptionsVerbose(t *testing.T) {
	t.Parallel()

	t.Run("Verbose=false hides debug logs", func(t *testing.T) {
		var buf bytes.Buffer
		useJSON := false
		log := NewWithOptions(Options{Writer: &buf, Verbose: false, JSON: &useJSON})
		log.Debug("hidden debug")
		log.Info("visible info")

		out := buf.String()
		if strings.Contains(out, "hidden debug") {
			t.Fatalf("did not expect debug log when Verbose=false, got %q", out)
		}
		if !strings.Contains(out, "visible info") {
			t.Fatalf("expected info log, got %q", out)
		}
	})

	t.Run("Verbose=true shows debug logs", func(t *testing.T) {
		var buf bytes.Buffer
		useJSON := false
		log := NewWithOptions(Options{Writer: &buf, Verbose: true, JSON: &useJSON})
		log.Debug("visible debug")

		out := buf.String()
		if !strings.Contains(out, "visible debug") || !strings.Contains(out, "level=DEBUG") {
			t.Fatalf("expected debug log when Verbose=true, got %q", out)
		}
	})
}

func TestContextRoundTrip(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	log := NewWithOptions(Options{Writer: &buf, Verbose: true})
	ctx := SetContext(context.Background(), log)
	got := FromContext(ctx)
	if got != log {
		t.Fatalf("expected FromContext to return the stored logger")
	}
}

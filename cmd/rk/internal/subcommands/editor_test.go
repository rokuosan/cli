package subcommands

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/rokuosan/rokuosan/pkg/task"
)

func TestResolveEditorCommand(t *testing.T) {
	tests := []struct {
		name     string
		rkEditor string
		visual   string
		editor   string
		wantBin  string
		wantArgs []string
		wantErr  bool
	}{
		{
			name:     "fallback to vi",
			wantBin:  "vi",
			wantArgs: nil,
		},
		{
			name:     "uses EDITOR",
			editor:   "nano",
			wantBin:  "nano",
			wantArgs: nil,
		},
		{
			name:     "VISUAL overrides EDITOR",
			visual:   "code --wait",
			editor:   "nano",
			wantBin:  "code",
			wantArgs: []string{"--wait"},
		},
		{
			name:     "RK_EDITOR overrides VISUAL and EDITOR",
			rkEditor: "vim -u NONE -N",
			visual:   "code --wait",
			editor:   "nano",
			wantBin:  "vim",
			wantArgs: []string{"-u", "NONE", "-N"},
		},
		{
			name:     "quoted path with spaces",
			rkEditor: `"/Applications/My Editor/bin/ed" --wait`,
			wantBin:  "/Applications/My Editor/bin/ed",
			wantArgs: []string{"--wait"},
		},
		{
			name:     "unclosed quote returns error",
			rkEditor: `"vim --wait`,
			wantErr:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RK_EDITOR", tc.rkEditor)
			t.Setenv("VISUAL", tc.visual)
			t.Setenv("EDITOR", tc.editor)

			bin, args, err := resolveEditorCommand()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if bin != tc.wantBin {
				t.Fatalf("bin = %q, want %q", bin, tc.wantBin)
			}
			if len(args) == 0 && len(tc.wantArgs) == 0 {
				return
			}
			if !reflect.DeepEqual(args, tc.wantArgs) {
				t.Fatalf("args = %v, want %v", args, tc.wantArgs)
			}
		})
	}
}

func TestFormatEditorTemplate(t *testing.T) {
	empty := formatEditorTemplate("", "", task.ScopeProject)
	if !strings.HasPrefix(empty, "\n\n"+editorCutLine+"\n") {
		t.Fatalf("expected empty template to start with \\n\\n<cutLine>, got:\n%q", empty)
	}
	if !strings.Contains(empty, "# Scope: project\n") {
		t.Fatalf("expected scope line in template, got:\n%s", empty)
	}

	populated := formatEditorTemplate("Fix bug", "Line 1\nLine 2\n", task.ScopeUser)
	if !strings.HasPrefix(populated, "Fix bug\n\nLine 1\nLine 2\n\n"+editorCutLine+"\n") {
		t.Fatalf("unexpected populated template:\n%q", populated)
	}
	if !strings.Contains(populated, "# Scope: user\n") {
		t.Fatalf("expected user scope line in template, got:\n%s", populated)
	}
}

func TestParseEditorContent(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		wantTitle string
		wantBody  string
		wantErr   bool
	}{
		{
			name:    "empty template aborts",
			raw:     formatEditorTemplate("", "", task.ScopeProject),
			wantErr: true,
		},
		{
			name:    "whitespace only aborts",
			raw:     "   \n\t\n",
			wantErr: true,
		},
		{
			name:    "comment only without cut line aborts",
			raw:     "# just a comment\n",
			wantErr: true,
		},
		{
			name:      "title only",
			raw:       "Implement auth\n\n" + editorCutLine + "\n# ignored\n",
			wantTitle: "Implement auth",
			wantBody:  "",
		},
		{
			name: "title and markdown body with headings and blank lines",
			raw: "\r\n  Implement auth  \r\n\r\n" +
				"## Context\r\n\r\n" +
				"First paragraph.\r\n\r\n" +
				"Second paragraph.\r\n\r\n" +
				editorCutLine + "\r\n" +
				"# Please enter...\r\n",
			wantTitle: "Implement auth",
			wantBody:  "## Context\n\nFirst paragraph.\n\nSecond paragraph.",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			title, body, err := parseEditorContent(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (title=%q, body=%q)", title, body)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if title != tc.wantTitle {
				t.Fatalf("title = %q, want %q", title, tc.wantTitle)
			}
			if body != tc.wantBody {
				t.Fatalf("body = %q, want %q", body, tc.wantBody)
			}
		})
	}
}

func TestOpenEditorSubprocess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script test")
	}

	scriptPath := filepath.Join(t.TempDir(), "fake-editor.sh")
	script := `#!/bin/sh
set -eu
file="$1"
printf 'Edited Title\n\n## Notes\nFrom subprocess\n' > "$file"
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake editor: %v", err)
	}
	t.Setenv("RK_EDITOR", scriptPath)

	var stdout, stderr bytes.Buffer
	got, err := openEditor(context.Background(), strings.NewReader(""), &stdout, &stderr, "Initial\n\n")
	if err != nil {
		t.Fatalf("openEditor failed: %v", err)
	}
	title, body, err := parseEditorContent(got)
	if err != nil {
		t.Fatalf("parseEditorContent failed: %v", err)
	}
	if title != "Edited Title" {
		t.Fatalf("title = %q, want %q", title, "Edited Title")
	}
	if body != "## Notes\nFrom subprocess" {
		t.Fatalf("body = %q, want %q", body, "## Notes\nFrom subprocess")
	}
}

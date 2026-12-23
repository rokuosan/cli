package gitw

import "testing"

func TestParseGitHubRemote(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		url       string
		host      string
		wantOK    bool
		wantOwner string
		wantRepo  string
	}{
		{
			name:      "ssh scp",
			url:       "git@github.com:rokuosan/rokuosan.git",
			wantOK:    true,
			wantOwner: "rokuosan",
			wantRepo:  "rokuosan",
		},
		{
			name:      "ssh scp without .git",
			url:       "git@github.com:rokuosan/rokuosan",
			wantOK:    true,
			wantOwner: "rokuosan",
			wantRepo:  "rokuosan",
		},
		{
			name:      "https with .git",
			url:       "https://github.com/rokuosan/rokuosan.git",
			wantOK:    true,
			wantOwner: "rokuosan",
			wantRepo:  "rokuosan",
		},
		{
			name:      "https with user",
			url:       "https://x-access-token@github.com/rokuosan/rokuosan.git",
			wantOK:    true,
			wantOwner: "rokuosan",
			wantRepo:  "rokuosan",
		},
		{
			name:      "ssh scheme",
			url:       "ssh://git@github.com/rokuosan/rokuosan.git",
			wantOK:    true,
			wantOwner: "rokuosan",
			wantRepo:  "rokuosan",
		},
		{
			name:      "custom enterprise host",
			url:       "git@github.example.com:org/app.git",
			host:      "github.example.com",
			wantOK:    true,
			wantOwner: "org",
			wantRepo:  "app",
		},
		{
			name:   "mismatched host",
			url:    "git@gitlab.com:rokuosan/rokuosan.git",
			wantOK: false,
		},
		{
			name:   "extra path segment",
			url:    "https://github.com/rokuosan/rokuosan/issues",
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ParseGitHubRemote(tc.url, tc.host)
			if ok != tc.wantOK {
				t.Fatalf("got ok=%v, want %v (%+v)", ok, tc.wantOK, got)
			}
			if !ok {
				return
			}
			if got.Owner != tc.wantOwner || got.Name != tc.wantRepo {
				t.Fatalf("got %s/%s, want %s/%s", got.Owner, got.Name, tc.wantOwner, tc.wantRepo)
			}
		})
	}
}

func TestParseRepoRef(t *testing.T) {
	t.Parallel()

	repo, err := ParseRepoRef("rokuosan/rokuosan", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.FullName() != "rokuosan/rokuosan" || repo.Host != "github.com" {
		t.Fatalf("unexpected repo: %+v", repo)
	}

	repo, err = ParseRepoRef("git@github.com:rokuosan/rokuosan.git", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.FullName() != "rokuosan/rokuosan" {
		t.Fatalf("unexpected repo: %+v", repo)
	}

	if _, err := ParseRepoRef("invalid", ""); err == nil {
		t.Fatalf("expected error for invalid repo spec")
	}
}

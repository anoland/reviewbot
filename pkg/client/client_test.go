package client_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anoland/reviewbot/pkg/client"
)

func TestParseGitFlavor(t *testing.T) {
	tests := []struct {
		flavorInput string
		serverURL   string
		expected    client.GitFlavor
	}{
		{"github", "", client.FlavorGitHub},
		{"GH", "https://custom.internal", client.FlavorGitHub},
		{"forgejo", "https://github.com", client.FlavorForgejo},
		{"gitea", "", client.FlavorGitea},
		{"gitlab", "", client.FlavorGitLab},
		{"bitbucket", "", client.FlavorBitbucket},
		{"atlassian", "", client.FlavorBitbucket},
		{"auto", "https://github.com", client.FlavorGitHub},
		{"", "https://gitlab.com", client.FlavorGitLab},
		{"", "https://git.tokentechnology.net", client.FlavorForgejo},
	}

	for _, tt := range tests {
		got := client.ParseGitFlavor(tt.flavorInput, tt.serverURL)
		if got != tt.expected {
			t.Errorf("ParseGitFlavor(%q, %q) = %v; expected %v", tt.flavorInput, tt.serverURL, got, tt.expected)
		}
	}
}

func TestForgejoClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/repos/owner/repo/pulls/1/reviews/comments", "/api/v1/repos/owner/repo/pulls/1/comments":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":103,"body":"Inline comment"}`))
		case "/api/v1/repos/owner/repo/pulls/1.diff":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-old\n+new"))
		case "/api/v1/repos/owner/repo/git/commits/main.diff":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-old\n+new"))
		case "/api/v1/repos/owner/repo/raw/main/main.go":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("package main\n\nfunc main() {}\n"))
		case "/api/v1/repos/owner/repo/issues/1/comments":
			if r.Method == "GET" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`[{"id":101,"body":"Existing comment","user":{"username":"testbot"}}]`))
			} else if r.Method == "POST" {
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":102,"body":"Posted"}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	cli := client.NewForgejoClient(server.URL, "dummy-token", "forgejo")
	if cli.GetFlavor() != client.FlavorForgejo {
		t.Errorf("expected flavor forgejo, got %v", cli.GetFlavor())
	}

	diff, err := cli.GetPRDiff("owner", "repo", 1)
	if err != nil {
		t.Fatalf("GetPRDiff failed: %v", err)
	}
	if len(diff) == 0 {
		t.Errorf("expected non-empty diff")
	}

	commitDiff, err := cli.GetCommitDiff("owner", "repo", "main")
	if err != nil {
		t.Fatalf("GetCommitDiff failed: %v", err)
	}
	if len(commitDiff) == 0 {
		t.Errorf("expected non-empty commit diff")
	}

	content, err := cli.GetPRFileContent("owner", "repo", "main", "main.go")
	if err != nil {
		t.Fatalf("GetPRFileContent failed: %v", err)
	}
	if len(content) == 0 {
		t.Errorf("expected non-empty file content")
	}

	err = cli.PostPRComment("owner", "repo", 1, "New PR summary comment")
	if err != nil {
		t.Fatalf("PostPRComment failed: %v", err)
	}

	err = cli.PostPRInlineComment("owner", "repo", 1, "Check line 10", "sha123", "main.go", 10)
	if err != nil {
		t.Fatalf("PostPRInlineComment failed: %v", err)
	}

	comments, err := cli.GetPRComments("owner", "repo", 1)
	if err != nil {
		t.Fatalf("GetPRComments failed: %v", err)
	}
	if len(comments) != 1 || comments[0].ID != 101 {
		t.Errorf("unexpected comments result: %+v", comments)
	}
}

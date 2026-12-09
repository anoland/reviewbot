package evaluator_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anoland/reviewbot/pkg/client"
	"github.com/anoland/reviewbot/pkg/evaluator"
	"github.com/anoland/reviewbot/pkg/models"
)

type mockForgejoClient struct {
	client.ForgejoClient
}

func (m *mockForgejoClient) GetPRFileContent(owner, repo, ref, filepath string) (string, error) {
	if filepath == "pkg/auth/login.go" {
		return "package auth\nfunc Login() {}\n", nil
	}
	if filepath == "pkg/auth/login_test.go" {
		return "package auth\nfunc TestLogin(t *testing.T) {}\n", nil
	}
	return "", nil
}

func TestAnalyzerContextAssembly(t *testing.T) {
	mockCli := &mockForgejoClient{}
	diff := `diff --git a/pkg/auth/login.go b/pkg/auth/login.go
--- a/pkg/auth/login.go
+++ b/pkg/auth/login.go
@@ -1 +1 @@
-old
+new
diff --git a/pkg/auth/login_test.go b/pkg/auth/login_test.go
--- a/pkg/auth/login_test.go
+++ b/pkg/auth/login_test.go
@@ -1 +1 @@
-old
+new`

	ctx, err := evaluator.AssembleContext(mockCli, "owner", "repo", "main", diff)
	if err != nil {
		t.Fatalf("AssembleContext failed: %v", err)
	}

	if len(ctx.AppFiles) != 1 || ctx.AppFiles[0].Path != "pkg/auth/login.go" {
		t.Errorf("unexpected AppFiles: %+v", ctx.AppFiles)
	}

	if len(ctx.TestFiles) != 1 || ctx.TestFiles[0].Path != "pkg/auth/login_test.go" {
		t.Errorf("unexpected TestFiles: %+v", ctx.TestFiles)
	}

	prompt := evaluator.BuildUserPrompt(ctx, nil)
	if len(prompt) == 0 {
		t.Errorf("expected non-empty user prompt")
	}
}

func TestLoadContextFiles(t *testing.T) {
	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "docs", "adr")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("failed to create subDir: %v", err)
	}

	file1 := filepath.Join(tmpDir, "SYSTEM_DESIGN.md")
	file2 := filepath.Join(tmpDir, "TECH_STACK.md")
	file3 := filepath.Join(subDir, "ADR-001.md")

	if err := os.WriteFile(file1, []byte("# System Design\nCore specs."), 0644); err != nil {
		t.Fatalf("failed to create temp file1: %v", err)
	}
	if err := os.WriteFile(file2, []byte("# Tech Stack\nGo 1.22"), 0644); err != nil {
		t.Fatalf("failed to create temp file2: %v", err)
	}
	if err := os.WriteFile(file3, []byte("# ADR 001\nDecision details."), 0644); err != nil {
		t.Fatalf("failed to create temp file3: %v", err)
	}

	// 1. Test single and comma-separated files
	multiFiles := file1 + "," + file2
	docs, err := evaluator.LoadContextFiles(multiFiles, "")
	if err != nil {
		t.Fatalf("LoadContextFiles failed: %v", err)
	}
	if len(docs) != 2 {
		t.Errorf("expected 2 docs from comma-separated list, got %d", len(docs))
	}

	// 2. Test non-existent file error
	_, err = evaluator.LoadContextFiles(filepath.Join(tmpDir, "non_existent.md"), "")
	if err == nil {
		t.Errorf("expected error for non-existent file, got nil")
	}

	// 3. Test standard glob pattern
	globPattern := filepath.Join(tmpDir, "*.md")
	docsGlob, err := evaluator.LoadContextFiles("", globPattern)
	if err != nil {
		t.Fatalf("LoadContextFiles with glob failed: %v", err)
	}
	if len(docsGlob) != 2 {
		t.Errorf("expected 2 docs from glob, got %d", len(docsGlob))
	}

	// 4. Test recursive globbing (**/*.md)
	cwd, _ := os.Getwd()
	_ = os.Chdir(tmpDir)
	defer func() { _ = os.Chdir(cwd) }()

	docsRecursive, err := evaluator.LoadContextFiles("", "**/*.md")
	if err != nil {
		t.Fatalf("LoadContextFiles recursive glob failed: %v", err)
	}
	if len(docsRecursive) < 3 {
		t.Errorf("expected at least 3 docs from recursive glob, got %d", len(docsRecursive))
	}

	// 5. Test combined in AnalysisContext and BuildUserPrompt
	ctx := &evaluator.AnalysisContext{
		ContextFiles: docsGlob,
	}
	userPrompt := evaluator.BuildUserPrompt(ctx, nil)
	if userPrompt == "" {
		t.Errorf("expected non-empty user prompt with context files")
	}
}

func TestCalculateDelta(t *testing.T) {
	priorState := &models.State{
		CommitSHA: "sha1",
		ActionItems: []models.ActionItem{
			{
				ID:          "item-1",
				File:        "pkg/auth/login.go",
				Line:        20,
				Description: "Add missing test assertion",
				Severity:    "HIGH",
				Status:      models.StatusUnresolved,
			},
			{
				ID:          "item-2",
				File:        "pkg/auth/login.go",
				Line:        40,
				Description: "Check nil pointer exception",
				Severity:    "MEDIUM",
				Status:      models.StatusUnresolved,
			},
		},
	}

	currentResult := &models.EvaluationResult{
		OverallRating:  3,
		RatingCategory: "Level 3: Robust Functional",
		Summary:        "Improved test suite",
		ActionItems: []models.ActionItem{
			{
				ID:          "item-1",
				File:        "pkg/auth/login.go",
				Line:        20,
				Description: "Add missing test assertion",
				Severity:    "HIGH",
			},
		},
	}

	comments := []client.PRComment{}

	updated := evaluator.CalculateDelta(currentResult, priorState, comments)
	if len(updated.ActionItems) != 2 {
		t.Fatalf("expected 2 action items in delta calculation, got %d", len(updated.ActionItems))
	}

	for _, item := range updated.ActionItems {
		if item.ID == "item-2" && item.Status != models.StatusResolved {
			t.Errorf("expected item-2 to be RESOLVED, got %s", item.Status)
		}
		if item.ID == "item-1" && item.Status != models.StatusPartiallyAddressed {
			t.Errorf("expected item-1 to be PARTIALLY_ADDRESSED, got %s", item.Status)
		}
	}
}

package evaluator

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/anoland/reviewbot/pkg/client"
	"github.com/anoland/reviewbot/pkg/logger"
	"github.com/anoland/reviewbot/pkg/models"
)

type ChangedFile struct {
	Path        string
	IsTest      bool
	Diff        string
	FullContent string
}

type ContextFile struct {
	Path    string
	Content string
}

type AnalysisContext struct {
	AppFiles     []ChangedFile
	TestFiles    []ChangedFile
	ContextFiles []ContextFile
}

// IsTestFile checks if a file path is likely a test file.
func IsTestFile(path string) bool {
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, "_test.go") ||
		strings.HasSuffix(lower, ".test.js") ||
		strings.HasSuffix(lower, ".test.ts") ||
		strings.HasSuffix(lower, ".spec.js") ||
		strings.HasSuffix(lower, ".spec.ts") ||
		strings.Contains(lower, "/tests/") ||
		strings.Contains(lower, "/test/") {
		return true
	}
	return false
}

// ParseDiffFiles parses raw unified diff output into file diff map.
func ParseDiffFiles(diff string) map[string]string {
	fileDiffs := make(map[string]string)
	lines := strings.Split(diff, "\n")

	var currentFile string
	var currentDiff []string

	for _, line := range lines {
		if strings.HasPrefix(line, "diff --git ") {
			if currentFile != "" {
				fileDiffs[currentFile] = strings.Join(currentDiff, "\n")
			}
			parts := strings.Split(line, " ")
			if len(parts) >= 4 {
				// e.g. b/path/to/file.go
				currentFile = strings.TrimPrefix(parts[3], "b/")
			} else {
				currentFile = ""
			}
			currentDiff = []string{line}
		} else if currentFile != "" {
			currentDiff = append(currentDiff, line)
		}
	}

	if currentFile != "" {
		fileDiffs[currentFile] = strings.Join(currentDiff, "\n")
	}

	return fileDiffs
}

// LoadContextFiles loads additional non-diff reference documents by file path or glob pattern.
func LoadContextFiles(contextFileArg, contextGlobArg string) ([]ContextFile, error) {
	var results []ContextFile
	seen := make(map[string]bool)

	// Process comma-separated context files
	if contextFileArg != "" {
		files := strings.Split(contextFileArg, ",")
		for _, f := range files {
			path := strings.TrimSpace(f)
			if path == "" || seen[path] {
				continue
			}
			content, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("failed to read context file %s: %w", path, err)
			}
			seen[path] = true
			results = append(results, ContextFile{
				Path:    path,
				Content: string(content),
			})
		}
	}

	// Process context glob pattern
	if contextGlobArg != "" {
		patterns := strings.Split(contextGlobArg, ",")
		for _, pat := range patterns {
			pattern := strings.TrimSpace(pat)
			if pattern == "" {
				continue
			}

			// Support doublestar / recursive globbing via filepath.WalkDir if ** is present
			if strings.Contains(pattern, "**") {
				baseDir := "."
				err := filepath.WalkDir(baseDir, func(p string, d fs.DirEntry, err error) error {
					if err != nil || d.IsDir() {
						return nil
					}
					// Check against pattern suffix / match
					matched, _ := filepath.Match(pattern, p)
					if !matched {
						// Simple wildcard match against basename or relative path
						matched, _ = filepath.Match(filepath.Base(pattern), filepath.Base(p))
					}
					if matched && !seen[p] {
						content, readErr := os.ReadFile(p)
						if readErr == nil {
							seen[p] = true
							results = append(results, ContextFile{
								Path:    p,
								Content: string(content),
							})
						}
					}
					return nil
				})
				if err != nil {
					logger.Debug("WalkDir error for pattern %s: %v", pattern, err)
				}
			} else {
				matches, err := filepath.Glob(pattern)
				if err != nil {
					return nil, fmt.Errorf("invalid context glob %s: %w", pattern, err)
				}
				for _, match := range matches {
					if seen[match] {
						continue
					}
					fi, statErr := os.Stat(match)
					if statErr != nil || fi.IsDir() {
						continue
					}
					content, readErr := os.ReadFile(match)
					if readErr != nil {
						return nil, fmt.Errorf("failed to read glob match %s: %w", match, readErr)
					}
					seen[match] = true
					results = append(results, ContextFile{
						Path:    match,
						Content: string(content),
					})
				}
			}
		}
	}

	return results, nil
}

// AssembleContext fetches file contents for modified files and separates them into App vs Test files.
func AssembleContext(forgejoClient client.ForgejoClient, owner, repo, ref, diff string) (*AnalysisContext, error) {
	fileDiffs := ParseDiffFiles(diff)
	ctx := &AnalysisContext{}

	for path, fileDiff := range fileDiffs {
		if path == "" || path == "/dev/null" {
			continue
		}

		fullContent, _ := forgejoClient.GetPRFileContent(owner, repo, ref, path)

		cf := ChangedFile{
			Path:        path,
			IsTest:      IsTestFile(path),
			Diff:        fileDiff,
			FullContent: fullContent,
		}

		if cf.IsTest {
			ctx.TestFiles = append(ctx.TestFiles, cf)
		} else {
			ctx.AppFiles = append(ctx.AppFiles, cf)
		}
	}

	return ctx, nil
}

// BuildUserPrompt generates the user prompt given the context, reference docs, and prior state.
func BuildUserPrompt(ctx *AnalysisContext, priorState *models.State) string {
	var sb strings.Builder

	if len(ctx.ContextFiles) > 0 {
		sb.WriteString("## Reference & Canonical Repository Context\n")
		sb.WriteString("The following unmodified documents are provided for architectural, design, or guideline consistency:\n\n")
		for _, cf := range ctx.ContextFiles {
			sb.WriteString(fmt.Sprintf("### Document: `%s`\n", cf.Path))
			sb.WriteString("```\n")
			sb.WriteString(cf.Content)
			sb.WriteString("\n```\n\n")
		}
	}

	sb.WriteString("## PR Changeset Context\n\n")

	sb.WriteString("### Application Code Files:\n")
	for _, f := range ctx.AppFiles {
		sb.WriteString(fmt.Sprintf("#### File: `%s`\n", f.Path))
		sb.WriteString("```diff\n")
		sb.WriteString(f.Diff)
		sb.WriteString("\n```\n")
		if f.FullContent != "" {
			sb.WriteString("<details><summary>Full File Content</summary>\n\n```\n")
			sb.WriteString(f.FullContent)
			sb.WriteString("\n```\n</details>\n\n")
		}
	}

	sb.WriteString("### Test Code Files:\n")
	for _, f := range ctx.TestFiles {
		sb.WriteString(fmt.Sprintf("#### File: `%s`\n", f.Path))
		sb.WriteString("```diff\n")
		sb.WriteString(f.Diff)
		sb.WriteString("\n```\n")
		if f.FullContent != "" {
			sb.WriteString("<details><summary>Full File Content</summary>\n\n```\n")
			sb.WriteString(f.FullContent)
			sb.WriteString("\n```\n</details>\n\n")
		}
	}

	if priorState != nil {
		sb.WriteString("### Prior Evaluation State:\n")
		priorJSON, _ := priorState.ToJSON()
		sb.WriteString("```json\n")
		sb.WriteString(priorJSON)
		sb.WriteString("\n```\n")
	}

	return sb.String()
}

package gitnotes

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
	"sync"

	"github.com/anoland/reviewbot/pkg/models"
)

const (
	NotesRef      = "refs/notes/ai-test-bot"
	BotAuthorName = "Forgejo AI Test Bot"
	BotEmail      = "ai-test-bot@forgejo.local"
)

type GitRunner interface {
	Run(args ...string) (string, error)
}

type ExecGitRunner struct{}

func (e *ExecGitRunner) Run(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return "", fmt.Errorf("git %s failed: %w (stderr: %s)", strings.Join(args, " "), err, stderr.String())
	}
	return strings.TrimSpace(stdout.String()), nil
}

type Manager struct {
	runner   GitRunner
	safeOnce sync.Once
}

func NewManager(runner GitRunner) *Manager {
	if runner == nil {
		runner = &ExecGitRunner{}
	}
	return &Manager{runner: runner}
}

// EnsureSafeDirectory configures git safe.directory once for the current working directory if needed.
func (m *Manager) EnsureSafeDirectory() {
	m.safeOnce.Do(func() {
		// Only add the current directory or safe repository path once rather than repeated global mutations
		_, _ = m.runner.Run("config", "--global", "--add", "safe.directory", "%(prefix)///")
	})
}

// FetchNotes fetches the ai-test-bot git notes ref from origin.
func (m *Manager) FetchNotes() error {
	m.EnsureSafeDirectory()
	_, err := m.runner.Run("fetch", "origin", fmt.Sprintf("%s:%s", NotesRef, NotesRef))
	if err != nil {
		return err
	}
	return nil
}

// ReadState reads the evaluation state for a specific commit SHA.
func (m *Manager) ReadState(commitSHA string) (*models.State, error) {
	m.EnsureSafeDirectory()
	noteOutput, err := m.runner.Run("notes", fmt.Sprintf("--ref=%s", NotesRef), "show", commitSHA)
	if err != nil {
		return nil, fmt.Errorf("no git note found for commit %s: %w", commitSHA, err)
	}

	state, err := models.FromJSON(noteOutput)
	if err != nil {
		return nil, fmt.Errorf("failed to parse git note JSON for commit %s: %w", commitSHA, err)
	}

	return state, nil
}

// ReadPriorState inspects git parent commits to find the latest valid prior evaluation state.
func (m *Manager) ReadPriorState(commitSHA string) (*models.State, error) {
	m.EnsureSafeDirectory()
	// Fetch parent commit history (up to last 15 commits)
	revListOutput, err := m.runner.Run("rev-list", "--max-count=15", fmt.Sprintf("%s^", commitSHA))
	if err != nil {
		return nil, fmt.Errorf("failed to traverse git log for parent commits of %s: %w", commitSHA, err)
	}

	parentSHAs := strings.Split(revListOutput, "\n")
	for _, parent := range parentSHAs {
		parent = strings.TrimSpace(parent)
		if parent == "" {
			continue
		}
		if state, err := m.ReadState(parent); err == nil && state != nil {
			return state, nil
		}
	}

	return nil, fmt.Errorf("no prior state found in git notes for ancestors of %s", commitSHA)
}

// WriteState writes the state struct as JSON to git notes on commitSHA and pushes to origin.
func (m *Manager) WriteState(commitSHA string, state *models.State) error {
	m.EnsureSafeDirectory()
	stateJSON, err := state.ToJSON()
	if err != nil {
		return fmt.Errorf("failed to serialize state to JSON: %w", err)
	}

	_, err = m.runner.Run(
		"-c", fmt.Sprintf("user.name=%s", BotAuthorName),
		"-c", fmt.Sprintf("user.email=%s", BotEmail),
		"notes",
		fmt.Sprintf("--ref=%s", NotesRef),
		"add",
		"-f",
		"-m",
		stateJSON,
		commitSHA,
	)
	if err != nil {
		return fmt.Errorf("failed to add git note to commit %s: %w", commitSHA, err)
	}

	_, err = m.runner.Run("push", "origin", fmt.Sprintf("%s:%s", NotesRef, NotesRef))
	if err != nil {
		return fmt.Errorf("failed to push git notes to origin: %w", err)
	}

	return nil
}

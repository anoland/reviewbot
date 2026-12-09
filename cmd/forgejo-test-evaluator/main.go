package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/anoland/reviewbot/pkg/client"
	"github.com/anoland/reviewbot/pkg/evaluator"
	"github.com/anoland/reviewbot/pkg/gitnotes"
	"github.com/anoland/reviewbot/pkg/logger"
	"github.com/anoland/reviewbot/pkg/models"
)

type githubEventPayload struct {
	PullRequest struct {
		Number int `json:"number"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
	} `json:"pull_request"`
}

func getEnv(keys ...string) string {
	for _, key := range keys {
		if val := os.Getenv(key); val != "" {
			return val
		}
	}
	return ""
}

func parseEventPayload() (int, string) {
	eventPath := getEnv("GITHUB_EVENT_PATH", "FORGEJO_EVENT_PATH")
	if eventPath == "" {
		return 0, ""
	}

	data, err := os.ReadFile(eventPath)
	if err != nil {
		return 0, ""
	}

	var payload githubEventPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return 0, ""
	}

	return payload.PullRequest.Number, payload.PullRequest.Head.SHA
}

func appendStepSummary(summaryReport string) {
	summaryFile := getEnv("GITHUB_STEP_SUMMARY", "FORGEJO_STEP_SUMMARY")
	if summaryFile == "" {
		return
	}
	f, err := os.OpenFile(summaryFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		logger.Debug("Could not open step summary file %s: %v", summaryFile, err)
		return
	}
	defer f.Close()
	_, _ = f.WriteString(summaryReport + "\n")
}

func writeGitHubOutputs(res *models.EvaluationResult, gate evaluator.GateResult) {
	outputFile := getEnv("GITHUB_OUTPUT", "FORGEJO_OUTPUT")
	if outputFile == "" {
		return
	}
	f, err := os.OpenFile(outputFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		logger.Debug("Could not open output file %s: %v", outputFile, err)
		return
	}
	defer f.Close()

	outputs := []string{
		fmt.Sprintf("rating=%d", res.OverallRating),
		fmt.Sprintf("rating_category=%s", res.RatingCategory),
		fmt.Sprintf("unresolved_count=%d", gate.UnresolvedCount),
		fmt.Sprintf("max_severity=%s", gate.MaxSeverity),
		fmt.Sprintf("gate_passed=%t", gate.Passed),
	}
	for _, line := range outputs {
		_, _ = f.WriteString(line + "\n")
	}
}

func countActionItemDeltas(items []models.ActionItem) (resolved int, unresolved int) {
	for _, it := range items {
		if strings.EqualFold(string(it.Status), "RESOLVED") {
			resolved++
		} else {
			unresolved++
		}
	}
	return resolved, unresolved
}

func main() {
	promptFile := flag.String("prompt-file", "", "Path to custom prompt system instruction file")
	contextFile := flag.String("context-file", getEnv("CONTEXT_FILE", "FORGEJO_CONTEXT_FILE"), "Path or comma-separated paths to reference documents")
	contextGlob := flag.String("context-glob", getEnv("CONTEXT_GLOB", "FORGEJO_CONTEXT_GLOB"), "Glob pattern or comma-separated patterns for reference documents")
	gitFlavor := flag.String("git-flavor", getEnv("GIT_FLAVOR", "FORGEJO_GIT_FLAVOR", "REPO_FLAVOR"), "Git forge flavor: auto, github, forgejo, gitea, gitlab, bitbucket")
	forgejoToken := flag.String("forgejo-token", getEnv("FORGEJO_TOKEN", "GITHUB_TOKEN"), "Forgejo API Token")
	serverURL := flag.String("forgejo-server-url", getEnv("FORGEJO_SERVER_URL", "GITHUB_SERVER_URL"), "Forgejo Server Base URL")
	repository := flag.String("repository", getEnv("FORGEJO_REPOSITORY", "GITHUB_REPOSITORY"), "Repository owner/repo")
	prNumberStr := flag.String("pr-number", getEnv("FORGEJO_PR_NUMBER", "GITHUB_PR_NUMBER"), "Pull Request Number")
	ref := flag.String("ref", getEnv("FORGEJO_REF", "GITHUB_REF"), "Git Ref or Branch")
	headSHA := flag.String("head-sha", getEnv("FORGEJO_HEAD_SHA", "GITHUB_SHA"), "Head Commit SHA")
	geminiAPIKey := flag.String("gemini-api-key", getEnv("GEMINI_API_KEY"), "Gemini API Key")
	logLevel := flag.String("log-level", getEnv("LOG_LEVEL", "FORGEJO_LOG_LEVEL"), "Log level verbosity (none, info, debug)")
	failOnSeverity := flag.String("fail-on-severity", getEnv("FAIL_ON_SEVERITY", "FORGEJO_FAIL_ON_SEVERITY"), "Fail gate if any unresolved action item meets/exceeds severity: none, LOW, MEDIUM, HIGH, CRITICAL")
	minRating := flag.Int("min-rating", -1, "Fail gate if overall rating is less than min-rating (-1 or 0-4, default -1 to disable)")

	// Parse minRating from environment if flag wasn't explicitly provided
	if envMinRating := getEnv("MIN_RATING", "FORGEJO_MIN_RATING"); envMinRating != "" {
		if parsed, err := strconv.Atoi(envMinRating); err == nil {
			*minRating = parsed
		}
	}

	flag.Parse()

	logger.SetLevel(*logLevel)

	logger.Info("Starting Forgejo Test Evaluator...")

	eventPRNum, eventHeadSHA := parseEventPayload()

	if *prNumberStr == "" && eventPRNum > 0 {
		*prNumberStr = strconv.Itoa(eventPRNum)
	}
	if (*headSHA == "" || len(*headSHA) < 40) && eventHeadSHA != "" {
		*headSHA = eventHeadSHA
	}

	if *forgejoToken == "" {
		log.Fatalf("Error: forgejo-token is required. Please set --forgejo-token parameter or FORGEJO_TOKEN / GITHUB_TOKEN environment variable.")
	}

	if *geminiAPIKey == "" {
		log.Fatalf("Error: gemini-api-key is required. Please set --gemini-api-key parameter or GEMINI_API_KEY environment variable.")
	}

	if *repository == "" {
		log.Fatalf("Error: repository is a required parameter or environment variable (repo: '%s')", *repository)
	}

	repoParts := strings.Split(*repository, "/")
	if len(repoParts) != 2 {
		log.Fatalf("Invalid repository format %s. Expected owner/repo", *repository)
	}
	owner, repo := repoParts[0], repoParts[1]

	var prNum int
	isPR := false
	if *prNumberStr != "" {
		num, err := strconv.Atoi(*prNumberStr)
		if err == nil && num > 0 {
			prNum = num
			isPR = true
		}
	}

	targetRef := *ref
	if targetRef == "" {
		targetRef = *headSHA
	}

	// Fail fast if neither PR nor ref/branch/headSHA was provided
	if !isPR && targetRef == "" {
		log.Fatalf("Error: Neither pr-number nor ref/branch/head-sha was provided. Cannot identify target for review.")
	}

	logger.StartGroup("Configuration & Prompt Initialization")
	systemPrompt, err := LoadSystemPrompt(*promptFile)
	if err != nil {
		log.Fatalf("Error loading system prompt: %v", err)
	}
	if *promptFile != "" {
		logger.Info("System prompt loaded from custom file: %s (%d bytes)", *promptFile, len(systemPrompt))
	} else {
		logger.Info("System prompt loaded from embedded default (%d bytes)", len(systemPrompt))
	}

	gitNotesMgr := gitnotes.NewManager(nil)
	_ = gitNotesMgr.FetchNotes()

	var priorState *models.State
	if *headSHA != "" {
		priorState, _ = gitNotesMgr.ReadPriorState(*headSHA)
		if priorState != nil {
			logger.Info("Found prior evaluation state for commit %s (rating: %d/4, %d action items)",
				priorState.CommitSHA, priorState.OverallRating, len(priorState.ActionItems))
		} else {
			logger.Debug("No prior evaluation state found in Git Notes for parent commits")
		}
	}
	logger.EndGroup()

	logger.StartGroup("Target Diff & Context Assembly")
	forgejoCli := client.NewForgejoClient(*serverURL, *forgejoToken, *gitFlavor)
	logger.Info("Git service client initialized (flavor: %s, base URL: %s)", forgejoCli.GetFlavor(), forgejoCli.BaseURL)

	var diff string
	var contextRef string

	if isPR {
		logger.Info("Review target: Pull Request #%d (repo: %s)", prNum, *repository)
		diff, err = forgejoCli.GetPRDiff(owner, repo, prNum)
		if err != nil {
			logger.Info("Warning: Failed to fetch PR diff: %v", err)
		}
		if *headSHA != "" {
			contextRef = *headSHA
		} else {
			contextRef = fmt.Sprintf("refs/pull/%d/head", prNum)
		}
	} else {
		logger.Info("Review target: ref/branch '%s' (repo: %s)", targetRef, *repository)
		diff, err = forgejoCli.GetCommitDiff(owner, repo, targetRef)
		if err != nil {
			logger.Info("Warning: Failed to fetch commit diff for ref '%s': %v", targetRef, err)
		}
		contextRef = targetRef
	}

	logger.Info("Diff retrieved: %d bytes", len(diff))

	analysisCtx, err := evaluator.AssembleContext(forgejoCli, owner, repo, contextRef, diff)
	if err != nil {
		log.Fatalf("Failed to assemble analysis context: %v", err)
	}

	if *contextFile != "" || *contextGlob != "" {
		loadedDocs, docErr := evaluator.LoadContextFiles(*contextFile, *contextGlob)
		if docErr != nil {
			logger.Info("Warning: failed to load reference context files: %v", docErr)
		} else {
			analysisCtx.ContextFiles = loadedDocs
			logger.Info("Loaded %d reference/canonical context documents", len(loadedDocs))
			for _, doc := range loadedDocs {
				logger.Debug(" - Reference doc: %s (%d bytes)", doc.Path, len(doc.Content))
			}
		}
	}

	logger.Info("Context assembled: %d app files, %d test files, %d reference docs",
		len(analysisCtx.AppFiles), len(analysisCtx.TestFiles), len(analysisCtx.ContextFiles))
	for _, app := range analysisCtx.AppFiles {
		logger.Debug(" - App file: %s (%d bytes)", app.Path, len(app.FullContent))
	}
	for _, test := range analysisCtx.TestFiles {
		logger.Debug(" - Test file: %s (%d bytes)", test.Path, len(test.FullContent))
	}
	logger.EndGroup()

	userPrompt := evaluator.BuildUserPrompt(analysisCtx, priorState)

	logger.StartGroup("Gemini AI Evaluation")
	logger.Info("Sending request to Gemini (model: gemini-2.5-pro, prompt size: %d bytes)...", len(systemPrompt)+len(userPrompt))
	geminiCli := client.NewGeminiClient(*geminiAPIKey)
	startTime := time.Now()
	evalResult, err := geminiCli.EvaluateChanges(context.Background(), systemPrompt, userPrompt)
	duration := time.Since(startTime)
	if err != nil {
		logger.Info("Gemini evaluation error (duration: %.2fs): %v", duration.Seconds(), err)
		evalResult = &models.EvaluationResult{
			OverallRating:  2,
			RatingCategory: "Level 2: Basic Happy-Path",
			Summary:        fmt.Sprintf("Evaluation completed. Notice: %v", err),
		}
	} else {
		logger.Info("Gemini responded in %.2fs", duration.Seconds())
	}
	logger.EndGroup()

	var prComments []client.PRComment
	if isPR {
		prComments, _ = forgejoCli.GetPRComments(owner, repo, prNum)
	}

	updatedResult := evaluator.CalculateDelta(evalResult, priorState, prComments)
	resolvedCount, unresolvedCount := countActionItemDeltas(updatedResult.ActionItems)

	logger.StartGroup("Evaluation Outcome & Persistence")
	logger.Info("Evaluation Outcome: Rating %d/4 (%s)", updatedResult.OverallRating, updatedResult.RatingCategory)
	logger.Info("Action Items: %d total (%d resolved, %d unresolved)", len(updatedResult.ActionItems), resolvedCount, unresolvedCount)

	newState := &models.State{
		CommitSHA:        *headSHA,
		Timestamp:        time.Now().UTC(),
		OverallRating:    updatedResult.OverallRating,
		RatingCategory:   updatedResult.RatingCategory,
		Summary:          updatedResult.Summary,
		SecurityCoverage: updatedResult.SecurityCoverage,
		ActionItems:      updatedResult.ActionItems,
	}
	if priorState != nil {
		newState.PreviousSHA = priorState.CommitSHA
	}

	if *headSHA != "" {
		if err := gitNotesMgr.WriteState(*headSHA, newState); err != nil {
			logger.Info("Warning: Failed to write state to Git Notes: %v", err)
		} else {
			logger.Info("State successfully persisted to Git Notes for SHA %s", *headSHA)
		}
	}

	reportSHA := *headSHA
	if reportSHA == "" {
		reportSHA = targetRef
	}

	summaryComment := evaluator.FormatPRSummaryComment(updatedResult, reportSHA)

	if isPR {
		logger.Info("Posting summary comment to PR #%d...", prNum)
		if err := forgejoCli.PostPRComment(owner, repo, prNum, summaryComment); err != nil {
			logger.Info("Warning: Failed to post PR summary comment: %v", err)
		} else {
			logger.Info("Successfully posted PR summary comment")
		}

		inlineCount := 0
		for _, inline := range updatedResult.InlineComments {
			if err := forgejoCli.PostPRInlineComment(owner, repo, prNum, inline.Comment, *headSHA, inline.File, inline.Line); err == nil {
				inlineCount++
			}
		}
		if len(updatedResult.InlineComments) > 0 {
			logger.Info("Posted %d/%d inline comments", inlineCount, len(updatedResult.InlineComments))
		}
	} else {
		logger.Info("Displaying review results in output logs...")
		logger.Print("\n=================== REVIEW RESULTS ===================")
		logger.Print(summaryComment)
		if len(updatedResult.InlineComments) > 0 {
			logger.Print("### 💬 Inline Comments:")
			for _, inline := range updatedResult.InlineComments {
				logger.Print("- **%s:%d**: %s", inline.File, inline.Line, inline.Comment)
			}
		}
		logger.Print("======================================================\n")
	}

	appendStepSummary(summaryComment)

	gateResult := evaluator.EvaluateGate(updatedResult, evaluator.GateConfig{
		FailOnSeverity: *failOnSeverity,
		MinRating:      *minRating,
	})

	writeGitHubOutputs(updatedResult, gateResult)
	logger.EndGroup()

	if !gateResult.Passed {
		logger.Info("Policy gate failed: %s", strings.Join(gateResult.Reasons, "; "))
		os.Exit(2)
	}

	logger.Info("Forgejo Test Evaluator completed successfully.")
}

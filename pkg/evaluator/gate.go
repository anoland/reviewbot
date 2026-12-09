package evaluator

import (
	"fmt"
	"strings"

	"github.com/anoland/reviewbot/pkg/models"
)

var severityRank = map[string]int{
	"NONE":     0,
	"LOW":      1,
	"MEDIUM":   2,
	"HIGH":     3,
	"CRITICAL": 4,
}

type GateConfig struct {
	FailOnSeverity string // "", "none", "LOW", "MEDIUM", "HIGH", "CRITICAL"
	MinRating      int    // -1 disables rating gate; 0..4 enforces overall_rating >= MinRating
}

type GateResult struct {
	Passed          bool
	UnresolvedCount int
	MaxSeverity     string
	Reasons         []string
}

// EvaluateGate evaluates whether the evaluation result satisfies the configured policy gates.
func EvaluateGate(res *models.EvaluationResult, cfg GateConfig) GateResult {
	out := GateResult{Passed: true, MaxSeverity: "NONE"}
	maxRank := 0

	if res == nil {
		return out
	}

	for _, item := range res.ActionItems {
		if strings.EqualFold(string(item.Status), "RESOLVED") {
			continue
		}
		out.UnresolvedCount++
		sev := strings.ToUpper(strings.TrimSpace(item.Severity))
		if r, ok := severityRank[sev]; ok && r > maxRank {
			maxRank = r
			out.MaxSeverity = sev
		}
	}

	// Policy 1: Severity threshold (if set and not "none")
	if thresh := strings.ToUpper(strings.TrimSpace(cfg.FailOnSeverity)); thresh != "" && thresh != "NONE" {
		if threshRank, ok := severityRank[thresh]; ok && maxRank >= threshRank {
			out.Passed = false
			out.Reasons = append(out.Reasons, fmt.Sprintf("unresolved action item severity %s >= %s", out.MaxSeverity, thresh))
		}
	}

	// Policy 2: Minimum rating (if set and >= 0)
	if cfg.MinRating >= 0 && res.OverallRating < cfg.MinRating {
		out.Passed = false
		out.Reasons = append(out.Reasons, fmt.Sprintf("overall rating %d/4 < min_rating %d", res.OverallRating, cfg.MinRating))
	}

	return out
}

package evaluator_test

import (
	"testing"

	"github.com/anoland/reviewbot/pkg/evaluator"
	"github.com/anoland/reviewbot/pkg/models"
)

func TestEvaluateGate(t *testing.T) {
	sampleResult := &models.EvaluationResult{
		OverallRating: 2,
		ActionItems: []models.ActionItem{
			{Severity: "LOW", Status: "RESOLVED"},
			{Severity: "MEDIUM", Status: "UNRESOLVED"},
			{Severity: "HIGH", Status: "UNRESOLVED"},
		},
	}

	tests := []struct {
		name         string
		cfg          evaluator.GateConfig
		expectPass   bool
		expectedMax  string
		expectedUnresolved int
	}{
		{
			name: "Default (no gates)",
			cfg: evaluator.GateConfig{
				FailOnSeverity: "none",
				MinRating:      -1,
			},
			expectPass:         true,
			expectedMax:        "HIGH",
			expectedUnresolved: 2,
		},
		{
			name: "Fails on HIGH severity",
			cfg: evaluator.GateConfig{
				FailOnSeverity: "HIGH",
				MinRating:      -1,
			},
			expectPass:         false,
			expectedMax:        "HIGH",
			expectedUnresolved: 2,
		},
		{
			name: "Passes on CRITICAL threshold when max is HIGH",
			cfg: evaluator.GateConfig{
				FailOnSeverity: "CRITICAL",
				MinRating:      -1,
			},
			expectPass:         true,
			expectedMax:        "HIGH",
			expectedUnresolved: 2,
		},
		{
			name: "Fails on min_rating = 3 (overall is 2)",
			cfg: evaluator.GateConfig{
				FailOnSeverity: "none",
				MinRating:      3,
			},
			expectPass:         false,
			expectedMax:        "HIGH",
			expectedUnresolved: 2,
		},
		{
			name: "Passes on min_rating = 2",
			cfg: evaluator.GateConfig{
				FailOnSeverity: "none",
				MinRating:      2,
			},
			expectPass:         true,
			expectedMax:        "HIGH",
			expectedUnresolved: 2,
		},
		{
			name: "Both fail",
			cfg: evaluator.GateConfig{
				FailOnSeverity: "LOW",
				MinRating:      4,
			},
			expectPass:         false,
			expectedMax:        "HIGH",
			expectedUnresolved: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := evaluator.EvaluateGate(sampleResult, tt.cfg)
			if res.Passed != tt.expectPass {
				t.Errorf("expected Passed=%v, got %v (reasons: %v)", tt.expectPass, res.Passed, res.Reasons)
			}
			if res.MaxSeverity != tt.expectedMax {
				t.Errorf("expected MaxSeverity=%s, got %s", tt.expectedMax, res.MaxSeverity)
			}
			if res.UnresolvedCount != tt.expectedUnresolved {
				t.Errorf("expected UnresolvedCount=%d, got %d", tt.expectedUnresolved, res.UnresolvedCount)
			}
		})
	}
}

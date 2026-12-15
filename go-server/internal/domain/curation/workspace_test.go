package curation

import "testing"

func TestWorkspaceScopeIncludesCustomWeights(t *testing.T) {
	w := Workspace{}
	base := w.Scope()
	defaults := DefaultScoreWeights()
	w.Brief.Weights = &defaults
	if w.Scope() != base {
		t.Fatalf("default weights must keep the existing scope: %q != %q", w.Scope(), base)
	}
	trend := TrendScoreWeights()
	w.Brief.Weights = &trend
	if w.Scope() == base {
		t.Fatal("custom weights should change the scope so stale snapshots are not reused")
	}
}

func TestScoreWeightsValidationAndClamping(t *testing.T) {
	if !DefaultScoreWeights().Valid() {
		t.Fatal("default weights should be valid")
	}
	invalid := ScoreWeights{Heat: 6}
	if invalid.Valid() {
		t.Fatal("weight above max should be invalid")
	}
	negative := ScoreWeights{Heat: -1}
	if negative.Valid() {
		t.Fatal("negative weight should be invalid")
	}
	if got := invalid.Clamped(); got.Heat != MaxScoreWeight {
		t.Fatalf("clamp = %v, want %v", got.Heat, MaxScoreWeight)
	}
	var empty Brief
	if got := empty.Scoring(); !got.IsDefault() {
		t.Fatalf("missing weights should use defaults, got %+v", got)
	}
}

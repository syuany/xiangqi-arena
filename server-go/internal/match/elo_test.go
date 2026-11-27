package match

import (
	"math"
	"testing"
)

func TestExpectedScore(t *testing.T) {
	tests := []struct {
		name    string
		ratingA int32
		ratingB int32
		want    float64
	}{
		{name: "equal_ratings", ratingA: 1200, ratingB: 1200, want: 0.5},
		{name: "stronger_by_400", ratingA: 1600, ratingB: 1200, want: 1.0 / 1.1},
		{name: "weaker_by_400", ratingA: 1200, ratingB: 1600, want: 1.0 / 11.0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ExpectedScore(tc.ratingA, tc.ratingB)
			if math.Abs(got-tc.want) > 1e-6 {
				t.Errorf("ExpectedScore(%d, %d) = %.6f, want %.6f", tc.ratingA, tc.ratingB, got, tc.want)
			}
		})
	}
}

func TestCalculateDelta(t *testing.T) {
	tests := []struct {
		name    string
		ratingA int32
		ratingB int32
		scoreA  float64
		wantA   int32
		wantB   int32
	}{
		{name: "equal_win", ratingA: 1200, ratingB: 1200, scoreA: OutcomeWin, wantA: 16, wantB: -16},
		{name: "equal_loss", ratingA: 1200, ratingB: 1200, scoreA: OutcomeLoss, wantA: -16, wantB: 16},
		{name: "equal_draw", ratingA: 1200, ratingB: 1200, scoreA: OutcomeDraw, wantA: 0, wantB: 0},
		{name: "upset_win", ratingA: 1200, ratingB: 1600, scoreA: OutcomeWin, wantA: 29, wantB: -29},
		{name: "expected_win", ratingA: 1600, ratingB: 1200, scoreA: OutcomeWin, wantA: 3, wantB: -3},
		{name: "underdog_draw", ratingA: 1200, ratingB: 1600, scoreA: OutcomeDraw, wantA: 13, wantB: -13},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotA, gotB := CalculateDelta(tc.ratingA, tc.ratingB, tc.scoreA)
			if gotA != tc.wantA || gotB != tc.wantB {
				t.Errorf("CalculateDelta(%d, %d, %.1f) = (%d, %d), want (%d, %d)",
					tc.ratingA, tc.ratingB, tc.scoreA, gotA, gotB, tc.wantA, tc.wantB)
			}
		})
	}
}

func TestApplyOutcomeClampsMinELO(t *testing.T) {
	newRed, newBlack, deltaRed, deltaBlack := ApplyOutcome(105, 105, OutcomeLoss)
	if newRed != MinELO {
		t.Errorf("ApplyOutcome newRed = %d, want %d", newRed, MinELO)
	}
	if deltaRed != MinELO-105 {
		t.Errorf("ApplyOutcome deltaRed = %d, want %d", deltaRed, MinELO-105)
	}
	if newBlack != 105+deltaBlack {
		t.Errorf("ApplyOutcome newBlack = %d, want %d", newBlack, 105+deltaBlack)
	}
}

func TestRankTitle(t *testing.T) {
	tests := []struct {
		elo  int32
		want string
	}{
		{elo: 500, want: "业余 1-1"},
		{elo: 800, want: "业余 1-1"},
		{elo: 849, want: "业余 1-1"},
		{elo: 850, want: "业余 1-2"},
		{elo: 900, want: "业余 1-3"},
		{elo: 950, want: "业余 2-1"},
		{elo: 1200, want: "业余 3-3"},
		{elo: 2050, want: "业余 9-2"},
		{elo: 2100, want: "业余 9-3"},
		{elo: 2800, want: "业余 9-3"},
	}

	for _, tc := range tests {
		got := RankTitle(tc.elo)
		if got != tc.want {
			t.Errorf("RankTitle(%d) = %q, want %q", tc.elo, got, tc.want)
		}
	}
}

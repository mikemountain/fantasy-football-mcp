package normalize

import (
	"math"
	"strings"
)

// CombineSplitPoints combines Sleeper's split integer/decimal point fields
// (e.g., fpts=1777 and fpts_decimal=4 => 1777.04, NOT 1777.4).
func CombineSplitPoints(whole, decimal int) float64 {
	var val float64
	if whole < 0 {
		val = float64(whole) - float64(absInt(decimal))/100.0
	} else {
		val = float64(whole) + float64(decimal)/100.0
	}
	return roundTo(val, 2)
}

// RoundScoringPoints rounds float32 noise from Sleeper scoring_settings
// (e.g., 0.10000000149011612 => 0.1) to 4 decimal places.
func RoundScoringPoints(raw float64) float64 {
	return roundTo(raw, 4)
}

// CoerceKeeperFlag converts Sleeper's nullable boolean is_keeper into 1 (true) or 0 (false/nil).
func CoerceKeeperFlag(v *bool) int {
	if v != nil && *v {
		return 1
	}
	return 0
}

// BracketWeek computes the NFL/fantasy week for a bracket round: playoff_week_start + round - 1.
// Returns nil if playoffWeekStart or round is <= 0.
func BracketWeek(playoffWeekStart, round int) *int {
	if playoffWeekStart <= 0 || round <= 0 {
		return nil
	}
	w := playoffWeekStart + round - 1
	return &w
}

// ComputePickInRound returns the 1-based pick position within its round,
// accounting for snake draft order (and optional reversal_round such as 3RR).
func ComputePickInRound(pickNo, round, draftSlot, teams int, draftType string, reversalRound int) int {
	if teams <= 0 {
		if draftSlot > 0 {
			return draftSlot
		}
		return 1
	}

	// If pick_no is valid, ((pick_no - 1) % teams) + 1 gives the exact 1-based order within the round
	// for linear, snake, and 3rd-round reversal drafts alike.
	if pickNo > 0 {
		return ((pickNo - 1) % teams) + 1
	}

	// Fallback computation from round + draft_slot when pick_no is unavailable.
	if draftSlot <= 0 {
		return 1
	}
	if strings.EqualFold(strings.TrimSpace(draftType), "snake") {
		reversed := round%2 == 0
		if reversalRound > 0 && round >= reversalRound {
			reversed = !reversed
		}
		if reversed {
			return teams - draftSlot + 1
		}
	}
	return draftSlot
}

func roundTo(val float64, decimals int) float64 {
	pow := math.Pow10(decimals)
	rounded := math.Round(val*pow) / pow
	if rounded == 0 {
		return 0 // avoid -0.0
	}
	return rounded
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func nullIfEmpty(s string) any {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	return trimmed
}

func nullIfZeroInt(v int) any {
	if v == 0 {
		return nil
	}
	return v
}

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func derefFloat(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func effectivePoints(points float64, customPoints *float64) float64 {
	if customPoints != nil {
		return roundTo(*customPoints, 2)
	}
	return roundTo(points, 2)
}

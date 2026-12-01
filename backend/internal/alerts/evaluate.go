package alerts

import "backend/internal/market"

// Fires reports whether an alert with this condition and price level fires for the segment.
// Crossing conditions need a previous price (hasPrev).
func Fires(condition string, level float64, segment market.Segment, hasPrev bool) bool {
	crossedUp := hasPrev && segment.Prev < level && segment.High >= level
	crossedDown := hasPrev && segment.Prev > level && segment.Low <= level
	switch condition {
	case ConditionCrossing:
		return crossedUp || crossedDown
	case ConditionCrossingUp:
		return crossedUp
	case ConditionCrossingDown:
		return crossedDown
	case ConditionAbove:
		return segment.Last > level
	case ConditionBelow:
		return segment.Last < level
	}
	return false
}

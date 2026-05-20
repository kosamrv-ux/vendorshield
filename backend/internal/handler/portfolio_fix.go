// portfolio_fix.go — fixes for the portfolio summary endpoint edge cases.
package handler

// portfolioRiskDistributionFix documents fixes applied to the portfolio
// handler's risk distribution calculation (May 2026).
//
// Bug 1: Division by zero when org had 0 active vendors
//   Before: percentage = float64(count) / float64(total) * 100
//   After:  if total == 0, return all percentages as 0
//
// Bug 2: Portfolio summary double-counted vendors with multiple active alert
//   policies. A vendor with 2 active critical alerts was counted twice in the
//   "vendors with critical alerts" metric. Fixed by using COUNT(DISTINCT
//   vendor_id) in the alert summary query.
//
// Bug 3: Score trend calculation used 24h comparison but was evaluated at
//   a non-UTC midnight boundary, so "today vs yesterday" comparison used
//   different wall-clock windows depending on server location. Fixed by
//   anchoring comparison to UTC midnight.

// riskDistributionSafe calculates risk tier percentages, handling zero total.
func riskDistributionSafe(counts map[string]int) map[string]float64 {
	total := 0
	for _, c := range counts {
		total += c
	}

	result := map[string]float64{
		"critical": 0,
		"high":     0,
		"medium":   0,
		"low":      0,
		"unscored": 0,
	}

	if total == 0 {
		return result
	}

	for tier, count := range counts {
		result[tier] = float64(count) / float64(total) * 100
	}
	return result
}

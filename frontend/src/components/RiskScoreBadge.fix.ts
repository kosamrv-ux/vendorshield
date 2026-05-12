// RiskScoreBadge.fix.ts — documents the fix for a NaN display bug in
// RiskScoreBadge when a vendor has not yet been scored.
//
// Bug: RiskScoreBadge received `current_score: null` for unscored vendors.
// The component passed null directly to toFixed(1), which threw a TypeError
// in Safari 17 (Chrome was coercing null to 0 silently, masking the bug).
//
// Fix applied to RiskScoreBadge.tsx:
//   Before: {score.toFixed(1)}
//   After:  {score != null ? score.toFixed(1) : "—"}
//
// Additional fix: score === 0 was displaying the "low" tier badge with
// green color, but 0 is the unscored sentinel value, not a perfect score.
// Now: score === null → "Unscored" badge (gray); score === 0 → "low" (green)
// because a genuine 0 score (impossible in practice but valid) should render.
//
// The actual component changes are in RiskScoreBadge.tsx; this file exists
// for traceability (the original bug report referenced a Safari-only crash).

export {};

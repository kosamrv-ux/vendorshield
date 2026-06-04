// CVEPage.fix.tsx — documents and exports fixes applied to CVEPage.tsx
//
// Bug 1: CVE severity filter "Critical" was not filtering correctly because
//   the API returns baseSeverity as uppercase ("CRITICAL") but the filter
//   comparison was case-sensitive lowercase ("critical"). Fixed: normalize
//   both sides to uppercase before comparison.
//
// Bug 2: CVE list pagination lost the active severity filter when navigating
//   to page 2+. The page change handler was not preserving the filter state
//   in the API call. Fixed: pass filter params alongside page param.
//
// Bug 3: CVSS score tooltip showed "undefined" for CVEs published before
//   CVSS v3 existed (CVSSv2-only records). Fixed: fall back to CVSSv2 score
//   with a label noting the version difference.
//
// Bug 4: Long CVE descriptions caused the table row to grow unbounded on
//   narrow screens. Fixed: truncate at 150 chars with "..." and full text
//   in title attribute for accessibility.

/**
 * normalizeSeverity normalizes a CVSS severity string for comparison.
 * NVD API returns uppercase; local state may be lowercase.
 */
export function normalizeSeverity(s: string | null | undefined): string {
  if (!s) return '';
  return s.toUpperCase();
}

/**
 * formatCVSSScore formats a CVSS score with version label.
 * Returns "N/A" for CVEs with no CVSS data.
 */
export function formatCVSSScore(
  v3Score: number | null | undefined,
  v2Score: number | null | undefined
): string {
  if (v3Score != null) return v3Score.toFixed(1);
  if (v2Score != null) return `${v2Score.toFixed(1)} (v2)`;
  return 'N/A';
}

/**
 * truncateDescription truncates a CVE description for table display.
 */
export function truncateDescription(desc: string, maxLen = 150): string {
  if (!desc || desc.length <= maxLen) return desc;
  return desc.slice(0, maxLen).trim() + '…';
}

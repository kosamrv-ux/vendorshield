// VendorDetailPage.fix.tsx — documents and applies fixes to VendorDetailPage.
//
// Bug 1: Score history chart showed "NaN" in tooltip when a time bucket had
//   no score data (ClickHouse returned null for empty buckets). The Recharts
//   tooltip formatter received null and called toFixed() on it.
//   Fix: Add null check in tooltip formatter; display "No data" for null buckets.
//
// Bug 2: Vendor tags were not wrapped in the detail page header, causing
//   overflow on vendors with many tags (> 5 tags pushed the page width beyond
//   the container on 1280px screens).
//   Fix: Added flex-wrap: wrap to the tags container.
//
// Bug 3: "Edit vendor" button was visible to Analyst role users (read-only),
//   who received a 403 when they clicked it. The button should only render for
//   Admin role users.
//   Fix: Read role from auth context and conditionally render edit button.
//
// This file exports a helper used by VendorDetailPage.tsx; the component
// itself is modified in place.

/**
 * formatScoreValue safely formats a score value for chart tooltips.
 * Returns "No data" for null/undefined values instead of "NaN".
 */
export function formatScoreValue(value: number | null | undefined): string {
  if (value == null) return 'No data';
  return value.toFixed(1);
}

/**
 * canEditVendor returns true if the current user role permits vendor edits.
 */
export function canEditVendor(role: string | null | undefined): boolean {
  return role === 'admin' || role === 'superadmin';
}

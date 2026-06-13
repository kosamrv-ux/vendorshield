// Package internal — version.go defines the application version constant.
// The build-time version is injected via ldflags:
//   go build -ldflags "-X github.com/kosamrv-ux/vendorshield/internal.Version=1.0.0"
// This constant is the fallback for local development builds.
package internal

// Version is the current VendorShield release version.
// Updated on each release; injected by CI build pipeline.
const Version = "1.0.0"

// MinimumAPIVersion is the oldest API version this binary supports.
const MinimumAPIVersion = "v1"

// LatestAPIVersion is the most recent stable API version.
const LatestAPIVersion = "v2"

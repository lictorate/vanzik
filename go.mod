module lictorate.com/vanzik/v2

// The go directive is the minimum toolchain that may build Vanzik, and it is
// set to the patched stdlib release on purpose: an older Go refuses to build
// (even with GOTOOLCHAIN=local) instead of silently producing a binary linked
// against a vulnerable stdlib. Because it is the module's minimum, it also
// raises the minimum Go version for anyone importing this module. Most Vanzik
// vulnerabilities have come from the stdlib, so this line is the project's
// most load-bearing security control — and `go test ./...` will NOT tell you
// when it goes stale. Only govulncheck does.
//
// Module dependencies are not fully covered by govulncheck: pgx publishes some
// advisories only on its own GitHub repository, where neither vuln.go.dev nor
// OSV sees them. Check `gh api repos/jackc/pgx/security-advisories` and the
// pgx and modernc.org/sqlite changelogs by hand when bumping them.
//
// go1.26.7 carries the stdlib fixes for, in addition to the earlier
// GO-2026-4866 (crypto/x509 auth bypass) / GO-2026-4870 / GO-2026-5856
// (crypto/tls):
//   GO-2026-6218  net/url      quadratic complexity in resolvePath
//   GO-2026-6090  crypto/tls   unbounded post-handshake messages
//   GO-2026-6089  net/http     ReadHeaderTimeout skipped on the h2c check
//   GO-2026-6088  encoding/xml unbounded recursion during decode
//   GO-2026-5972  encoding/asn1 unbounded recursion
//   GO-2026-5026  x/net/idna   ASCII-only Punycode labels not rejected
//   GO-2026-5942  net          panic parsing an invalid SVCB/HTTPS RR
//   GO-2026-6091  html/template JS regexp context tracking
// The first six were reachable from Vanzik's own call graph on go1.26.5;
// all eight are fixed as of go1.26.6.
//
// go1.26.9 adds the fix for GO-2026-6617 (net/http: HTTP/2 server crash from
// an HPACK encoder race). govulncheck finds the affected code reachable; the
// server itself serves plaintext HTTP/1.1 (TLS ends at a reverse proxy), so
// it does not run Go's HTTP/2 server, but the gate is on reachability.
//
// go1.26.10 adds the fix for GO-2026-6809 (crypto/x509: distrust compromised
// intermediate certificates), reachable from proxy.Server.Start through
// http.Server.ListenAndServe.
//
// go1.26.11 adds the fix for GO-2026-6859 (net/http), reported by govulncheck
// against go1.26.10.
//
// go1.26.12 adds the fixes for GO-2026-7037 (net/http, mime/multipart media
// type parsing allocations), GO-2026-7039 (mime/multipart Content-Disposition
// retention), GO-2026-7049 (net/http HTTPS-proxy HTTP/2 connection pooling),
// GO-2026-7051 (net/http IDNA CPU use) and GO-2026-7052 (httputil ReverseProxy
// trailer CPU use), all reported reachable by govulncheck against go1.26.11.
//
// With the go directive at the patched release, a separate `toolchain` line
// is redundant (`go mod tidy` drops it); raise this line for future fixes.
go 1.26.12

require (
	github.com/fsnotify/fsnotify v1.10.1
	github.com/jackc/pgx/v5 v5.13.0
	golang.org/x/sys v0.51.0
	golang.org/x/term v0.49.0
	golang.org/x/text v0.45.0
	gopkg.in/yaml.v3 v3.0.1
	modernc.org/sqlite v1.64.0
)

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.4 // indirect
	github.com/kr/text v0.2.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/rogpeppe/go-internal v1.15.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

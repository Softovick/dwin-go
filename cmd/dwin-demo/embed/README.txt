Firmware and lang.json are copied here by demo/build.sh before the Go build, then embedded
into the binary with go:embed. This placeholder keeps `go:embed` valid in a clean tree, so
`go build ./...` and `go test ./...` work without running the packaging script first.

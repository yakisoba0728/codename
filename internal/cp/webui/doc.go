// Package webui serves the embedded web bundle on the management origin
// (ruling web-ui-v02 R-2, R-11).
//
// The bundle in dist/ is generated: it is the production build of web/ copied
// by web/scripts/embed-dist.mjs, with dist.sha256 listing its hashes. Never
// edit either by hand; run `make web-dist` and commit the result together with
// the change to web/src or web/package-lock.json that caused it. The CI web
// job rebuilds the bundle and fails when the committed copy differs. Building
// the Go binaries needs no Node: the committed copy is what go:embed reads.
//
// The package knows nothing about listeners or origins. The REST router mounts
// the two handlers on the management listener behind its origin check.
package webui

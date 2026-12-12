// Package roles carries the systemd files in the same release as the server.
package roles

import "embed"

//go:embed codename.conf codename-tmpfiles.conf codename-server@.service codename-server@*.service.d/sockets.conf
var Files embed.FS

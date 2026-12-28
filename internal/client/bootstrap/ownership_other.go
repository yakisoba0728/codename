//go:build !unix

package bootstrap

import "os"

const readFlags = os.O_RDONLY

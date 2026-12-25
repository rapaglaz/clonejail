// Package image contains the files that the image of the VM is built from.
package image

import "embed"

//go:embed Dockerfile *.js *.json *.sh
var Files embed.FS

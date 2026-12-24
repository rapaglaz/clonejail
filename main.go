// clonejail runs code of repositories you do not trust in a disposable VM of Apple container.
package main

import (
	"os"

	"github.com/rapaglaz/clonejail/internal/cli"
)

func main() { os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

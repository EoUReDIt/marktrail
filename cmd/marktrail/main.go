// marktrail v3 — Go port of the Markline markdown change ledger.
// Compatible with the production TypeScript CLI's .changes/ layout; adds
// repair (broken-linkage detection + fixes) and migrate (legacy .markline/
// import). See docs/USAGE.md.
package main

import (
	"os"

	"marktrail/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
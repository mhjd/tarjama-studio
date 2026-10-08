// Historical paid web-research qualification is disabled with the application.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "Les outils Internet des agents Tarjama sont désactivés. Pour comparer les traductions avec les outils locaux, utilisez make web-haiku-compare.")
	os.Exit(1)
}

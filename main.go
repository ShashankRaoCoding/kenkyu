// kenrei is a local, LLM-free claim library: annotate papers with the
// claims they support, then search those claims while writing.
package main

import (
	"log"
	"os"

	"github.com/ShashankRaoCoding/kenrei/cli"
)

func main() {
	log.SetFlags(0)
	if err := cli.Serve(os.Args[1:]); err != nil {
		log.Fatal("kenrei: ", err)
	}
}

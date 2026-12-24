// Command velora-icon produces the multi-size Windows application icon for go-winres.
package main

import (
	"log"
	"os"

	"veyra/internal/brand/assets"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: velora-icon output.ico")
	}
	b, e := assets.ICO("fast", false)
	if e != nil {
		log.Fatal(e)
	}
	if e = os.WriteFile(os.Args[1], b, 0600); e != nil {
		log.Fatal(e)
	}
}

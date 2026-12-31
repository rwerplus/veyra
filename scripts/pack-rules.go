//go:build ignore

// Rebuild the offline seed from a checked local generation.
// Run from the repository root: go run scripts/pack-rules.go path/to/rulesets/loyalsoldier
package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"veyra/internal/core/rulesets"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	if len(os.Args) != 2 {
		panic("expected a local rulesets/loyalsoldier directory")
	}
	c, err := rulesets.Load(os.Args[1])
	check(err)
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	total := 0
	for _, provider := range rulesets.Providers() {
		name := provider.Tag + ".yaml"
		raw, err := os.ReadFile(filepath.Join(c.Directory, name))
		check(err)
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Unix(c.Updated, 0).UTC()})
		check(err)
		_, err = f.Write(raw)
		check(err)
		total += c.Count(provider.Tag)
	}
	check(z.Close())
	check(os.WriteFile("internal/core/rulesets/snapshot.zip", data.Bytes(), 0644))
	fmt.Printf("packed %d lists, %d entries, %d bytes\n", len(rulesets.Providers()), total, data.Len())
}

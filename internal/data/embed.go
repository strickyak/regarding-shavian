package data

import (
	"bytes"
	_ "embed"
	"sync"
)

//go:generate go run ../../cmd/build-data

//go:embed compiled.bin.gz
var compiledBytes []byte

var (
	loadOnce sync.Once
	loaded   *Bundle
	loadErr  error
)

// Load returns the singleton embedded lexical and POS bundle.
func Load() (*Bundle, error) {
	loadOnce.Do(func() {
		loaded, loadErr = Decode(bytes.NewReader(compiledBytes))
	})
	return loaded, loadErr
}

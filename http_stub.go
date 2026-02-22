//go:build !wasip1

package sdk

import "errors"

// HTTPGet is a stub used when compiling for non-WASM targets (e.g. unit tests).
// The real implementation lives in http_wasm.go and is only compiled for wasip1.
func HTTPGet(_ string) (HTTPResult, error) {
	return HTTPResult{}, errors.New("HTTPGet is only available in WASM (wasip1) builds")
}

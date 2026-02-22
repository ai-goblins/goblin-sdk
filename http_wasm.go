//go:build wasip1

package sdk

import (
	"encoding/json"
	"fmt"
	"unsafe"
)

// httpResult mirrors the JSON the host writes into the output buffer.
type httpResult struct {
	Status int    `json:"status"`
	Body   string `json:"body"`
	Error  string `json:"error"`
}

//go:wasmimport goblin http_get
//go:noescape
func hostHTTPGet(urlPtr uint32, urlLen uint32, outPtr uint32, outCap uint32) uint32

const httpResultBufSize = 1 << 20 // 1 MiB — matches host body cap

// HTTPGet makes an HTTP GET request via the goblin host function.
// The host validates the URL against AllowedDomains before sending.
// A non-2xx status or a host error is returned in HTTPResult.Error.
func HTTPGet(url string) (HTTPResult, error) {
	urlBytes := []byte(url)
	buf := make([]byte, httpResultBufSize)

	n := hostHTTPGet(
		uint32(uintptr(unsafe.Pointer(&urlBytes[0]))),
		uint32(len(urlBytes)),
		uint32(uintptr(unsafe.Pointer(&buf[0]))),
		uint32(len(buf)),
	)
	if n == 0 {
		return HTTPResult{}, fmt.Errorf("http_get: host returned 0 bytes")
	}

	var result httpResult
	if err := json.Unmarshal(buf[:n], &result); err != nil {
		return HTTPResult{}, fmt.Errorf("http_get: decode response: %w", err)
	}

	return HTTPResult{
		Status: result.Status,
		Body:   result.Body,
		Error:  result.Error,
	}, nil
}

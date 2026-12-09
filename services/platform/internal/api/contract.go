package api

import (
	"fmt"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// embeddedContract parses the contract the router was generated from, once
// per process.
//
// The capability index, the caller declarations, the sensitive reads and the
// employer surface are all read from it when a server is built. Each used to
// parse the document for itself, and the document is large enough that the
// parse dominated construction: under the race detector it cost close to a
// second per server, which every handler test pays, and the Go job ran into
// its ceiling on the sum. The contract is embedded at build time and cannot
// change while the process runs, so one parse answers every reader.
//
// Shared, so read only. Every reader walks it and builds its own index; none
// may write to it.
var embeddedContract = sync.OnceValues(func() (*openapi3.T, error) {
	spec, err := prepeetapi.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("api: reading the embedded contract: %w", err)
	}
	return spec, nil
})

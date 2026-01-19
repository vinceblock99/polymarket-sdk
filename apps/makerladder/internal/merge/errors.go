package merge

import "errors"

var (
	// ErrPolygonNotInitialized indicates the polygon client is not available.
	ErrPolygonNotInitialized = errors.New("polygon client not initialized")

	// ErrMergeTimeout indicates a merge operation timed out.
	ErrMergeTimeout = errors.New("merge operation timed out")
)

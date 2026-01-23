package merge

import "errors"

// ============================================================================
// 错误定义
// ============================================================================

var (
	// ErrPolygonNotInitialized Polygon 客户端未初始化
	ErrPolygonNotInitialized = errors.New("polygon client not initialized")

	// ErrMergeTimeout merge 操作超时
	ErrMergeTimeout = errors.New("merge operation timed out")
)

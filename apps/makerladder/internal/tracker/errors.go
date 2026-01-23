package tracker

import "errors"

var (
	// ErrWatcherClosed watcher 已关闭
	ErrWatcherClosed = errors.New("watcher is closed")

	// ErrAlreadyStarted watcher 已启动
	ErrAlreadyStarted = errors.New("watcher already started")

	// ErrEmptyMarkets 市场列表为空
	ErrEmptyMarkets = errors.New("markets cannot be empty")

	// ErrConnectionTimeout 连接超时
	ErrConnectionTimeout = errors.New("connection timeout")

	// ErrNotConnected 未连接
	ErrNotConnected = errors.New("not connected")
)

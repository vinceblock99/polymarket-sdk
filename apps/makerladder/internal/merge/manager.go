package merge

import (
	"context"
	"math/big"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/marketinfo"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/pkg/logger"
	"github.com/shopspring/decimal"
)

const (
	defaultMergeThreshold = 30
	maxPendingRequests    = 100
	minMergeInterval      = 5 * time.Second // 最小 merge 间隔，避免触发 rate limit
)

// Request represents a merge request sent to the worker.
type Request struct {
	Size      int64
	Timestamp time.Time
}

// Result represents the outcome of a merge operation.
type Result struct {
	TxHash    string
	Size      int64
	Profit    decimal.Decimal
	Timestamp time.Time
	Err       error
}

// Manager handles batch merge operations asynchronously.
type Manager struct {
	cfg       *config.MergeConfig
	market    *marketinfo.MarketInfo
	sdk       *polymarket.SDK
	position  *position.Tracker
	proxyAddr common.Address

	// Parsed token IDs (cached from config strings)
	conditionID common.Hash
	upTokenID   *big.Int
	downTokenID *big.Int

	mu             sync.Mutex
	mergeThreshold int64
	pendingSize    int64
	lastMergeAt    time.Time
	totalMerged    int64
	totalProfit    decimal.Decimal
	mergeCount     int

	requestCh chan Request
	resultCh  chan Result
	closeCh   chan struct{}
	closeOnce sync.Once
}

// NewManager creates a new merge manager.
func NewManager(
	cfg *config.MergeConfig,
	market *marketinfo.MarketInfo,
	sdk *polymarket.SDK,
	pos *position.Tracker,
	proxyAddr common.Address,
) *Manager {
	threshold := cfg.MergeThreshold
	if threshold <= 0 {
		threshold = defaultMergeThreshold
	}

	// Parse token IDs from config strings
	conditionID := common.HexToHash(market.ConditionID)
	upTokenID, _ := new(big.Int).SetString(market.UpTokenID, 10)
	downTokenID, _ := new(big.Int).SetString(market.DownTokenID, 10)

	return &Manager{
		cfg:            cfg,
		market:         market,
		sdk:            sdk,
		position:       pos,
		proxyAddr:      proxyAddr,
		conditionID:    conditionID,
		upTokenID:      upTokenID,
		downTokenID:    downTokenID,
		mergeThreshold: threshold,
		totalProfit:    decimal.Zero,
		requestCh:      make(chan Request, maxPendingRequests),
		resultCh:       make(chan Result, maxPendingRequests),
		closeCh:        make(chan struct{}),
	}
}

// UpdateMarketInfo refreshes cached IDs after market switch.
func (m *Manager) UpdateMarketInfo(market *marketinfo.MarketInfo) {
	if market == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.market = market
	m.conditionID = common.HexToHash(market.ConditionID)
	m.upTokenID, _ = new(big.Int).SetString(market.UpTokenID, 10)
	m.downTokenID, _ = new(big.Int).SetString(market.DownTokenID, 10)
}

// Start begins the merge worker goroutine.
func (m *Manager) Start(ctx context.Context) {
	go m.worker(ctx)
	go m.resultHandler(ctx)
}

// Stop gracefully shuts down the manager.
func (m *Manager) Stop() {
	m.closeOnce.Do(func() {
		close(m.closeCh)
	})
}

// QueueMerge queues a merge request if threshold is met.
// Returns true if a merge was queued, false otherwise.
func (m *Manager) QueueMerge(size int64, force bool) bool {
	if size < 0 {
		return false
	}

	m.mu.Lock()
	if size > 0 {
		m.pendingSize += size
	}
	pending := m.pendingSize
	threshold := m.mergeThreshold
	m.mu.Unlock()

	if pending <= 0 {
		return false
	}

	shouldMerge := force || pending >= threshold
	if !shouldMerge {
		logger.Debug("[merge][QueueMerge] deferred",
			"pending", pending,
			"threshold", threshold,
		)
		return false
	}

	select {
	case m.requestCh <- Request{Size: pending, Timestamp: time.Now()}:
		m.mu.Lock()
		m.pendingSize = 0
		m.mu.Unlock()
		logger.Info("[merge][QueueMerge] request queued",
			"size", pending,
			"force", force,
		)
		return true
	default:
		logger.Warn("[merge][QueueMerge] channel full, skipping")
		return false
	}
}

// ForceFlush forces all pending merges to execute.
func (m *Manager) ForceFlush() bool {
	m.mu.Lock()
	pending := m.pendingSize
	m.mu.Unlock()

	if pending <= 0 {
		return false
	}
	return m.QueueMerge(0, true)
}

// PendingSize returns the current pending merge size.
func (m *Manager) PendingSize() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pendingSize
}

// Stats returns merge statistics.
func (m *Manager) Stats() (totalMerged int64, totalProfit decimal.Decimal, mergeCount int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.totalMerged, m.totalProfit, m.mergeCount
}

// Results returns the result channel for monitoring.
func (m *Manager) Results() <-chan Result {
	return m.resultCh
}

func (m *Manager) worker(ctx context.Context) {
	for {
		select {
		case req := <-m.requestCh:
			result := m.executeMerge(ctx, req.Size)
			select {
			case m.resultCh <- result:
			default:
				logger.Warn("[merge][worker] result channel full")
			}
		case <-m.closeCh:
			return
		case <-ctx.Done():
			return
		}
	}
}

func (m *Manager) resultHandler(ctx context.Context) {
	for {
		select {
		case result := <-m.resultCh:
			m.handleResult(result)
		case <-m.closeCh:
			return
		case <-ctx.Done():
			return
		}
	}
}

func (m *Manager) executeMerge(_ context.Context, size int64) Result {
	if m.sdk == nil || m.sdk.Polygon == nil {
		return Result{
			Size:      size,
			Timestamp: time.Now(),
			Err:       ErrPolygonNotInitialized,
		}
	}

	if m.upTokenID == nil || m.downTokenID == nil {
		return Result{
			Size:      size,
			Timestamp: time.Now(),
			Err:       ErrPolygonNotInitialized,
		}
	}

	// 检查实际 token 余额，确保有足够的 token 来 merge
	upBal, err := m.sdk.Polygon.GetTokenBalance(m.upTokenID, m.proxyAddr)
	if err != nil {
		logger.Warn("[merge][executeMerge] failed to get UP balance", "error", err)
		return Result{Size: size, Timestamp: time.Now(), Err: err}
	}
	downBal, err := m.sdk.Polygon.GetTokenBalance(m.downTokenID, m.proxyAddr)
	if err != nil {
		logger.Warn("[merge][executeMerge] failed to get DOWN balance", "error", err)
		return Result{Size: size, Timestamp: time.Now(), Err: err}
	}

	// Token decimal=6，转换为实际数量
	upSize := decimal.NewFromBigInt(upBal, -6).IntPart()
	downSize := decimal.NewFromBigInt(downBal, -6).IntPart()

	// 计算实际可 merge 的数量 = min(upSize, downSize, requestedSize)
	actualSize := size
	if upSize < actualSize {
		actualSize = upSize
	}
	if downSize < actualSize {
		actualSize = downSize
	}

	// 如果实际可 merge 数量为 0，跳过
	if actualSize <= 0 {
		logger.Debug("[merge][executeMerge] skipped, no tokens to merge",
			"requested", size,
			"up_balance", upSize,
			"down_balance", downSize,
		)
		return Result{
			Size:      0,
			Timestamp: time.Now(),
			Err:       nil, // 不是错误，只是没有可 merge 的
		}
	}

	logger.Info("[merge][executeMerge] starting",
		"requested_size", size,
		"actual_size", actualSize,
		"up_balance", upSize,
		"down_balance", downSize,
		"condition_id", m.market.ConditionID,
	)

	amount := big.NewInt(actualSize * 1e6) // 转换回链上精度
	var txHash string

	if m.market.NegRisk {
		resp, mergeErr := m.sdk.Polygon.MergePositionGaslessWithTokensNegRisk(
			m.conditionID,
			amount,
			m.upTokenID,
			m.downTokenID,
		)
		if mergeErr != nil {
			err = mergeErr
		} else if resp != nil {
			txHash = resp.TxHash.Hex()
		}
	} else {
		resp, mergeErr := m.sdk.Polygon.MergePositionGaslessWithTokens(
			m.conditionID,
			amount,
			m.upTokenID,
			m.downTokenID,
		)
		if mergeErr != nil {
			err = mergeErr
		} else if resp != nil {
			txHash = resp.TxHash.Hex()
		}
	}

	if err != nil {
		logger.Error("[merge][executeMerge] failed",
			"size", actualSize,
			"error", err,
		)
		return Result{
			Size:      actualSize,
			Timestamp: time.Now(),
			Err:       err,
		}
	}

	profit := m.calcProfit(actualSize)

	logger.Info("[merge][executeMerge] completed",
		"tx_hash", txHash,
		"size", actualSize,
		"profit", profit.String(),
	)

	return Result{
		TxHash:    txHash,
		Size:      actualSize,
		Profit:    profit,
		Timestamp: time.Now(),
	}
}

func (m *Manager) handleResult(result Result) {
	// 失败时不再将 size 加回 pendingSize，避免死循环
	// 下次成交时会重新计算可 merge 的数量
	if result.Err != nil {
		logger.Warn("[merge][handleResult] merge failed, discarding",
			"size", result.Size,
			"error", result.Err,
		)
		return
	}

	// size=0 表示没有可 merge 的 token，不需要更新统计
	if result.Size <= 0 {
		return
	}

	m.mu.Lock()
	m.totalMerged += result.Size
	m.totalProfit = m.totalProfit.Add(result.Profit)
	m.mergeCount++
	m.lastMergeAt = result.Timestamp
	m.mu.Unlock()

	m.position.ReduceBoth(result.Size)
}

func (m *Manager) calcProfit(size int64) decimal.Decimal {
	upAvg := m.position.UpAvg()
	downAvg := m.position.DownAvg()

	if upAvg.IsZero() || downAvg.IsZero() {
		return decimal.Zero
	}

	totalCost := upAvg.Add(downAvg)
	revenue := decimal.NewFromInt(size)
	cost := totalCost.Mul(decimal.NewFromInt(size))

	return revenue.Sub(cost)
}

package merge

import (
	"context"
	"log/slog"
	"math/big"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/marketinfo"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/shopspring/decimal"
)

const (
	defaultMergeThreshold = 50
	maxPendingRequests    = 100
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
	cfg      *config.MergeConfig
	market   *marketinfo.MarketInfo
	sdk      *polymarket.SDK
	position *position.Tracker

	// Parsed token IDs (cached from config strings)
	conditionID common.Hash
	upTokenID   *big.Int
	downTokenID *big.Int

	mu          sync.Mutex
	pendingSize int64
	lastMergeAt time.Time
	totalMerged int64
	totalProfit decimal.Decimal
	mergeCount  int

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
		cfg:         cfg,
		market:      market,
		sdk:         sdk,
		position:    pos,
		conditionID: conditionID,
		upTokenID:   upTokenID,
		downTokenID: downTokenID,
		totalProfit: decimal.Zero,
		requestCh:   make(chan Request, maxPendingRequests),
		resultCh:    make(chan Result, maxPendingRequests),
		closeCh:     make(chan struct{}),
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
	threshold := m.cfg.MergeThreshold
	if threshold <= 0 {
		threshold = defaultMergeThreshold
	}
	m.mu.Unlock()

	if pending <= 0 {
		return false
	}

	shouldMerge := force || pending >= threshold
	if !shouldMerge {
		slog.Debug("[merge][QueueMerge] deferred",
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
		slog.Info("[merge][QueueMerge] request queued",
			"size", pending,
			"force", force,
		)
		return true
	default:
		slog.Warn("[merge][QueueMerge] channel full, skipping")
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
				slog.Warn("[merge][worker] result channel full")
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

	slog.Info("[merge][executeMerge] starting",
		"size", size,
		"condition_id", m.market.ConditionID,
	)

	amount := big.NewInt(size)
	var txHash string
	var err error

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
		slog.Error("[merge][executeMerge] failed",
			"size", size,
			"error", err,
		)
		return Result{
			Size:      size,
			Timestamp: time.Now(),
			Err:       err,
		}
	}

	profit := m.calcProfit(size)

	slog.Info("[merge][executeMerge] completed",
		"tx_hash", txHash,
		"size", size,
		"profit", profit.String(),
	)

	return Result{
		TxHash:    txHash,
		Size:      size,
		Profit:    profit,
		Timestamp: time.Now(),
	}
}

func (m *Manager) handleResult(result Result) {
	if result.Err != nil {
		m.mu.Lock()
		m.pendingSize += result.Size
		m.mu.Unlock()
		slog.Warn("[merge][handleResult] merge failed, size returned to pending",
			"size", result.Size,
			"error", result.Err,
		)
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

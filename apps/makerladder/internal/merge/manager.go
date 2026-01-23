package merge

import (
	"context"
	"math/big"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/polymarket/go-sdk/pkg/logger"
	"github.com/shopspring/decimal"
)

// ============================================================================
// 常量
// ============================================================================

const (
	// defaultMergeThreshold 默认 merge 阈值 (shares)
	defaultMergeThreshold = 30

	// maxPendingRequests 最大待处理请求数
	maxPendingRequests = 100

	// minMergeInterval 最小 merge 间隔，避免触发 rate limit
	minMergeInterval = 10 * time.Second
)

// ============================================================================
// 类型定义
// ============================================================================

// Request merge 请求
type Request struct {
	Size      int64     // 请求 merge 的数量
	Timestamp time.Time // 请求时间
}

// Result merge 结果
type Result struct {
	TxHash    string          // 交易哈希
	Size      int64           // 实际 merge 的数量
	Profit    decimal.Decimal // 利润
	Timestamp time.Time       // 完成时间
	Err       error           // 错误信息
}

// ============================================================================
// Manager - Merge 管理器
// ============================================================================

// Manager 管理批量 merge 操作
//
// 主要功能:
//   - 累积待 merge 的数量，达到阈值后批量执行
//   - 异步执行 merge 操作，不阻塞主流程
//   - 记录 merge 统计信息 (总量、利润、次数)
//
// 工作流程:
//  1. 成交回调调用 QueueMerge 累积待 merge 数量
//  2. 达到阈值或强制 flush 时，发送请求到 worker
//  3. worker 执行实际的链上 merge 操作
//  4. resultHandler 处理结果，更新统计和仓位
//
// 线程安全: 所有公开方法都是线程安全的
type Manager struct {
	cfg       *config.MergeConfig
	market    *types.MarketInfo
	sdk       *polymarket.SDK
	position  *position.Tracker
	proxyAddr common.Address

	// 缓存的 token IDs (从 market 解析)
	conditionID common.Hash
	upTokenID   *big.Int
	downTokenID *big.Int

	mu             sync.Mutex
	mergeThreshold int64           // merge 阈值
	pendingSize    int64           // 待 merge 数量
	lastMergeAt    time.Time       // 上次 merge 时间 (用于速率限制)
	totalMerged    int64           // 累计 merge 数量
	totalProfit    decimal.Decimal // 累计利润
	mergeCount     int             // merge 次数

	requestCh chan Request
	resultCh  chan Result
	closeCh   chan struct{}
	closeOnce sync.Once
}

// ============================================================================
// 构造函数
// ============================================================================

// NewManager 创建 merge 管理器
//
// 参数:
//   - cfg: merge 配置
//   - market: 市场信息
//   - sdk: Polymarket SDK 实例 (可为 nil，用于测试)
//   - pos: 仓位追踪器
//   - proxyAddr: 代理地址 (用于查询 token 余额)
func NewManager(
	cfg *config.MergeConfig,
	market *types.MarketInfo,
	sdk *polymarket.SDK,
	pos *position.Tracker,
	proxyAddr common.Address,
) *Manager {
	threshold := cfg.MergeThreshold
	if threshold <= 0 {
		threshold = defaultMergeThreshold
	}

	// 从 market 解析 token IDs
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

// ============================================================================
// 市场切换
// ============================================================================

// UpdateMarketInfo 更新市场信息
//
// 市场切换时调用，更新缓存的 token IDs
// 注意: 不会重置统计数据，统计跨市场累积
func (m *Manager) UpdateMarketInfo(market *types.MarketInfo) {
	if market == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.market = market
	m.conditionID = common.HexToHash(market.ConditionID)
	m.upTokenID, _ = new(big.Int).SetString(market.UpTokenID, 10)
	m.downTokenID, _ = new(big.Int).SetString(market.DownTokenID, 10)
	// 重置待 merge 数量 (新市场重新累积)
	m.pendingSize = 0
}

// ============================================================================
// 生命周期
// ============================================================================

// Start 启动 merge worker 协程
func (m *Manager) Start(ctx context.Context) {
	go m.worker(ctx)
	go m.resultHandler(ctx)
}

// Stop 优雅关闭管理器
func (m *Manager) Stop() {
	m.closeOnce.Do(func() {
		close(m.closeCh)
	})
}

// ============================================================================
// Merge 请求
// ============================================================================

// QueueMerge 累积待 merge 数量，达到阈值时提交请求
//
// 参数:
//   - size: 本次新增的 merge 数量
//   - force: 是否强制执行 (忽略阈值)
//
// 返回:
//   - true: 成功提交 merge 请求
//   - false: 未达阈值或提交失败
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
		logger.Debug("[merge] deferred",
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
		logger.Info("[merge] request queued",
			"size", pending,
			"force", force,
		)
		return true
	default:
		logger.Warn("[merge] channel full, skipping")
		return false
	}
}

// ForceFlush 强制执行所有待 merge 的数量
//
// 使用场景: 市场结束时清空待 merge 数量
func (m *Manager) ForceFlush() bool {
	m.mu.Lock()
	pending := m.pendingSize
	m.mu.Unlock()

	if pending <= 0 {
		return false
	}
	return m.QueueMerge(0, true)
}

// ============================================================================
// 查询方法
// ============================================================================

// PendingSize 获取当前待 merge 数量
func (m *Manager) PendingSize() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pendingSize
}

// Stats 获取 merge 统计信息
//
// 返回:
//   - totalMerged: 累计 merge 数量
//   - totalProfit: 累计利润
//   - mergeCount: merge 次数
func (m *Manager) Stats() (totalMerged int64, totalProfit decimal.Decimal, mergeCount int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.totalMerged, m.totalProfit, m.mergeCount
}

// Results 获取结果通道 (用于监控)
func (m *Manager) Results() <-chan Result {
	return m.resultCh
}

// ============================================================================
// Worker 协程
// ============================================================================

// worker 处理 merge 请求的工作协程
func (m *Manager) worker(ctx context.Context) {
	for {
		select {
		case req := <-m.requestCh:
			// 速率限制: 确保两次 merge 之间有最小间隔
			m.mu.Lock()
			lastMerge := m.lastMergeAt
			m.mu.Unlock()

			if elapsed := time.Since(lastMerge); elapsed < minMergeInterval {
				time.Sleep(minMergeInterval - elapsed)
			}

			result := m.executeMerge(ctx, req.Size)
			select {
			case m.resultCh <- result:
			default:
				logger.Warn("[merge] result channel full")
			}
		case <-m.closeCh:
			return
		case <-ctx.Done():
			return
		}
	}
}

// resultHandler 处理 merge 结果的协程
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

// ============================================================================
// Merge 执行
// ============================================================================

// executeMerge 执行实际的链上 merge 操作
//
// 流程:
//  1. 检查 SDK 和 token IDs 是否有效
//  2. 查询链上 UP/DOWN token 余额
//  3. 计算实际可 merge 数量 = min(请求数量, UP余额, DOWN余额)
//  4. 调用链上 merge 合约
//  5. 返回结果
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
	actualSize := min(size, upSize, downSize)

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

// ============================================================================
// 结果处理
// ============================================================================

// handleResult 处理 merge 结果
//
// 成功时: 更新统计数据，减少仓位
// 失败时: 丢弃失败的请求 (不重试，避免死循环)
func (m *Manager) handleResult(result Result) {
	// 失败时不再将 size 加回 pendingSize，避免死循环
	// 下次成交时会重新计算可 merge 的数量
	if result.Err != nil {
		logger.Warn("[merge] merge failed, discarding",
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

	// 减少仓位 (UP 和 DOWN 各减少 result.Size)
	m.position.ReduceBoth(result.Size)
}

// calcProfit 计算 merge 利润
//
// 利润 = 收入 - 成本 = size - (upAvg + downAvg) * size
// 当 upAvg + downAvg < 1.0 时，merge 有利润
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

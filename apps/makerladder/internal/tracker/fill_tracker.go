package tracker

import (
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/polymarket/go-sdk/internal/websocket"
	"github.com/shopspring/decimal"
)

// 常量定义
const (
	// pendingTradeExpiry 待处理 Trade 的过期时间
	// 如果 PLACEMENT 在此时间内未到达，丢弃该 Trade
	pendingTradeExpiry = 30 * time.Second

	// pendingTradeCheckInterval 检查待处理 Trade 的间隔
	pendingTradeCheckInterval = 5 * time.Second
)

// FillTracker 成交追踪器
// 负责合并 Maker/Taker 成交数据，提供统一的 Fill 结构
//
// 核心逻辑：
//   - Maker 成交: 从 Order UPDATE 获取准确的 price 和 size_matched
//   - Taker 成交: 从 Trade MATCHED 获取数据
//   - 通过 processedTrades 防止重复处理
//   - 通过 pendingTrades 处理 PLACEMENT 延迟场景
type FillTracker struct {
	mu sync.Mutex

	// orderFilled 记录每个订单已处理的累计成交量
	// 用于计算本次成交的增量 (新 size_matched - 旧 size_matched)
	// 使用 decimal.Decimal 保留完整精度
	orderFilled map[string]decimal.Decimal

	// processedTrades 已处理的 trade ID，防止重复
	processedTrades map[string]struct{}

	// pendingTrades 待处理的 Trade 消息
	// 当 Trade MATCHED 先于 Order PLACEMENT 到达时暂存
	// key: taker_order_id, value: Trade 消息列表
	pendingTrades map[string][]*pendingTradeEntry

	// tokenOutcomes token ID 到 outcome 的映射
	// 在初始化时设置，用于从 AssetID 转换为 "UP"/"DOWN"
	// 注意：Reset() 不会清理此映射，需要通过 SetTokenOutcomes 重新设置
	tokenOutcomes map[string]string

	// onFill 成交回调 (MATCHED 事件)
	onFill FillCallback

	// onMined 上链回调 (MINED 事件，用于更新 mined 仓位)
	onMined MinedCallback

	// onOrderEvent 订单事件回调 (用于通知 OrderManager)
	onOrderEvent OrderEventCallback

	// stopChan 停止信号
	stopChan chan struct{}
	stopOnce sync.Once

	logger *slog.Logger
}

// pendingTradeEntry 待处理的 Trade 条目
type pendingTradeEntry struct {
	msg       *websocket.TradeMessage
	timestamp time.Time
}

// NewFillTracker 创建成交追踪器
func NewFillTracker(logger *slog.Logger) *FillTracker {
	if logger == nil {
		logger = slog.Default()
	}
	t := &FillTracker{
		orderFilled:     make(map[string]decimal.Decimal),
		processedTrades: make(map[string]struct{}),
		pendingTrades:   make(map[string][]*pendingTradeEntry),
		tokenOutcomes:   make(map[string]string),
		stopChan:        make(chan struct{}),
		logger:          logger,
	}

	// 启动待处理 Trade 清理协程
	go t.cleanupPendingTrades()

	return t
}

// SetTokenOutcomes 设置 token ID 到 outcome 的映射
func (t *FillTracker) SetTokenOutcomes(upTokenID, downTokenID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.tokenOutcomes[upTokenID] = "UP"
	t.tokenOutcomes[downTokenID] = "DOWN"
}

// SetOnFill 设置成交回调
func (t *FillTracker) SetOnFill(callback FillCallback) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onFill = callback
}

// SetOnMined 设置上链回调
func (t *FillTracker) SetOnMined(callback MinedCallback) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onMined = callback
}

// SetOnOrderEvent 设置订单事件回调
func (t *FillTracker) SetOnOrderEvent(callback OrderEventCallback) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onOrderEvent = callback
}

// RegisterTakerOrder 预注册订单 ID 并处理已存在的 pending trades
//
// 用于在下单后立即注册订单 ID，解决 Taker 成交没有 PLACEMENT 消息的问题。
// 下单时无法确定订单最终是 Maker 还是 Taker，所以所有对冲单都预注册。
//
// 关键点：
//   - Maker 订单：有 PLACEMENT 消息，预注册是多余但无害的
//   - Taker 订单：没有 PLACEMENT 消息，必须通过预注册来识别
//
// 如果 Trade MATCHED 先于预注册到达，trade 会进入 pendingTrades。
// 此函数会检查并处理这些 pending trades。
func (t *FillTracker) RegisterTakerOrder(orderID string) {
	if orderID == "" {
		return
	}

	var pendingFills []Fill
	var fillCallback FillCallback

	func() {
		t.mu.Lock()
		defer t.mu.Unlock()

		// 已注册则跳过（pendingTrades 必定已处理）
		if _, exists := t.orderFilled[orderID]; exists {
			return
		}

		// 首次注册
		t.orderFilled[orderID] = decimal.Zero

		// 检查并处理 pendingTrades（竞态场景：Trade MATCHED 先于此函数到达）
		if pending, exists := t.pendingTrades[orderID]; exists {
			t.logger.Info("[tracker] processing pending trades (race condition)",
				"order_id", orderID, "count", len(pending))

			fillCallback = t.onFill
			for _, entry := range pending {
				if fill := t.processPendingTakerTrade(entry.msg); fill != nil {
					pendingFills = append(pendingFills, *fill)
				}
			}
			delete(t.pendingTrades, orderID)
		}
	}()

	// 在锁外执行回调
	if fillCallback != nil {
		for _, fill := range pendingFills {
			fillCallback(fill)
		}
	}
}

// HandleOrderMessage 处理 Order 消息
// 根据消息类型分发到对应处理函数
func (t *FillTracker) HandleOrderMessage(msg *websocket.OrderMessage) {
	if msg == nil {
		return
	}

	switch msg.Type {
	case websocket.OrderActionPlacement:
		t.handleOrderPlacement(msg)
	case websocket.OrderActionUpdate:
		t.handleOrderUpdate(msg)
	case websocket.OrderActionCancellation:
		t.handleOrderCancellation(msg)
	}
}

// HandleTradeMessage 处理 Trade 消息
// 处理 MATCHED 和 MINED 状态
func (t *FillTracker) HandleTradeMessage(msg *websocket.TradeMessage) {
	if msg == nil {
		return
	}

	switch msg.Status {
	case websocket.TradeStatusMatched:
		t.handleTradeMatched(msg)
	case websocket.TradeStatusMined:
		t.handleTradeMined(msg)
	}
}

// handleOrderPlacement 处理订单创建事件
func (t *FillTracker) handleOrderPlacement(msg *websocket.OrderMessage) {
	// 收集需要在锁外执行的回调和数据
	var orderCallback OrderEventCallback
	var originalSize, sizeMatched int64
	var pendingFills []Fill
	var fillCallback FillCallback

	func() {
		t.mu.Lock()
		defer t.mu.Unlock()

		// 初始化订单的已成交量为 0
		t.orderFilled[msg.ID] = decimal.Zero

		// 准备 OrderManager 回调数据
		if t.onOrderEvent != nil {
			orderCallback = t.onOrderEvent
			originalSize = parseSize(msg.OriginalSize).IntPart()
			sizeMatched = parseSize(msg.SizeMatched).IntPart()
		}

		// 检查是否有待处理的 Taker Trade
		// 场景：Trade MATCHED 先于 Order PLACEMENT 到达
		if pending, exists := t.pendingTrades[msg.ID]; exists {
			fillCallback = t.onFill
			for _, entry := range pending {
				if fill := t.processPendingTakerTrade(entry.msg); fill != nil {
					pendingFills = append(pendingFills, *fill)
				}
			}
			delete(t.pendingTrades, msg.ID)
		}

		t.logger.Debug("[tracker] order placement",
			"order_id", msg.ID,
			"side", msg.Side,
			"price", msg.Price,
			"original_size", msg.OriginalSize,
			"pending_trades_processed", len(pendingFills),
		)
	}()

	// 在锁外执行回调，避免死锁
	if orderCallback != nil {
		orderCallback(msg.ID, "PLACEMENT", originalSize, sizeMatched)
	}

	for _, fill := range pendingFills {
		if fillCallback != nil {
			fillCallback(fill)
		}
	}
}

// handleOrderUpdate 处理订单更新事件 (Maker 成交)
// 注意：size_matched 是累计成交量，需要计算增量
func (t *FillTracker) handleOrderUpdate(msg *websocket.OrderMessage) {
	// 收集需要在锁外执行的回调和数据
	var orderCallback OrderEventCallback
	var originalSize, sizeMatched int64
	var fill *Fill
	var fillCallback FillCallback

	func() {
		t.mu.Lock()
		defer t.mu.Unlock()

		// 解析累计成交量
		newMatched := parseSize(msg.SizeMatched)
		prevMatched, exists := t.orderFilled[msg.ID]
		if !exists {
			prevMatched = decimal.Zero
		}

		// 准备 OrderManager 回调数据
		if t.onOrderEvent != nil {
			orderCallback = t.onOrderEvent
			originalSize = parseSize(msg.OriginalSize).IntPart()
			sizeMatched = newMatched.IntPart()
		}

		// 检查是否有新成交
		if newMatched.LessThanOrEqual(prevMatched) {
			return
		}

		// 计算本次成交增量
		delta := newMatched.Sub(prevMatched)
		t.orderFilled[msg.ID] = newMatched

		// 解析 outcome
		outcome := t.resolveOutcome(msg.AssetID, msg.Outcome)
		if outcome == "" {
			t.logger.Warn("[tracker] unknown outcome for order update",
				"order_id", msg.ID,
				"asset_id", msg.AssetID,
				"outcome", msg.Outcome,
			)
			return
		}

		// 创建 Fill
		fill = &Fill{
			ID:        msg.ID,
			OrderID:   msg.ID,
			Outcome:   outcome,
			Side:      string(msg.Side),
			Price:     parsePrice(msg.Price),
			Size:      delta,
			IsMaker:   true,
			Timestamp: parseTimestamp(msg.Timestamp),
		}
		fillCallback = t.onFill

		// 标记关联的 trades 为已处理，防止 Taker 逻辑重复处理
		for _, tradeID := range msg.AssociateTrades {
			t.processedTrades[tradeID] = struct{}{}
		}

		t.logger.Debug("[tracker] maker fill",
			"order_id", msg.ID,
			"outcome", outcome,
			"side", msg.Side,
			"price", fill.Price,
			"size", delta,
			"total_matched", newMatched,
		)
	}()

	// 在锁外执行回调，避免死锁
	if orderCallback != nil {
		orderCallback(msg.ID, "UPDATE", originalSize, sizeMatched)
	}

	if fill != nil && fillCallback != nil {
		fillCallback(*fill)
	}
}

// handleOrderCancellation 处理订单取消事件
func (t *FillTracker) handleOrderCancellation(msg *websocket.OrderMessage) {
	var orderCallback OrderEventCallback

	func() {
		t.mu.Lock()
		defer t.mu.Unlock()

		// 清理订单记录
		delete(t.orderFilled, msg.ID)

		// 清理该订单的待处理 Trades
		delete(t.pendingTrades, msg.ID)

		// 准备回调
		if t.onOrderEvent != nil {
			orderCallback = t.onOrderEvent
		}

		t.logger.Debug("[tracker] order cancellation", "order_id", msg.ID)
	}()

	// 在锁外执行回调
	if orderCallback != nil {
		orderCallback(msg.ID, "CANCELLATION", 0, 0)
	}
}

// handleTradeMatched 处理 Trade MATCHED 事件
//
// Maker/Taker 判断逻辑：
//   - TakerOrderID 在 orderFilled 中 → 我们是 Taker，Trade 数据准确
//   - MakerOrders 中有我们的订单 → 我们是 Maker，忽略（等 Order UPDATE）
//   - 已通过 Order UPDATE 处理 → 跳过
//   - 订单未识别 → 暂存到 pendingTrades，等待 RegisterTakerOrder 或 PLACEMENT
//
// 注意：Taker 订单没有 PLACEMENT 消息，只能通过 RegisterTakerOrder 处理 pendingTrades
func (t *FillTracker) handleTradeMatched(msg *websocket.TradeMessage) {
	var fill *Fill
	var fillCallback FillCallback

	func() {
		t.mu.Lock()
		defer t.mu.Unlock()

		// 1. 已处理检查
		if _, exists := t.processedTrades[msg.ID]; exists {
			t.logger.Debug("[tracker] trade already processed via order update",
				"trade_id", msg.ID,
			)
			return
		}

		// 2. 判断我们是 Taker 还是 Maker
		_, isTaker := t.orderFilled[msg.TakerOrderID]

		if !isTaker {
			// 检查是否是 Maker
			isMaker := false
			for _, makerOrder := range msg.MakerOrders {
				if _, ok := t.orderFilled[makerOrder.OrderID]; ok {
					isMaker = true
					break
				}
			}

			if isMaker {
				// 我们是 Maker，Trade 消息中的 price/size 是对手方视角，不准确
				// 忽略此消息，等待 Order UPDATE 提供准确数据
				t.logger.Debug("[tracker] ignoring maker trade, waiting for order update",
					"trade_id", msg.ID,
				)
				return
			}

			// 既不是 Taker 也不是 Maker
			// 可能是 Order PLACEMENT 延迟，暂存等待后续处理
			t.logger.Debug("[tracker] trade received but order not tracked, storing as pending",
				"trade_id", msg.ID,
				"taker_order_id", msg.TakerOrderID,
			)
			t.pendingTrades[msg.TakerOrderID] = append(
				t.pendingTrades[msg.TakerOrderID],
				&pendingTradeEntry{
					msg:       msg,
					timestamp: time.Now(),
				},
			)
			return
		}

		// 3. 我们是 Taker，Trade 数据准确，直接处理
		t.processedTrades[msg.ID] = struct{}{}

		// 解析 outcome
		outcome := t.resolveOutcome(msg.AssetID, msg.Outcome)
		if outcome == "" {
			t.logger.Warn("[tracker] unknown outcome for trade",
				"trade_id", msg.ID,
				"asset_id", msg.AssetID,
				"outcome", msg.Outcome,
			)
			return
		}

		fill = &Fill{
			ID:        msg.ID,
			TradeID:   msg.ID,
			OrderID:   msg.TakerOrderID,
			Outcome:   outcome,
			Side:      string(msg.Side),
			Price:     parsePrice(msg.Price),
			Size:      parseSize(msg.Size),
			IsMaker:   false,
			Timestamp: parseTimestamp(msg.Timestamp),
		}
		fillCallback = t.onFill

		t.logger.Debug("[tracker] taker fill",
			"trade_id", msg.ID,
			"taker_order_id", msg.TakerOrderID,
			"outcome", outcome,
			"side", msg.Side,
			"price", fill.Price,
			"size", fill.Size,
		)
	}()

	// 在锁外执行回调
	if fill != nil && fillCallback != nil {
		fillCallback(*fill)
	}
}

// processPendingTakerTrade 处理待处理的 Taker Trade（需要持有锁）
func (t *FillTracker) processPendingTakerTrade(msg *websocket.TradeMessage) *Fill {
	// 已处理检查
	if _, exists := t.processedTrades[msg.ID]; exists {
		return nil
	}

	t.processedTrades[msg.ID] = struct{}{}

	outcome := t.resolveOutcome(msg.AssetID, msg.Outcome)
	if outcome == "" {
		t.logger.Warn("[tracker] unknown outcome for pending trade",
			"trade_id", msg.ID,
		)
		return nil
	}

	fill := &Fill{
		ID:        msg.ID,
		TradeID:   msg.ID,
		OrderID:   msg.TakerOrderID,
		Outcome:   outcome,
		Side:      string(msg.Side),
		Price:     parsePrice(msg.Price),
		Size:      parseSize(msg.Size),
		IsMaker:   false,
		Timestamp: parseTimestamp(msg.Timestamp),
	}

	t.logger.Debug("[tracker] processed pending taker fill",
		"trade_id", msg.ID,
		"taker_order_id", msg.TakerOrderID,
		"outcome", outcome,
		"side", msg.Side,
		"price", fill.Price,
		"size", fill.Size,
	)

	return fill
}

// handleTradeMined 处理 Trade MINED 事件
// 当交易上链后触发，用于更新 mined 仓位计数
func (t *FillTracker) handleTradeMined(msg *websocket.TradeMessage) {
	var callback MinedCallback
	var outcome, side string
	var size decimal.Decimal

	func() {
		t.mu.Lock()
		defer t.mu.Unlock()

		// 解析 outcome
		outcome = t.resolveOutcome(msg.AssetID, msg.Outcome)
		if outcome == "" {
			t.logger.Warn("[tracker] unknown outcome for mined trade",
				"trade_id", msg.ID,
				"asset_id", msg.AssetID,
				"outcome", msg.Outcome,
			)
			return
		}

		size = parseSize(msg.Size)
		side = string(msg.Side)
		callback = t.onMined

		t.logger.Debug("[tracker] trade mined",
			"trade_id", msg.ID,
			"outcome", outcome,
			"side", side,
			"size", size,
		)
	}()

	// 在锁外执行回调
	if callback != nil && outcome != "" {
		callback(outcome, side, size)
	}
}

// resolveOutcome 解析 outcome
// 优先使用 tokenOutcomes 映射，其次使用消息中的 outcome 字段
func (t *FillTracker) resolveOutcome(assetID, msgOutcome string) string {
	// 优先从 token 映射获取
	if outcome, ok := t.tokenOutcomes[assetID]; ok {
		return outcome
	}

	// 尝试从消息的 outcome 字段解析
	return normalizeOutcome(msgOutcome)
}

// Reset 重置追踪器状态
// 用于市场切换时
//
// 注意：此方法不会清理 tokenOutcomes 映射
// 如需更新 token 映射，请在 Reset 后调用 SetTokenOutcomes
func (t *FillTracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.orderFilled = make(map[string]decimal.Decimal)
	t.processedTrades = make(map[string]struct{})
	t.pendingTrades = make(map[string][]*pendingTradeEntry)

	t.logger.Debug("[tracker] reset")
}

// ClearTokenOutcomes 清理 token 映射
// 在市场切换时与 Reset 一起使用
func (t *FillTracker) ClearTokenOutcomes() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.tokenOutcomes = make(map[string]string)
}

// Stop 停止追踪器
func (t *FillTracker) Stop() {
	t.stopOnce.Do(func() {
		close(t.stopChan)
	})
}

// cleanupPendingTrades 定期清理过期的待处理 Trade
func (t *FillTracker) cleanupPendingTrades() {
	ticker := time.NewTicker(pendingTradeCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-t.stopChan:
			return
		case <-ticker.C:
			t.doCleanupPendingTrades()
		}
	}
}

// doCleanupPendingTrades 执行清理
func (t *FillTracker) doCleanupPendingTrades() {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	expiredCount := 0

	for orderID, entries := range t.pendingTrades {
		var remaining []*pendingTradeEntry
		for _, entry := range entries {
			if now.Sub(entry.timestamp) < pendingTradeExpiry {
				remaining = append(remaining, entry)
			} else {
				expiredCount++
				t.logger.Warn("[tracker] pending trade expired",
					"trade_id", entry.msg.ID,
					"taker_order_id", orderID,
					"age", now.Sub(entry.timestamp),
				)
			}
		}

		if len(remaining) == 0 {
			delete(t.pendingTrades, orderID)
		} else {
			t.pendingTrades[orderID] = remaining
		}
	}

	if expiredCount > 0 {
		t.logger.Info("[tracker] cleaned up expired pending trades", "count", expiredCount)
	}
}

// parseSize 解析数量字符串为 decimal.Decimal
// 保留完整精度，避免 IntPart() 截断导致的仓位统计错误
func parseSize(s string) decimal.Decimal {
	if s == "" {
		return decimal.Zero
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero
	}
	return d
}

// parsePrice 解析价格字符串为 decimal.Decimal
func parsePrice(s string) decimal.Decimal {
	if s == "" {
		return decimal.Zero
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero
	}
	return d
}

// parseTimestamp 解析时间戳字符串
// 支持秒级 (10位) 和毫秒级 (13位) 时间戳
func parseTimestamp(s string) time.Time {
	if s == "" {
		return time.Now()
	}
	// 尝试解析为 Unix 时间戳
	ts, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Now()
	}

	// 13位 = 毫秒级，10位 = 秒级
	if ts > 9999999999 {
		// 毫秒级时间戳
		return time.UnixMilli(ts)
	}
	return time.Unix(ts, 0)
}

// normalizeOutcome 标准化 outcome 字符串
func normalizeOutcome(outcome string) string {
	upper := strings.ToUpper(strings.TrimSpace(outcome))
	switch upper {
	case "UP", "YES":
		return "UP"
	case "DOWN", "NO":
		return "DOWN"
	default:
		return ""
	}
}

package trade

import (
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/polymarket/go-sdk/internal/websocket"
	"github.com/shopspring/decimal"
)

// FillTracker 成交追踪器
// 负责合并 Maker/Taker 成交数据，提供统一的 Fill 结构
//
// 核心逻辑：
//   - Maker 成交: 从 Order UPDATE 获取准确的 price 和 size_matched
//   - Taker 成交: 从 Trade MATCHED 获取数据
//   - 通过 processedTrades 防止重复处理
type FillTracker struct {
	mu sync.Mutex

	// orderFilled 记录每个订单已处理的累计成交量
	// 用于计算本次成交的增量 (新 size_matched - 旧 size_matched)
	orderFilled map[string]int64

	// processedTrades 已处理的 trade ID，防止重复
	processedTrades map[string]struct{}

	// tokenOutcomes token ID 到 outcome 的映射
	// 在初始化时设置，用于从 AssetID 转换为 "UP"/"DOWN"
	tokenOutcomes map[string]string

	// onFill 成交回调 (MATCHED 事件)
	onFill FillCallback

	// onMined 上链回调 (MINED 事件，用于更新 mined 仓位)
	onMined MinedCallback

	// onOrderEvent 订单事件回调 (用于通知 OrderManager)
	onOrderEvent OrderEventCallback

	logger *slog.Logger
}

// NewFillTracker 创建成交追踪器
func NewFillTracker(logger *slog.Logger) *FillTracker {
	if logger == nil {
		logger = slog.Default()
	}
	return &FillTracker{
		orderFilled:     make(map[string]int64),
		processedTrades: make(map[string]struct{}),
		tokenOutcomes:   make(map[string]string),
		logger:          logger,
	}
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
	t.mu.Lock()
	defer t.mu.Unlock()

	// 初始化订单的已成交量为 0
	t.orderFilled[msg.ID] = 0

	// 通知 OrderManager
	if t.onOrderEvent != nil {
		originalSize := parseSize(msg.OriginalSize)
		sizeMatched := parseSize(msg.SizeMatched)
		t.onOrderEvent(msg.ID, "PLACEMENT", originalSize, sizeMatched)
	}

	t.logger.Debug("[tracker] order placement",
		"order_id", msg.ID,
		"side", msg.Side,
		"price", msg.Price,
		"original_size", msg.OriginalSize,
	)
}

// handleOrderUpdate 处理订单更新事件 (Maker 成交)
// 注意：size_matched 是累计成交量，需要计算增量
func (t *FillTracker) handleOrderUpdate(msg *websocket.OrderMessage) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// 解析累计成交量
	newMatched := parseSize(msg.SizeMatched)
	prevMatched := t.orderFilled[msg.ID]

	// 通知 OrderManager (无论是否有新成交)
	if t.onOrderEvent != nil {
		originalSize := parseSize(msg.OriginalSize)
		t.onOrderEvent(msg.ID, "UPDATE", originalSize, newMatched)
	}

	// 检查是否有新成交
	if newMatched <= prevMatched {
		return
	}

	// 计算本次成交增量
	delta := newMatched - prevMatched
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
	fill := Fill{
		ID:        msg.ID,
		OrderID:   msg.ID,
		Outcome:   outcome,
		Side:      string(msg.Side),
		Price:     parsePrice(msg.Price),
		Size:      delta,
		IsMaker:   true,
		Timestamp: parseTimestamp(msg.Timestamp),
	}

	// 标记关联的 trades 为已处理，防止 Taker 逻辑重复处理
	for _, tradeID := range msg.AssociateTrades {
		t.processedTrades[tradeID] = struct{}{}
	}

	t.logger.Info("[tracker] maker fill",
		"order_id", msg.ID,
		"outcome", outcome,
		"side", msg.Side,
		"price", fill.Price,
		"size", delta,
		"total_matched", newMatched,
	)

	// 触发回调 (在锁外执行以避免死锁)
	callback := t.onFill
	t.mu.Unlock()
	if callback != nil {
		callback(fill)
	}
	t.mu.Lock()
}

// handleOrderCancellation 处理订单取消事件
func (t *FillTracker) handleOrderCancellation(msg *websocket.OrderMessage) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// 清理订单记录
	delete(t.orderFilled, msg.ID)

	// 通知 OrderManager
	if t.onOrderEvent != nil {
		t.onOrderEvent(msg.ID, "CANCELLATION", 0, 0)
	}

	t.logger.Debug("[tracker] order cancellation", "order_id", msg.ID)
}

// handleTradeMatched 处理 Trade MATCHED 事件
//
// 判断 Maker/Taker 的逻辑：
//   - 如果 TakerOrderID 在 orderFilled 中 → 我们是 Taker，Trade 数据准确
//   - 如果 MakerOrders 中有我们的订单 → 我们是 Maker，忽略（等 Order UPDATE）
//   - 如果已通过 Order UPDATE 处理 → 跳过
func (t *FillTracker) handleTradeMatched(msg *websocket.TradeMessage) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// 如果已通过 Order UPDATE 处理，跳过
	if _, exists := t.processedTrades[msg.ID]; exists {
		t.logger.Debug("[tracker] trade already processed via order update",
			"trade_id", msg.ID,
		)
		return
	}

	// 判断我们是 Taker 还是 Maker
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
			// 我们是 Maker，但 Trade 消息中的 price/size 是对手方视角，不准确
			// 忽略这条消息，等待 Order UPDATE 提供准确数据
			t.logger.Debug("[tracker] ignoring maker trade, waiting for order update",
				"trade_id", msg.ID,
			)
			return
		}

		// 既不是 Taker 也不是 Maker？
		// 可能是 Order PLACEMENT 延迟，暂存等待后续处理
		t.logger.Warn("[tracker] trade received but order not tracked, may be delayed PLACEMENT",
			"trade_id", msg.ID,
			"taker_order_id", msg.TakerOrderID,
		)
		// 暂时不处理，等 Order UPDATE 到达时会通过 AssociateTrades 标记处理
		return
	}

	// 我们是 Taker，Trade 数据准确，直接处理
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

	fill := Fill{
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

	t.logger.Info("[tracker] taker fill",
		"trade_id", msg.ID,
		"taker_order_id", msg.TakerOrderID,
		"outcome", outcome,
		"side", msg.Side,
		"price", fill.Price,
		"size", fill.Size,
	)

	// 触发回调 (在锁外执行以避免死锁)
	callback := t.onFill
	t.mu.Unlock()
	if callback != nil {
		callback(fill)
	}
	t.mu.Lock()
}

// handleTradeMined 处理 Trade MINED 事件
// 当交易上链后触发，用于更新 mined 仓位计数
func (t *FillTracker) handleTradeMined(msg *websocket.TradeMessage) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// 解析 outcome
	outcome := t.resolveOutcome(msg.AssetID, msg.Outcome)
	if outcome == "" {
		t.logger.Warn("[tracker] unknown outcome for mined trade",
			"trade_id", msg.ID,
			"asset_id", msg.AssetID,
			"outcome", msg.Outcome,
		)
		return
	}

	size := parseSize(msg.Size)
	side := string(msg.Side)

	t.logger.Debug("[tracker] trade mined",
		"trade_id", msg.ID,
		"outcome", outcome,
		"side", side,
		"size", size,
	)

	// 触发回调 (在锁外执行以避免死锁)
	callback := t.onMined
	t.mu.Unlock()
	if callback != nil {
		callback(outcome, side, size)
	}
	t.mu.Lock()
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
func (t *FillTracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.orderFilled = make(map[string]int64)
	t.processedTrades = make(map[string]struct{})

	t.logger.Debug("[tracker] reset")
}

// parseSize 解析数量字符串为 int64
func parseSize(s string) int64 {
	if s == "" {
		return 0
	}
	// 尝试解析为浮点数再转整数
	d, err := decimal.NewFromString(s)
	if err != nil {
		return 0
	}
	return d.IntPart()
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
func parseTimestamp(s string) time.Time {
	if s == "" {
		return time.Now()
	}
	// 尝试解析为 Unix 时间戳 (秒)
	ts, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Now()
	}
	return time.Unix(ts, 0)
}

// normalizeOutcome 标准化 outcome 字符串
func normalizeOutcome(outcome string) string {
	upper := strings.ToUpper(outcome)
	switch upper {
	case "UP", "YES":
		return "UP"
	case "DOWN", "NO":
		return "DOWN"
	default:
		return ""
	}
}

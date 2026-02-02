package strategy

import (
	"testing"
	"time"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/pricing"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/shopspring/decimal"
)

// ============================================================================
// Test: hedgeParams - 对冲参数计算
// ============================================================================

func TestHedgeParams(t *testing.T) {
	tests := []struct {
		name           string
		upSize         int64
		downSize       int64
		upAvg          decimal.Decimal
		downAvg        decimal.Decimal
		wantOutcome    string
		wantTokenID    string // "up" or "down"
		wantEntryPrice decimal.Decimal
		wantSize       int64
	}{
		{
			name:           "net>0 (多UP) → 买DOWN",
			upSize:         100,
			downSize:       60,
			upAvg:          decimal.NewFromFloat(0.32),
			downAvg:        decimal.NewFromFloat(0.30),
			wantOutcome:    "DOWN",
			wantTokenID:    "down",
			wantEntryPrice: decimal.NewFromFloat(0.32),
			wantSize:       40,
		},
		{
			name:           "net<0 (多DOWN) → 买UP",
			upSize:         30,
			downSize:       80,
			upAvg:          decimal.NewFromFloat(0.30),
			downAvg:        decimal.NewFromFloat(0.31),
			wantOutcome:    "UP",
			wantTokenID:    "up",
			wantEntryPrice: decimal.NewFromFloat(0.31),
			wantSize:       50,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pos := position.NewTracker()
			if tt.upSize > 0 {
				pos.ApplyTrade("UP", "BUY", decimal.NewFromInt(tt.upSize), tt.upAvg)
			}
			if tt.downSize > 0 {
				pos.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(tt.downSize), tt.downAvg)
			}

			market := &types.MarketInfo{
				UpTokenID:   "up-token-123",
				DownTokenID: "down-token-456",
			}

			h := &HedgeManager{
				cfg:      &config.HedgeConfig{MaxTotalCost: 0.94},
				market:   market,
				position: pos,
			}

			net := pos.GetNetPosition()
			if net.IsZero() {
				t.Skip("net position is 0")
				return
			}

			// Convert to int64 for hedgeParams (matches boundary conversion in CheckAndHedge)
			netInt := net.Round(0).IntPart()
			tokenID, outcome, entryPrice, size := h.hedgeParams(netInt)

			if outcome != tt.wantOutcome {
				t.Errorf("outcome = %s, want %s", outcome, tt.wantOutcome)
			}

			wantToken := market.DownTokenID
			if tt.wantTokenID == "up" {
				wantToken = market.UpTokenID
			}
			if tokenID != wantToken {
				t.Errorf("tokenID = %s, want %s", tokenID, wantToken)
			}

			if !entryPrice.Equal(tt.wantEntryPrice) {
				t.Errorf("entryPrice = %s, want %s", entryPrice, tt.wantEntryPrice)
			}

			if size != tt.wantSize {
				t.Errorf("size = %d, want %d", size, tt.wantSize)
			}
		})
	}
}

// ============================================================================
// Test: calculateMaxHedgePrice - 最大对冲价格计算
// ============================================================================

func TestCalculateMaxHedgePrice(t *testing.T) {
	tests := []struct {
		name         string
		maxTotalCost float64
		entryPrice   float64
		wantMaxPrice float64
	}{
		{
			name:         "常规场景",
			maxTotalCost: 0.99,
			entryPrice:   0.25,
			wantMaxPrice: 0.74,
		},
		{
			name:         "高入场价",
			maxTotalCost: 0.99,
			entryPrice:   0.50,
			wantMaxPrice: 0.49,
		},
		{
			name:         "向下取整",
			maxTotalCost: 0.99,
			entryPrice:   0.246,
			wantMaxPrice: 0.74, // 0.744 向下取整到 0.74
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &HedgeManager{
				cfg: &config.HedgeConfig{MaxTotalCost: tt.maxTotalCost},
			}

			maxPrice := h.calculateMaxHedgePrice(decimal.NewFromFloat(tt.entryPrice))
			want := decimal.NewFromFloat(tt.wantMaxPrice)

			if !maxPrice.Equal(want) {
				t.Errorf("maxPrice = %s, want %s", maxPrice, want)
			}
		})
	}
}

// ============================================================================
// Test: NewHedgeManager - 构造函数和缓存初始化
// ============================================================================

func TestNewHedgeManager(t *testing.T) {
	cfg := &config.HedgeConfig{
		MaxTotalCost: 0.99,
		ProfitRatio:  0.4,
		ProgressWeights: config.ProgressWeightsConfig{
			Time:      0.4,
			Exposure:  0.3,
			Timeout:   0.4,
			Deviation: 0.5,
		},
		TimeoutFactor: config.TimeoutFactorConfig{
			Threshold:   "3m",
			MaxOvertime: "5m",
		},
		DeviationFactor: config.DeviationFactorConfig{
			Threshold:    0.15,
			MaxDeviation: 0.50,
		},
	}

	gridCfg := &config.GridConfig{
		LadderLevels: []config.LadderLevel{
			{Price: 0.30, Size: 5},
			{Price: 0.26, Size: 7},
			{Price: 0.22, Size: 11},
		},
	}

	market := &types.MarketInfo{
		UpTokenID:   "up-token",
		DownTokenID: "down-token",
	}

	h := NewHedgeManager(
		cfg, gridCfg, market,
		nil, nil, nil, nil,
		2*time.Minute,
		"funder-address",
	)

	// 验证基本字段初始化
	if h.cfg != cfg {
		t.Error("cfg not initialized")
	}
	if h.gridCfg != gridCfg {
		t.Error("gridCfg not initialized")
	}
	if h.market != market {
		t.Error("market not initialized")
	}
	if h.closeWindow != 2*time.Minute {
		t.Error("closeWindow not initialized")
	}
	if h.funder != "funder-address" {
		t.Error("funder not initialized")
	}

	// 验证缓存值已初始化
	if h.singleSideGridSize != 23 { // 5+7+11=23
		t.Errorf("singleSideGridSize = %d, want 23", h.singleSideGridSize)
	}

	// 验证 progressConfig 已初始化且配置正确
	if h.progressConfig.Weights.Time != 0.4 {
		t.Errorf("progressConfig.Weights.Time = %f, want 0.4", h.progressConfig.Weights.Time)
	}
	if h.progressConfig.TimeoutFactor.Threshold != 3*time.Minute {
		t.Errorf("progressConfig.TimeoutFactor.Threshold = %v, want 3m", h.progressConfig.TimeoutFactor.Threshold)
	}
}

// ============================================================================
// Test: NewHedgeManager panic on invalid config
// ============================================================================

func TestNewHedgeManager_PanicOnInvalidConfig(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("NewHedgeManager should panic on invalid config")
		}
	}()

	cfg := &config.HedgeConfig{
		MaxTotalCost: 0.99,
		TimeoutFactor: config.TimeoutFactorConfig{
			Threshold:   "invalid-duration", // 无效的时间格式
			MaxOvertime: "5m",
		},
	}

	gridCfg := &config.GridConfig{}
	market := &types.MarketInfo{}

	// 应该 panic
	NewHedgeManager(cfg, gridCfg, market, nil, nil, nil, nil, 0, "")
}

// ============================================================================
// Test: getHedgeDuration - 对冲持续时间计算
// ============================================================================

func TestGetHedgeDuration(t *testing.T) {
	h := &HedgeManager{}

	// 首次调用，应该设置时间并返回 0
	duration1 := h.getHedgeDuration()
	if duration1 != 0 {
		t.Errorf("first call should return 0, got %v", duration1)
	}
	if h.lastHedgeTime.IsZero() {
		t.Error("lastHedgeTime should be set after first call")
	}

	// 等待一段时间
	time.Sleep(10 * time.Millisecond)

	// 第二次调用，应该返回持续时间
	duration2 := h.getHedgeDuration()
	if duration2 <= 0 {
		t.Errorf("second call should return positive duration, got %v", duration2)
	}
	if duration2 < 10*time.Millisecond {
		t.Errorf("duration should be >= 10ms, got %v", duration2)
	}
}

// ============================================================================
// Test: OnHedgeFill - 对冲成交回调
// ============================================================================

func TestOnHedgeFill(t *testing.T) {
	h := &HedgeManager{}

	// 设置初始时间
	h.lastHedgeTime = time.Now()
	if h.lastHedgeTime.IsZero() {
		t.Error("failed to set initial time")
	}

	// 调用 OnHedgeFill
	h.OnHedgeFill()

	// 验证时间已重置
	if !h.lastHedgeTime.IsZero() {
		t.Error("OnHedgeFill should reset lastHedgeTime to zero")
	}

	// 验证 getHedgeDuration 重新开始计时
	duration := h.getHedgeDuration()
	if duration != 0 {
		t.Errorf("after reset, first getHedgeDuration should return 0, got %v", duration)
	}
}

// ============================================================================
// Test: calculateSingleSideGridSize - 网格总量计算
// ============================================================================

func TestCalculateSingleSideGridSize(t *testing.T) {
	tests := []struct {
		name      string
		levels    []config.LadderLevel
		wantTotal int64
	}{
		{
			name: "标准网格",
			levels: []config.LadderLevel{
				{Price: 0.30, Size: 5},
				{Price: 0.26, Size: 7},
				{Price: 0.22, Size: 11},
				{Price: 0.18, Size: 17},
			},
			wantTotal: 40, // 5+7+11+17
		},
		{
			name: "单档网格",
			levels: []config.LadderLevel{
				{Price: 0.50, Size: 100},
			},
			wantTotal: 100,
		},
		{
			name:      "空网格",
			levels:    []config.LadderLevel{},
			wantTotal: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &HedgeManager{
				gridCfg: &config.GridConfig{
					LadderLevels: tt.levels,
				},
			}

			total := h.calculateSingleSideGridSize()
			if total != tt.wantTotal {
				t.Errorf("calculateSingleSideGridSize() = %d, want %d", total, tt.wantTotal)
			}
		})
	}
}

// ============================================================================
// Test: levelsToOrders - 档位转换为订单
// ============================================================================

func TestLevelsToOrders(t *testing.T) {
	market := &types.MarketInfo{
		UpTokenID:   "up-token-123",
		DownTokenID: "down-token-456",
	}

	h := &HedgeManager{
		market: market,
	}

	levels := pricing.OrderLevels{
		{Price: decimal.NewFromFloat(0.50), Size: 10},
		{Price: decimal.NewFromFloat(0.45), Size: 15},
		{Price: decimal.NewFromFloat(0.40), Size: 20},
	}

	// 测试转换为 DOWN token 订单
	orders := h.levelsToOrders(levels, market.DownTokenID)

	if len(orders) != 3 {
		t.Fatalf("expected 3 orders, got %d", len(orders))
	}

	// 验证第一个订单
	if orders[0].TokenID != market.DownTokenID {
		t.Errorf("orders[0].TokenID = %s, want %s", orders[0].TokenID, market.DownTokenID)
	}
	if !orders[0].Price.Equal(decimal.NewFromFloat(0.50)) {
		t.Errorf("orders[0].Price = %s, want 0.50", orders[0].Price)
	}
	if !orders[0].Size.Equal(decimal.NewFromInt(10)) {
		t.Errorf("orders[0].Size = %s, want 10", orders[0].Size)
	}
	if orders[0].Side != "BUY" {
		t.Errorf("orders[0].Side = %s, want BUY", orders[0].Side)
	}

	// 验证第二个订单
	if !orders[1].Price.Equal(decimal.NewFromFloat(0.45)) {
		t.Errorf("orders[1].Price = %s, want 0.45", orders[1].Price)
	}
	if !orders[1].Size.Equal(decimal.NewFromInt(15)) {
		t.Errorf("orders[1].Size = %s, want 15", orders[1].Size)
	}

	// 验证第三个订单
	if !orders[2].Price.Equal(decimal.NewFromFloat(0.40)) {
		t.Errorf("orders[2].Price = %s, want 0.40", orders[2].Price)
	}
	if !orders[2].Size.Equal(decimal.NewFromInt(20)) {
		t.Errorf("orders[2].Size = %s, want 20", orders[2].Size)
	}
}

// ============================================================================
// Test: buildProgressConfig - 配置构建
// ============================================================================

func TestBuildProgressConfig(t *testing.T) {
	tests := []struct {
		name    string
		cfg     *config.HedgeConfig
		wantErr bool
	}{
		{
			name: "有效配置",
			cfg: &config.HedgeConfig{
				ProgressWeights: config.ProgressWeightsConfig{
					Time:      0.4,
					Exposure:  0.3,
					Timeout:   0.4,
					Deviation: 0.5,
				},
				TimeoutFactor: config.TimeoutFactorConfig{
					Threshold:   "3m",
					MaxOvertime: "5m",
				},
				DeviationFactor: config.DeviationFactorConfig{
					Threshold:    0.15,
					MaxDeviation: 0.50,
				},
			},
			wantErr: false,
		},
		{
			name: "无效的 threshold 格式",
			cfg: &config.HedgeConfig{
				TimeoutFactor: config.TimeoutFactorConfig{
					Threshold:   "invalid",
					MaxOvertime: "5m",
				},
			},
			wantErr: true,
		},
		{
			name: "无效的 max_overtime 格式",
			cfg: &config.HedgeConfig{
				TimeoutFactor: config.TimeoutFactorConfig{
					Threshold:   "3m",
					MaxOvertime: "invalid",
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &HedgeManager{
				cfg: tt.cfg,
			}

			progressCfg, err := h.buildProgressConfig()

			if tt.wantErr {
				if err == nil {
					t.Error("buildProgressConfig() should return error")
				}
				return
			}

			if err != nil {
				t.Errorf("buildProgressConfig() unexpected error: %v", err)
			}

			// 验证配置正确解析
			if tt.cfg.ProgressWeights.Time != 0 {
				if progressCfg.Weights.Time != tt.cfg.ProgressWeights.Time {
					t.Errorf("Weights.Time = %f, want %f",
						progressCfg.Weights.Time, tt.cfg.ProgressWeights.Time)
				}
			}

			if tt.cfg.TimeoutFactor.Threshold != "" && tt.cfg.TimeoutFactor.Threshold != "invalid" {
				expected, _ := time.ParseDuration(tt.cfg.TimeoutFactor.Threshold)
				if progressCfg.TimeoutFactor.Threshold != expected {
					t.Errorf("TimeoutFactor.Threshold = %v, want %v",
						progressCfg.TimeoutFactor.Threshold, expected)
				}
			}
		})
	}
}

// ============================================================================
// Test: calculateHedgeProgress - Progress 计算（集成测试）
// ============================================================================

func TestCalculateHedgeProgress(t *testing.T) {
	// 创建一个完整配置的 HedgeManager
	cfg := &config.HedgeConfig{
		ProgressWeights: config.ProgressWeightsConfig{
			Time:      0.25,
			Exposure:  0.25,
			Timeout:   0.25,
			Deviation: 0.25,
		},
		TimeoutFactor: config.TimeoutFactorConfig{
			Threshold:   "3m",
			MaxOvertime: "5m",
		},
		DeviationFactor: config.DeviationFactorConfig{
			Threshold:    0.15,
			MaxDeviation: 0.50,
		},
	}

	gridCfg := &config.GridConfig{
		LadderLevels: []config.LadderLevel{
			{Size: 10},
			{Size: 15},
			{Size: 20},
		},
	}

	h := NewHedgeManager(
		cfg, gridCfg, &types.MarketInfo{},
		nil, nil, nil, nil,
		2*time.Minute,
		"",
	)

	// 测试场景：市场进行到一半，有中等敞口
	remaining := 7*time.Minute + 30*time.Second
	total := 15 * time.Minute
	net := int64(25) // 约一半网格总量 (45/2)
	hedgeDuration := 1 * time.Minute
	targetPrice := decimal.NewFromFloat(0.40)
	marketPrice := decimal.NewFromFloat(0.45)

	progress := h.calculateHedgeProgress(
		net, hedgeDuration, targetPrice, marketPrice,
		remaining, total,
	)

	// Progress 应该在 0-1 之间
	if progress < 0 || progress > 1 {
		t.Errorf("progress = %f, want in range [0, 1]", progress)
	}

	// 由于是中期、中等敞口，progress 应该在中等水平 (0.3-0.7)
	if progress < 0.2 || progress > 0.8 {
		t.Logf("Warning: progress = %f, expected moderate value (0.3-0.7)", progress)
	}
}

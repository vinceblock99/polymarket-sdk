package config

// ============================================================================
// 根配置
// ============================================================================

// Config makerladder 根配置
type Config struct {
	Account  AccountConfig  // 账户配置
	Strategy StrategyConfig // 策略配置
}

// ============================================================================
// 账户配置
// ============================================================================

// AccountConfig 账户凭证配置
type AccountConfig struct {
	// PrivateKey 钱包私钥 (可通过环境变量 POLYMARKET_PRIVATE_KEY 覆盖)
	PrivateKey string `yaml:"private_key" json:"private_key"`

	// SignatureType 签名类型:
	//   0 = EOA (不通过 Proxy)
	//   1 = Magic/Email
	//   2 = Browser Wallet (MetaMask 等)
	SignatureType int `yaml:"signature_type" json:"signature_type"`

	// Builder Gasless 交易的 relayer 配置 (可选)
	Builder *BuilderConfig `yaml:"builder,omitempty" json:"builder,omitempty"`
}

// BuilderConfig Gasless relayer 配置
type BuilderConfig struct {
	// Address builder 地址 (同时作为 proxy wallet 地址)
	Address string `yaml:"address" json:"address"`

	APIKey     string `yaml:"api_key" json:"api_key"`       // relayer API key
	Secret     string `yaml:"secret" json:"secret"`         // relayer secret
	Passphrase string `yaml:"passphrase" json:"passphrase"` // relayer passphrase
}

// DebugString 返回脱敏后的账户配置信息（用于调试）
func (a *AccountConfig) DebugString() string {
	result := "AccountConfig{\n"
	result += "  PrivateKey: " + maskSecret(a.PrivateKey, 6) + "\n"
	result += "  SignatureType: " + itoa(a.SignatureType) + "\n"
	if a.Builder != nil {
		result += "  Builder: {\n"
		result += "    Address: " + a.Builder.Address + "\n"
		result += "    APIKey: " + maskSecret(a.Builder.APIKey, 4) + "\n"
		result += "    Secret: " + maskSecret(a.Builder.Secret, 4) + "\n"
		result += "    Passphrase: " + maskSecret(a.Builder.Passphrase, 4) + "\n"
		result += "  }\n"
	} else {
		result += "  Builder: nil\n"
	}
	result += "}"
	return result
}

// maskSecret 脱敏敏感信息，保留前后 n 个字符
func maskSecret(s string, n int) string {
	if s == "" {
		return "(empty)"
	}
	if len(s) <= n*2 {
		return "(len=" + itoa(len(s)) + ")"
	}
	return s[:n] + "***" + s[len(s)-n:] + " (len=" + itoa(len(s)) + ")"
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	s := ""
	neg := i < 0
	if neg {
		i = -i
	}
	for i > 0 {
		s = string(rune('0'+i%10)) + s
		i /= 10
	}
	if neg {
		s = "-" + s
	}
	return s
}

// ============================================================================
// 策略配置
// ============================================================================

// StrategyConfig 策略参数配置
type StrategyConfig struct {
	Market    MarketConfig    `yaml:"market"`              // 市场配置
	Grid      GridConfig      `yaml:"grid"`                // 网格配置
	Hedge     HedgeConfig     `yaml:"hedge"`               // 对冲配置
	EndGame   EndGameConfig   `yaml:"endgame"`             // 收盘配置
	Merge     MergeConfig     `yaml:"merge,omitempty"`     // Merge 配置
	Lifecycle LifecycleConfig `yaml:"lifecycle,omitempty"` // 生命周期配置
	System    SystemConfig    `yaml:"system"`              // 系统配置
}

// ============================================================================
// 市场配置
// ============================================================================

// MarketConfig 市场标识配置
type MarketConfig struct {
	// BaseSlug 基准市场 slug (例: "btc-updown-15m-1768747500")
	BaseSlug string `yaml:"base_slug,omitempty"`

	// StepSeconds 市场轮换间隔 (秒)，默认 900 (15分钟)
	StepSeconds int64 `yaml:"step_seconds,omitempty"`
}

// ============================================================================
// 网格配置
// ============================================================================

// GridConfig 开盘网格配置
type GridConfig struct {
	// LadderLevels 网格档位列表 (价格降序，数量升序)
	LadderLevels []LadderLevel `yaml:"ladder_levels"`

	// OpenWindowDuration 开盘窗口时长 (例: "5m")
	OpenWindowDuration string `yaml:"open_window_duration"`

	// InitialSpread 初始价差，范围 (0, 1)
	InitialSpread float64 `yaml:"initial_spread"`
}

// LadderLevel 网格档位 (价格/数量对)
type LadderLevel struct {
	Price float64 `yaml:"price"` // 价格，范围 (0, 1)
	Size  int64   `yaml:"size"`  // 数量，必须 > 0
}

// ============================================================================
// 对冲配置
// ============================================================================

// HedgeConfig 对冲策略配置
type HedgeConfig struct {
	// MaxTotalCost 最大总成本，范围 (0, 1)
	// UP 均价 + DOWN 最高对冲价 <= MaxTotalCost
	MaxTotalCost float64 `yaml:"max_total_cost"`

	// HedgePriceDecay 对冲价格衰减算法: "linear" (线性) 或 "exponential" (指数, k=3)
	HedgePriceDecay string `yaml:"hedge_price_decay"`

	// HedgeRetryInterval 对冲重试间隔 (例: "60s")
	HedgeRetryInterval string `yaml:"hedge_retry_interval"`

	// MaxPositionSize 单边最大持仓，超过则截断对冲数量
	MaxPositionSize int64 `yaml:"max_position_size"`
}

// ============================================================================
// 收盘配置
// ============================================================================

// EndGameConfig 收盘处理配置
type EndGameConfig struct {
	// CloseWindow 收盘窗口时长 (例: "1m")
	CloseWindow string `yaml:"close_window"`

	// PanicSellThreshold 恐慌卖出阈值，范围 (0, 1)
	// 当价格低于此阈值时触发止损卖出
	PanicSellThreshold float64 `yaml:"panic_sell_threshold"`
}

// ============================================================================
// Merge 配置
// ============================================================================

// MergeConfig 批量 merge 配置
type MergeConfig struct {
	// MergeThreshold merge 触发阈值 (shares)
	// 累积达到此数量后触发 merge
	MergeThreshold int64 `yaml:"merge_threshold"`
}

// ============================================================================
// 生命周期配置
// ============================================================================

// LifecycleConfig 市场轮换配置
type LifecycleConfig struct {
	// AutoRotate 是否自动轮换市场
	AutoRotate bool `yaml:"auto_rotate"`

	// RedeemRetry 赎回重试次数
	RedeemRetry int `yaml:"redeem_retry"`
}

// ============================================================================
// 系统配置
// ============================================================================

// SystemConfig 系统级配置
type SystemConfig struct {
	// PollInterval 轮询间隔 (例: "1s")
	PollInterval string `yaml:"poll_interval"`

	// GaslessMerge 是否使用 gasless merge
	GaslessMerge bool `yaml:"gasless_merge"`

	// LogLevel 日志级别 (debug/info/warn/error)
	LogLevel string `yaml:"log_level"`
}

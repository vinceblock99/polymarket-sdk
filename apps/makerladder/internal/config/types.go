package config

// Config is the root configuration for makerladder.
type Config struct {
	Account  AccountConfig
	Strategy StrategyConfig
}

// AccountConfig holds sensitive account credentials.
type AccountConfig struct {
	PrivateKey    string         `yaml:"private_key"`
	SignatureType string         `yaml:"signature_type"`
	Builder       *BuilderConfig `yaml:"builder,omitempty"`
}

// BuilderConfig represents relayer settings for gasless transactions.
type BuilderConfig struct {
	Address    string `yaml:"address"`
	APIKey     string `yaml:"api_key"`
	Secret     string `yaml:"secret"`
	Passphrase string `yaml:"passphrase"`
}

// StrategyConfig holds all strategy parameters.
type StrategyConfig struct {
	Market    MarketConfig    `yaml:"market"`
	Grid      GridConfig      `yaml:"grid"`
	Hedge     HedgeConfig     `yaml:"hedge"`
	EndGame   EndGameConfig   `yaml:"endgame"`
	Merge     MergeConfig     `yaml:"merge,omitempty"`
	Lifecycle LifecycleConfig `yaml:"lifecycle,omitempty"`
	System    SystemConfig    `yaml:"system"`
}

// MarketConfig defines market identifiers.
type MarketConfig struct {
	MarketID    string `yaml:"market_id"`
	UpTokenID   string `yaml:"up_token_id"`
	DownTokenID string `yaml:"down_token_id"`
	ConditionID string `yaml:"condition_id"`
	NegRisk     bool   `yaml:"neg_risk"`

	BaseSlug    string `yaml:"base_slug,omitempty"`
	StepSeconds int64  `yaml:"step_seconds,omitempty"`
}

// GridConfig defines opening grid settings.
type GridConfig struct {
	LadderLevels       []LadderLevel `yaml:"ladder_levels"`
	OpenWindowDuration string        `yaml:"open_window_duration"`
	InitialSpread      float64       `yaml:"initial_spread"`
}

// LadderLevel is a price/size pair for grid orders.
type LadderLevel struct {
	Price float64 `yaml:"price"`
	Size  int64   `yaml:"size"`
}

// HedgeConfig defines hedge settings.
type HedgeConfig struct {
	MaxTotalCost       float64 `yaml:"max_total_cost"`
	HedgePriceDecay    string  `yaml:"hedge_price_decay"`
	HedgeRetryInterval string  `yaml:"hedge_retry_interval"`
	MaxPositionSize    int64   `yaml:"max_position_size"`
}

// EndGameConfig defines endgame settings.
type EndGameConfig struct {
	CloseWindow        string  `yaml:"close_window"`
	PanicSellThreshold float64 `yaml:"panic_sell_threshold"`
}

// MergeConfig defines batch merge settings.
type MergeConfig struct {
	MergeThreshold        int64  `yaml:"merge_threshold"`
	ForceMergeBeforeClose string `yaml:"force_merge_before_close"`
}

// LifecycleConfig defines market rotation settings.
type LifecycleConfig struct {
	AutoRotate        bool   `yaml:"auto_rotate"`
	ResolutionTimeout string `yaml:"resolution_timeout"`
	RedeemRetry       int    `yaml:"redeem_retry"`
}

// SystemConfig defines system-level settings.
type SystemConfig struct {
	PollInterval string `yaml:"poll_interval"`
	GaslessMerge bool   `yaml:"gasless_merge"`
	LogLevel     string `yaml:"log_level"`
}

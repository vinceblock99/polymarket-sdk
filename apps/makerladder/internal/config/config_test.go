package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/polymarket/go-sdk/internal/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ============================================================================
// AccountConfig 测试
// ============================================================================

func TestAccountConfig_Validate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     AccountConfig
		wantErr bool
		errMsg  string
	}{
		{
			name:    "valid EOA",
			cfg:     AccountConfig{PrivateKey: "0x1234567890abcdef", SignatureType: 0},
			wantErr: false,
		},
		{
			name:    "valid PolyProxy",
			cfg:     AccountConfig{PrivateKey: "0x1234567890abcdef", SignatureType: 1},
			wantErr: false,
		},
		{
			name:    "valid GnosisSafe",
			cfg:     AccountConfig{PrivateKey: "0x1234567890abcdef", SignatureType: 2},
			wantErr: false,
		},
		{
			name:    "missing private key",
			cfg:     AccountConfig{PrivateKey: "", SignatureType: 0},
			wantErr: true,
			errMsg:  "private_key is required",
		},
		{
			name:    "whitespace private key",
			cfg:     AccountConfig{PrivateKey: "   ", SignatureType: 0},
			wantErr: true,
			errMsg:  "private_key is required",
		},
		{
			name:    "invalid signature type",
			cfg:     AccountConfig{PrivateKey: "0x1234", SignatureType: 99},
			wantErr: true,
			errMsg:  "unsupported signature_type",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if tt.wantErr {
				assert.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestAccountConfig_SignatureTypeValue(t *testing.T) {
	tests := []struct {
		sigType  int
		expected auth.SignatureType
		wantErr  bool
	}{
		{0, auth.SignatureTypeEOA, false},
		{1, auth.SignatureTypePolyProxy, false},
		{2, auth.SignatureTypePolyGnosisSafe, false},
		{3, auth.SignatureTypeEOA, true},
		{-1, auth.SignatureTypeEOA, true},
	}

	for _, tt := range tests {
		cfg := AccountConfig{SignatureType: tt.sigType}
		result, err := cfg.SignatureTypeValue()

		if tt.wantErr {
			assert.Error(t, err)
		} else {
			assert.NoError(t, err)
			assert.Equal(t, tt.expected, result)
		}
	}
}

func TestAccountConfig_ToBuilderConfig(t *testing.T) {
	// nil builder
	cfg := AccountConfig{PrivateKey: "0x1234"}
	assert.Nil(t, cfg.ToBuilderConfig())

	// incomplete builder
	cfg.Builder = &BuilderConfig{Address: "0x1234"}
	assert.Nil(t, cfg.ToBuilderConfig())

	// complete builder
	cfg.Builder = &BuilderConfig{
		Address:    "0x1234",
		APIKey:     "api-key",
		Secret:     "secret",
		Passphrase: "pass",
	}
	bc := cfg.ToBuilderConfig()
	require.NotNil(t, bc)
	assert.Equal(t, "0x1234", bc.Address)
	assert.Equal(t, "api-key", bc.APIKey)
}

// ============================================================================
// StrategyConfig 测试
// ============================================================================

func createValidStrategy() StrategyConfig {
	return StrategyConfig{
		Market: MarketConfig{
			BaseSlug:    "btc-updown-15m-1768747500",
			StepSeconds: 900,
		},
		Grid: GridConfig{
			LadderLevels: []LadderLevel{
				{Price: 0.40, Size: 5},
				{Price: 0.35, Size: 10},
				{Price: 0.30, Size: 15},
			},
			GridWindowDuration: "5m",
			InitialSpread:      0.10,
		},
		Hedge: HedgeConfig{
			MaxTotalCost:       0.94,
			HedgeRetryInterval: "60s",
			ProfitRatio:        0.4,
			ProgressWeights: ProgressWeightsConfig{
				Time:      0.4,
				Exposure:  0.3,
				Timeout:   0.4,
				Deviation: 0.5,
			},
			TimeoutFactor: TimeoutFactorConfig{
				Threshold:   "3m",
				MaxOvertime: "5m",
			},
			DeviationFactor: DeviationFactorConfig{
				Threshold:    0.15,
				MaxDeviation: 0.50,
			},
		},
		EndGame: EndGameConfig{
			CloseWindow:        "1m",
			PanicSellThreshold: 0.10,
		},
		Merge: MergeConfig{
			MergeThreshold: 30,
		},
		System: SystemConfig{
			PollInterval: "1s",
			GaslessMerge: true,
			LogLevel:     "info",
		},
	}
}

func TestStrategyConfig_Validate_Valid(t *testing.T) {
	cfg := createValidStrategy()
	err := cfg.Validate()
	assert.NoError(t, err)
}

func TestStrategyConfig_Validate_Market(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*StrategyConfig)
		wantErr string
	}{
		{
			name:    "missing base_slug",
			modify:  func(s *StrategyConfig) { s.Market.BaseSlug = "" },
			wantErr: "market.base_slug is required",
		},
		{
			name:    "invalid step_seconds",
			modify:  func(s *StrategyConfig) { s.Market.StepSeconds = 600 },
			wantErr: "market.step_seconds must be 900",
		},
		{
			name: "default step_seconds",
			modify: func(s *StrategyConfig) {
				s.Market.StepSeconds = 0 // Should default to 900
			},
			wantErr: "", // No error expected
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := createValidStrategy()
			tt.modify(&cfg)
			err := cfg.Validate()

			if tt.wantErr != "" {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestStrategyConfig_Validate_Grid(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*StrategyConfig)
		wantErr string
	}{
		{
			name:    "empty ladder_levels",
			modify:  func(s *StrategyConfig) { s.Grid.LadderLevels = nil },
			wantErr: "grid.ladder_levels is required",
		},
		{
			name: "invalid price range",
			modify: func(s *StrategyConfig) {
				s.Grid.LadderLevels[0].Price = 1.5
			},
			wantErr: "price must be in (0, 1)",
		},
		{
			name: "invalid size",
			modify: func(s *StrategyConfig) {
				s.Grid.LadderLevels[0].Size = 0
			},
			wantErr: "size must be > 0",
		},
		{
			name: "prices not descending",
			modify: func(s *StrategyConfig) {
				s.Grid.LadderLevels = []LadderLevel{
					{Price: 0.30, Size: 5},
					{Price: 0.35, Size: 10}, // Not descending
				}
			},
			wantErr: "prices must be descending",
		},
		{
			name: "sizes not ascending",
			modify: func(s *StrategyConfig) {
				s.Grid.LadderLevels = []LadderLevel{
					{Price: 0.40, Size: 10},
					{Price: 0.35, Size: 5}, // Not ascending
				}
			},
			wantErr: "sizes must be ascending",
		},
		{
			name:    "invalid initial_spread",
			modify:  func(s *StrategyConfig) { s.Grid.InitialSpread = 1.5 },
			wantErr: "grid.initial_spread must be in (0, 1)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := createValidStrategy()
			tt.modify(&cfg)
			err := cfg.Validate()

			assert.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestStrategyConfig_Validate_Hedge(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*StrategyConfig)
		wantErr string
	}{
		{
			name:    "invalid max_total_cost",
			modify:  func(s *StrategyConfig) { s.Hedge.MaxTotalCost = 1.5 },
			wantErr: "hedge.max_total_cost must be in (0, 1)",
		},
		{
			name:    "invalid retry interval",
			modify:  func(s *StrategyConfig) { s.Hedge.HedgeRetryInterval = "invalid" },
			wantErr: "hedge.hedge_retry_interval invalid",
		},
		{
			name:    "invalid profit_ratio negative",
			modify:  func(s *StrategyConfig) { s.Hedge.ProfitRatio = -0.1 },
			wantErr: "hedge.profit_ratio must be in [0, 1]",
		},
		{
			name:    "invalid profit_ratio too large",
			modify:  func(s *StrategyConfig) { s.Hedge.ProfitRatio = 1.5 },
			wantErr: "hedge.profit_ratio must be in [0, 1]",
		},
		{
			name:    "invalid progress_weights.time",
			modify:  func(s *StrategyConfig) { s.Hedge.ProgressWeights.Time = -0.1 },
			wantErr: "hedge.progress_weights.time must be >= 0",
		},
		{
			name:    "invalid progress_weights.exposure",
			modify:  func(s *StrategyConfig) { s.Hedge.ProgressWeights.Exposure = -0.1 },
			wantErr: "hedge.progress_weights.exposure must be >= 0",
		},
		{
			name:    "invalid progress_weights.timeout",
			modify:  func(s *StrategyConfig) { s.Hedge.ProgressWeights.Timeout = -0.1 },
			wantErr: "hedge.progress_weights.timeout must be >= 0",
		},
		{
			name:    "invalid progress_weights.deviation",
			modify:  func(s *StrategyConfig) { s.Hedge.ProgressWeights.Deviation = -0.1 },
			wantErr: "hedge.progress_weights.deviation must be >= 0",
		},
		{
			name:    "invalid timeout_factor.threshold",
			modify:  func(s *StrategyConfig) { s.Hedge.TimeoutFactor.Threshold = "invalid" },
			wantErr: "hedge.timeout_factor.threshold invalid",
		},
		{
			name:    "invalid timeout_factor.max_overtime",
			modify:  func(s *StrategyConfig) { s.Hedge.TimeoutFactor.MaxOvertime = "invalid" },
			wantErr: "hedge.timeout_factor.max_overtime invalid",
		},
		{
			name:    "invalid deviation_factor.threshold",
			modify:  func(s *StrategyConfig) { s.Hedge.DeviationFactor.Threshold = -0.1 },
			wantErr: "hedge.deviation_factor.threshold must be >= 0",
		},
		{
			name:    "invalid deviation_factor.max_deviation",
			modify:  func(s *StrategyConfig) { s.Hedge.DeviationFactor.MaxDeviation = 0 },
			wantErr: "hedge.deviation_factor.max_deviation must be > 0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := createValidStrategy()
			tt.modify(&cfg)
			err := cfg.Validate()

			if tt.wantErr != "" {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestStrategyConfig_Validate_EndGame(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*StrategyConfig)
		wantErr string
	}{
		{
			name:    "invalid close_window",
			modify:  func(s *StrategyConfig) { s.EndGame.CloseWindow = "invalid" },
			wantErr: "endgame.close_window invalid",
		},
		{
			name:    "invalid panic_sell_threshold",
			modify:  func(s *StrategyConfig) { s.EndGame.PanicSellThreshold = 1.5 },
			wantErr: "endgame.panic_sell_threshold must be in (0, 1)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := createValidStrategy()
			tt.modify(&cfg)
			err := cfg.Validate()

			assert.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestStrategyConfig_Validate_Merge(t *testing.T) {
	cfg := createValidStrategy()
	cfg.Merge.MergeThreshold = -1
	err := cfg.Validate()

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "merge.merge_threshold must be >= 0")
}

func TestStrategyConfig_Validate_System(t *testing.T) {
	cfg := createValidStrategy()
	cfg.System.PollInterval = "invalid"
	err := cfg.Validate()

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "system.poll_interval invalid")
}

// ============================================================================
// ParsedDurations 测试
// ============================================================================

func TestStrategyConfig_ParsedDurations(t *testing.T) {
	cfg := createValidStrategy()
	openWindow, closeWindow, pollInterval := cfg.ParsedDurations()

	assert.Equal(t, 5*time.Minute, openWindow)
	assert.Equal(t, 1*time.Minute, closeWindow)
	assert.Equal(t, 1*time.Second, pollInterval)
}

func TestStrategyConfig_ParsedDurations_Defaults(t *testing.T) {
	cfg := createValidStrategy()
	cfg.Grid.GridWindowDuration = ""
	cfg.EndGame.CloseWindow = ""
	cfg.System.PollInterval = ""

	openWindow, closeWindow, pollInterval := cfg.ParsedDurations()

	assert.Equal(t, defaultGridWindow, openWindow)
	assert.Equal(t, defaultCloseWindow, closeWindow)
	assert.Equal(t, defaultPollInterval, pollInterval)
}

func TestStrategyConfig_HedgeRetryDuration(t *testing.T) {
	cfg := createValidStrategy()
	assert.Equal(t, 60*time.Second, cfg.HedgeRetryDuration())

	cfg.Hedge.HedgeRetryInterval = ""
	assert.Equal(t, defaultHedgeRetry, cfg.HedgeRetryDuration())
}

// ============================================================================
// Config 测试
// ============================================================================

func TestConfig_Validate(t *testing.T) {
	cfg := Config{
		Account: AccountConfig{
			PrivateKey:    "0x1234567890abcdef",
			SignatureType: 0,
		},
		Strategy: createValidStrategy(),
	}

	err := cfg.Validate()
	assert.NoError(t, err)
}

func TestConfig_Validate_AccountError(t *testing.T) {
	cfg := Config{
		Account:  AccountConfig{PrivateKey: ""},
		Strategy: createValidStrategy(),
	}

	err := cfg.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "account config")
}

func TestConfig_Validate_StrategyError(t *testing.T) {
	cfg := Config{
		Account: AccountConfig{
			PrivateKey:    "0x1234",
			SignatureType: 0,
		},
		Strategy: StrategyConfig{
			Market: MarketConfig{BaseSlug: ""},
		},
	}

	err := cfg.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "strategy config")
}

// ============================================================================
// LoadConfig 测试
// ============================================================================

func TestLoadConfig_FileNotFound(t *testing.T) {
	_, err := LoadConfig("/nonexistent/account.yaml", "/nonexistent/strategy.yaml")
	assert.Error(t, err)
}

func TestLoadConfig_EmptyPath(t *testing.T) {
	_, err := LoadConfig("", "strategy.yaml")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "config path is required")
}

func TestLoadConfig_EmptyFile(t *testing.T) {
	// Create temp empty file
	tmpDir := t.TempDir()
	emptyFile := filepath.Join(tmpDir, "empty.yaml")
	err := os.WriteFile(emptyFile, []byte(""), 0644)
	require.NoError(t, err)

	_, err = LoadConfig(emptyFile, emptyFile)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "config file is empty")
}

// ============================================================================
// 环境变量覆盖测试
// ============================================================================

func TestApplyEnvOverrides(t *testing.T) {
	cfg := AccountConfig{PrivateKey: "original"}

	// Set env var
	os.Setenv(envPrivateKey, "from-env")
	defer os.Unsetenv(envPrivateKey)

	applyEnvOverrides(&cfg)

	assert.Equal(t, "from-env", cfg.PrivateKey)
}

func TestApplyEnvOverrides_Empty(t *testing.T) {
	cfg := AccountConfig{PrivateKey: "original"}

	os.Unsetenv(envPrivateKey)
	applyEnvOverrides(&cfg)

	assert.Equal(t, "original", cfg.PrivateKey)
}

// ============================================================================
// 常量测试
// ============================================================================

func TestConstants(t *testing.T) {
	assert.Equal(t, 5*time.Minute, defaultGridWindow)
	assert.Equal(t, 1*time.Minute, defaultCloseWindow)
	assert.Equal(t, 60*time.Second, defaultHedgeRetry)
	assert.Equal(t, 1*time.Second, defaultPollInterval)
}

package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/polymarket/go-sdk/internal/auth"
	sdkconfig "github.com/polymarket/go-sdk/internal/config"
	"gopkg.in/yaml.v3"
)

const (
	envPrivateKey       = "POLYMARKET_PRIVATE_KEY"
	defaultOpenWindow   = 5 * time.Minute
	defaultCloseWindow  = 1 * time.Minute
	defaultHedgeRetry   = 60 * time.Second
	defaultPollInterval = 1 * time.Second
)

// LoadConfig loads account.yaml and strategy.yaml into a unified Config.
func LoadConfig(accountPath, strategyPath string) (*Config, error) {
	var account AccountConfig
	var strategy StrategyConfig

	if err := readYAML(accountPath, &account); err != nil {
		return nil, fmt.Errorf("load account config: %w", err)
	}
	if err := readYAML(strategyPath, &strategy); err != nil {
		return nil, fmt.Errorf("load strategy config: %w", err)
	}

	applyEnvOverrides(&account)

	return &Config{
		Account:  account,
		Strategy: strategy,
	}, nil
}

// Validate validates the full config.
func (c *Config) Validate() error {
	if err := c.Account.Validate(); err != nil {
		return fmt.Errorf("account config: %w", err)
	}
	if err := c.Strategy.Validate(); err != nil {
		return fmt.Errorf("strategy config: %w", err)
	}
	return nil
}

// Validate validates account config.
func (a *AccountConfig) Validate() error {
	if strings.TrimSpace(a.PrivateKey) == "" {
		return errors.New("private_key is required")
	}
	if strings.TrimSpace(a.SignatureType) == "" {
		return errors.New("signature_type is required")
	}
	_, err := a.SignatureTypeValue()
	return err
}

// Validate validates strategy config.
func (s *StrategyConfig) Validate() error {
	if strings.TrimSpace(s.Market.MarketID) == "" {
		return errors.New("market.market_id is required")
	}
	if strings.TrimSpace(s.Market.UpTokenID) == "" {
		return errors.New("market.up_token_id is required")
	}
	if strings.TrimSpace(s.Market.DownTokenID) == "" {
		return errors.New("market.down_token_id is required")
	}
	if strings.TrimSpace(s.Market.ConditionID) == "" {
		return errors.New("market.condition_id is required")
	}

	if len(s.Grid.LadderLevels) == 0 {
		return errors.New("grid.ladder_levels is required")
	}
	if err := validateLadder(s.Grid.LadderLevels); err != nil {
		return err
	}
	if s.Grid.InitialSpread <= 0 || s.Grid.InitialSpread >= 1 {
		return errors.New("grid.initial_spread must be in (0, 1)")
	}

	if s.Hedge.MaxTotalCost <= 0 || s.Hedge.MaxTotalCost >= 1 {
		return errors.New("hedge.max_total_cost must be in (0, 1)")
	}
	if s.Hedge.HedgeRetryInterval != "" {
		if _, err := time.ParseDuration(s.Hedge.HedgeRetryInterval); err != nil {
			return fmt.Errorf("hedge.hedge_retry_interval invalid: %w", err)
		}
	}

	if s.EndGame.CloseWindow != "" {
		if _, err := time.ParseDuration(s.EndGame.CloseWindow); err != nil {
			return fmt.Errorf("endgame.close_window invalid: %w", err)
		}
	}
	if s.EndGame.PanicSellThreshold <= 0 || s.EndGame.PanicSellThreshold >= 1 {
		return errors.New("endgame.panic_sell_threshold must be in (0, 1)")
	}

	if s.System.PollInterval != "" {
		if _, err := time.ParseDuration(s.System.PollInterval); err != nil {
			return fmt.Errorf("system.poll_interval invalid: %w", err)
		}
	}

	return nil
}

// SignatureTypeValue returns the SDK signature type.
func (a *AccountConfig) SignatureTypeValue() (auth.SignatureType, error) {
	switch strings.ToLower(strings.TrimSpace(a.SignatureType)) {
	case "eoa":
		return auth.SignatureTypeEOA, nil
	case "polyproxy":
		return auth.SignatureTypePolyProxy, nil
	case "polygnosissafe":
		return auth.SignatureTypePolyGnosisSafe, nil
	default:
		return auth.SignatureTypeEOA, fmt.Errorf("unsupported signature_type: %s", a.SignatureType)
	}
}

// ToBuilderConfig converts to SDK builder config if present.
func (a *AccountConfig) ToBuilderConfig() *sdkconfig.BuilderConfig {
	if a.Builder == nil {
		return nil
	}
	if strings.TrimSpace(a.Builder.Address) == "" ||
		strings.TrimSpace(a.Builder.APIKey) == "" ||
		strings.TrimSpace(a.Builder.Secret) == "" ||
		strings.TrimSpace(a.Builder.Passphrase) == "" {
		return nil
	}
	return &sdkconfig.BuilderConfig{
		Address:    a.Builder.Address,
		APIKey:     a.Builder.APIKey,
		Secret:     a.Builder.Secret,
		Passphrase: a.Builder.Passphrase,
	}
}

// ParsedDurations returns normalized durations with defaults applied.
func (s *StrategyConfig) ParsedDurations() (openWindow, closeWindow, pollInterval time.Duration) {
	openWindow = parseDurationOrDefault(s.Grid.OpenWindowDuration, defaultOpenWindow)
	closeWindow = parseDurationOrDefault(s.EndGame.CloseWindow, defaultCloseWindow)
	pollInterval = parseDurationOrDefault(s.System.PollInterval, defaultPollInterval)
	return openWindow, closeWindow, pollInterval
}

// HedgeRetryDuration returns the retry interval for hedge repricing.
func (s *StrategyConfig) HedgeRetryDuration() time.Duration {
	return parseDurationOrDefault(s.Hedge.HedgeRetryInterval, defaultHedgeRetry)
}

func readYAML(path string, out any) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("config path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return fmt.Errorf("config file is empty: %s", path)
	}
	return yaml.Unmarshal(data, out)
}

func applyEnvOverrides(cfg *AccountConfig) {
	if v := strings.TrimSpace(os.Getenv(envPrivateKey)); v != "" {
		cfg.PrivateKey = v
	}
}

func validateLadder(levels []LadderLevel) error {
	for i, level := range levels {
		if level.Price <= 0 || level.Price >= 1 {
			return fmt.Errorf("grid.ladder_levels[%d].price must be in (0, 1)", i)
		}
		if level.Size <= 0 {
			return fmt.Errorf("grid.ladder_levels[%d].size must be > 0", i)
		}
	}
	for i := 1; i < len(levels); i++ {
		if levels[i].Price >= levels[i-1].Price {
			return errors.New("grid.ladder_levels prices must be descending")
		}
		if levels[i].Size <= levels[i-1].Size {
			return errors.New("grid.ladder_levels sizes must be ascending")
		}
	}
	return nil
}

func parseDurationOrDefault(value string, fallback time.Duration) time.Duration {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}

package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/polymarket/go-sdk/internal/auth"
	sdkconfig "github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/pkg/aws"
	"gopkg.in/yaml.v3"
)

// ============================================================================
// 常量
// ============================================================================

const (
	// envPrivateKey 私钥环境变量名
	envPrivateKey = "POLYMARKET_PRIVATE_KEY"

	// 默认时长
	defaultOpenWindow   = 5 * time.Minute
	defaultCloseWindow  = 1 * time.Minute
	defaultHedgeRetry   = 60 * time.Second
	defaultPollInterval = 1 * time.Second

	// HedgePriceDecay 可选值
	HedgePriceDecayLinear      = "linear"
	HedgePriceDecayExponential = "exponential"

	// AccountSource 可选值
	AccountSourceLocal = "local" // 从本地文件加载
	AccountSourceAWS   = "aws"   // 从 AWS Secrets Manager 加载
)

// ============================================================================
// 配置加载
// ============================================================================

// LoadOptions 配置加载选项
type LoadOptions struct {
	// AccountSource 账户配置来源: "local" 或 "aws"
	AccountSource string

	// AccountPath 本地账户配置文件路径 (当 AccountSource="local" 时使用)
	AccountPath string

	// AccountSecret AWS Secrets Manager 密钥名称 (当 AccountSource="aws" 时使用)
	AccountSecret string

	// StrategyPath 策略配置文件路径
	StrategyPath string
}

// LoadConfig 从 YAML 文件加载配置 (保留兼容性)
func LoadConfig(accountPath, strategyPath string) (*Config, error) {
	return LoadConfigWithSource(context.Background(), LoadOptions{
		AccountSource: AccountSourceLocal,
		AccountPath:   accountPath,
		StrategyPath:  strategyPath,
	})
}

// LoadConfigWithSource 根据配置来源加载配置
func LoadConfigWithSource(ctx context.Context, opts LoadOptions) (*Config, error) {
	var account AccountConfig
	var strategy StrategyConfig

	// 加载账户配置
	switch opts.AccountSource {
	case AccountSourceAWS:
		if opts.AccountSecret == "" {
			return nil, errors.New("account-secret is required when account-source=aws")
		}
		acc, err := loadAccountFromAWS(ctx, opts.AccountSecret)
		if err != nil {
			return nil, fmt.Errorf("load account from AWS: %w", err)
		}
		account = *acc
	case AccountSourceLocal, "":
		if err := readYAML(opts.AccountPath, &account); err != nil {
			return nil, fmt.Errorf("load account config: %w", err)
		}
	default:
		return nil, fmt.Errorf("unsupported account-source: %s (must be 'local' or 'aws')", opts.AccountSource)
	}

	// 加载策略配置
	if err := readYAML(opts.StrategyPath, &strategy); err != nil {
		return nil, fmt.Errorf("load strategy config: %w", err)
	}

	applyEnvOverrides(&account)

	cfg := &Config{
		Account:  account,
		Strategy: strategy,
	}

	// 验证配置
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}

	return cfg, nil
}

// loadAccountFromAWS 从 AWS Secrets Manager 加载账户配置
func loadAccountFromAWS(ctx context.Context, secretName string) (*AccountConfig, error) {
	sm, err := aws.NewSecretManager(ctx)
	if err != nil {
		return nil, fmt.Errorf("create secret manager: %w", err)
	}

	secretValue, err := sm.GetSecret(ctx, secretName)
	if err != nil {
		return nil, fmt.Errorf("get secret %s: %w", secretName, err)
	}

	var account AccountConfig
	if err := json.Unmarshal([]byte(secretValue), &account); err != nil {
		return nil, fmt.Errorf("parse secret JSON: %w", err)
	}

	return &account, nil
}

// ============================================================================
// 配置验证
// ============================================================================

// Validate 验证完整配置
func (c *Config) Validate() error {
	if err := c.Account.Validate(); err != nil {
		return fmt.Errorf("account config: %w", err)
	}
	if err := c.Strategy.Validate(); err != nil {
		return fmt.Errorf("strategy config: %w", err)
	}
	return nil
}

// Validate 验证账户配置
func (a *AccountConfig) Validate() error {
	if strings.TrimSpace(a.PrivateKey) == "" {
		return errors.New("private_key is required")
	}
	_, err := a.SignatureTypeValue()
	return err
}

// Validate 验证策略配置
func (s *StrategyConfig) Validate() error {
	// 市场配置验证
	if strings.TrimSpace(s.Market.BaseSlug) == "" {
		return errors.New("market.base_slug is required")
	}
	if s.Market.StepSeconds <= 0 {
		s.Market.StepSeconds = 900
	}
	if s.Market.StepSeconds != 900 {
		return errors.New("market.step_seconds must be 900 for 15m markets")
	}

	// 网格配置验证
	if len(s.Grid.LadderLevels) == 0 {
		return errors.New("grid.ladder_levels is required")
	}
	if err := validateLadder(s.Grid.LadderLevels); err != nil {
		return err
	}
	if s.Grid.InitialSpread <= 0 || s.Grid.InitialSpread >= 1 {
		return errors.New("grid.initial_spread must be in (0, 1)")
	}

	// 对冲配置验证
	if s.Hedge.MaxTotalCost <= 0 || s.Hedge.MaxTotalCost >= 1 {
		return errors.New("hedge.max_total_cost must be in (0, 1)")
	}
	if s.Hedge.HedgePriceDecay != "" {
		if s.Hedge.HedgePriceDecay != HedgePriceDecayLinear &&
			s.Hedge.HedgePriceDecay != HedgePriceDecayExponential {
			return fmt.Errorf("hedge.hedge_price_decay must be '%s' or '%s'",
				HedgePriceDecayLinear, HedgePriceDecayExponential)
		}
	}
	if s.Hedge.HedgeRetryInterval != "" {
		if _, err := time.ParseDuration(s.Hedge.HedgeRetryInterval); err != nil {
			return fmt.Errorf("hedge.hedge_retry_interval invalid: %w", err)
		}
	}
	if s.Hedge.MaxPositionSize < 0 {
		return errors.New("hedge.max_position_size must be >= 0")
	}

	// 收盘配置验证
	if s.EndGame.CloseWindow != "" {
		if _, err := time.ParseDuration(s.EndGame.CloseWindow); err != nil {
			return fmt.Errorf("endgame.close_window invalid: %w", err)
		}
	}
	if s.EndGame.PanicSellThreshold <= 0 || s.EndGame.PanicSellThreshold >= 1 {
		return errors.New("endgame.panic_sell_threshold must be in (0, 1)")
	}

	// Merge 配置验证
	if s.Merge.MergeThreshold < 0 {
		return errors.New("merge.merge_threshold must be >= 0")
	}

	// 系统配置验证
	if s.System.PollInterval != "" {
		if _, err := time.ParseDuration(s.System.PollInterval); err != nil {
			return fmt.Errorf("system.poll_interval invalid: %w", err)
		}
	}

	return nil
}

// ============================================================================
// 账户配置方法
// ============================================================================

// SignatureTypeValue 获取 SDK 签名类型枚举值
func (a *AccountConfig) SignatureTypeValue() (auth.SignatureType, error) {
	switch a.SignatureType {
	case 0:
		return auth.SignatureTypeEOA, nil
	case 1:
		return auth.SignatureTypePolyProxy, nil
	case 2:
		return auth.SignatureTypePolyGnosisSafe, nil
	default:
		return auth.SignatureTypeEOA, fmt.Errorf("unsupported signature_type: %d (must be 0, 1, or 2)", a.SignatureType)
	}
}

// ToBuilderConfig 转换为 SDK builder 配置
//
// 如果 Builder 配置不完整，返回 nil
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

// ============================================================================
// 策略配置方法
// ============================================================================

// ParsedDurations 获取解析后的时长配置 (应用默认值)
//
// 返回:
//   - openWindow: 开盘窗口时长
//   - closeWindow: 收盘窗口时长
//   - pollInterval: 轮询间隔
func (s *StrategyConfig) ParsedDurations() (openWindow, closeWindow, pollInterval time.Duration) {
	openWindow = parseDurationOrDefault(s.Grid.OpenWindowDuration, defaultOpenWindow)
	closeWindow = parseDurationOrDefault(s.EndGame.CloseWindow, defaultCloseWindow)
	pollInterval = parseDurationOrDefault(s.System.PollInterval, defaultPollInterval)
	return openWindow, closeWindow, pollInterval
}

// HedgeRetryDuration 获取对冲重试间隔
func (s *StrategyConfig) HedgeRetryDuration() time.Duration {
	return parseDurationOrDefault(s.Hedge.HedgeRetryInterval, defaultHedgeRetry)
}

// ============================================================================
// 内部辅助函数
// ============================================================================

// readYAML 读取并解析 YAML 文件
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

// applyEnvOverrides 应用环境变量覆盖
func applyEnvOverrides(cfg *AccountConfig) {
	if v := strings.TrimSpace(os.Getenv(envPrivateKey)); v != "" {
		cfg.PrivateKey = v
	}
}

// validateLadder 验证网格档位配置
//
// 规则:
//   - 每个档位的价格必须在 (0, 1) 范围内
//   - 每个档位的数量必须 > 0
//   - 价格必须降序排列
//   - 数量必须升序排列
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

// parseDurationOrDefault 解析时长字符串，失败时返回默认值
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

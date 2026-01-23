package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// AccountConfig 定义配置结构
type AccountConfig struct {
	EOA         EOAConfig         `yaml:"eoa"`
	ProxyWallet ProxyWalletConfig `yaml:"proxy_wallet"`
	Builder     BuilderConfig     `yaml:"builder"`
}

type EOAConfig struct {
	Address       string `yaml:"address"`
	PrivateKey    string `yaml:"private_key"`
	SignatureType int    `yaml:"signature_type,omitempty"` // 0=EOA direct(不通过Proxy), 1=Magic/Email, 2=Browser Wallet(MetaMask etc.)
}

type ProxyWalletConfig struct {
	Address string `yaml:"address"`
}

type BuilderConfig struct {
	Address    string `yaml:"address"`
	APIKey     string `yaml:"api_key"`
	Secret     string `yaml:"secret"`
	Passphrase string `yaml:"passphrase"`
}

// LoadConfig 加载配置文件
// 默认从 confidential/account.yaml 加载，也可传入自定义路径
func LoadConfig(path ...string) (*AccountConfig, error) {
	configPath := "./apps/confidential/account.yaml"
	if len(path) > 0 {
		configPath = path[0]
	}

	// 尝试获取绝对路径
	if !filepath.IsAbs(configPath) {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("failed to get working directory: %w", err)
		}
		// 简单的递归查找，向上查找最多3层
		originalPath := configPath
		for i := 0; i < 3; i++ {
			fullPath := filepath.Join(wd, configPath)
			if _, err := os.Stat(fullPath); err == nil {
				configPath = fullPath
				break
			}
			wd = filepath.Dir(wd)
			if i == 2 {
				configPath = originalPath
			}
		}
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	var cfg AccountConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	return &cfg, nil
}

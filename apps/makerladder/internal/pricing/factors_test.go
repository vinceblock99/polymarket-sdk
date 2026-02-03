package pricing

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func TestCalculateTimeFactor(t *testing.T) {
	total := 15 * time.Minute
	closeWindow := 3 * time.Minute

	tests := []struct {
		name      string
		remaining time.Duration
		want      float64
	}{
		{
			name:      "刚开始 (0分钟)",
			remaining: 15 * time.Minute,
			want:      0.0,
		},
		{
			name:      "中期 (6分钟)",
			remaining: 9 * time.Minute, // 已过6分钟
			want:      0.5,             // 6/12 = 0.5
		},
		{
			name:      "接近收盘 (12分钟)",
			remaining: 3 * time.Minute, // 到达收盘窗口边界
			want:      1.0,
		},
		{
			name:      "进入收盘窗口",
			remaining: 1 * time.Minute,
			want:      1.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalculateTimeFactor(tt.remaining, total, closeWindow)
			assert.InDelta(t, tt.want, got, 0.01, "时间因子计算错误")
		})
	}
}

func TestCalculateExposureFactor(t *testing.T) {
	singleSideGridSize := int64(40)

	tests := []struct {
		name        string
		netPosition int64
		want        float64
	}{
		{
			name:        "无敞口",
			netPosition: 0,
			want:        0.0,
		},
		{
			name:        "中等敞口 (20份)",
			netPosition: 20,
			want:        0.5,
		},
		{
			name:        "中等敞口 (负数)",
			netPosition: -20,
			want:        0.5,
		},
		{
			name:        "高敞口 (36份)",
			netPosition: 36,
			want:        0.9,
		},
		{
			name:        "全部敞口 (40份)",
			netPosition: 40,
			want:        1.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalculateExposureFactor(tt.netPosition, singleSideGridSize)
			assert.InDelta(t, tt.want, got, 0.01, "敞口因子计算错误")
		})
	}
}

func TestCalculateTimeoutFactor(t *testing.T) {
	config := TimeoutFactorConfig{
		Threshold:   3 * time.Minute,
		MaxOvertime: 5 * time.Minute,
	}

	tests := []struct {
		name          string
		hedgeDuration time.Duration
		want          float64
	}{
		{
			name:          "未超时 (1分钟)",
			hedgeDuration: 1 * time.Minute,
			want:          0.0,
		},
		{
			name:          "刚到阈值 (3分钟)",
			hedgeDuration: 3 * time.Minute,
			want:          0.0,
		},
		{
			name:          "超时2分钟 (5分钟)",
			hedgeDuration: 5 * time.Minute,
			want:          0.4, // (5-3)/5 = 0.4
		},
		{
			name:          "超时5分钟 (8分钟)",
			hedgeDuration: 8 * time.Minute,
			want:          1.0, // (8-3)/5 = 1.0
		},
		{
			name:          "超时很久 (10分钟)",
			hedgeDuration: 10 * time.Minute,
			want:          1.0, // clamp to 1.0
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalculateTimeoutFactor(tt.hedgeDuration, config)
			assert.InDelta(t, tt.want, got, 0.01, "超时因子计算错误")
		})
	}
}

func TestCalculateDeviationFactor(t *testing.T) {
	config := DeviationFactorConfig{
		Threshold:    0.15, // 15%
		MaxDeviation: 0.50, // 50%
	}

	tests := []struct {
		name        string
		targetPrice string
		marketPrice string
		want        float64
	}{
		{
			name:        "市场价低于目标价",
			targetPrice: "0.70",
			marketPrice: "0.60",
			want:        0.0, // deviation = -14.3%, 无需调整
		},
		{
			name:        "偏离不大 (7.7%)",
			targetPrice: "0.65",
			marketPrice: "0.70",
			want:        0.0, // 7.7% < 15%
		},
		{
			name:        "略微超过阈值 (15.4%)",
			targetPrice: "0.65",
			marketPrice: "0.75",
			want:        0.011, // (0.154-0.15)/(0.50-0.15) ≈ 0.011
		},
		{
			name:        "中等偏离 (26.2%)",
			targetPrice: "0.65",
			marketPrice: "0.82",
			want:        0.32, // (0.262-0.15)/0.35 ≈ 0.32
		},
		{
			name:        "高偏离 (38.5%)",
			targetPrice: "0.65",
			marketPrice: "0.90",
			want:        0.67, // (0.385-0.15)/0.35 ≈ 0.67
		},
		{
			name:        "极高偏离 (50.8%)",
			targetPrice: "0.65",
			marketPrice: "0.98",
			want:        1.0, // 超过最大偏离，拉满
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			targetPrice := decimal.RequireFromString(tt.targetPrice)
			marketPrice := decimal.RequireFromString(tt.marketPrice)
			got := CalculateDeviationFactor(targetPrice, marketPrice, config)
			assert.InDelta(t, tt.want, got, 0.02, "偏离因子计算错误")
		})
	}
}

func TestProgressConfig_Validate(t *testing.T) {
	tests := []struct {
		name    string
		config  ProgressConfig
		wantErr bool
	}{
		{
			name: "合法配置",
			config: ProgressConfig{
				Weights: ProgressWeights{
					Time:      0.4,
					Exposure:  0.3,
					Timeout:   0.4,
					Deviation: 0.5,
				},
				TimeoutFactor: TimeoutFactorConfig{
					Threshold:   3 * time.Minute,
					MaxOvertime: 5 * time.Minute,
				},
				DeviationFactor: DeviationFactorConfig{
					Threshold:    0.15,
					MaxDeviation: 0.50,
				},
			},
			wantErr: false,
		},
		{
			name: "负权重",
			config: ProgressConfig{
				Weights: ProgressWeights{
					Time:      -0.1,
					Exposure:  0.3,
					Timeout:   0.4,
					Deviation: 0.5,
				},
				TimeoutFactor: TimeoutFactorConfig{
					Threshold:   3 * time.Minute,
					MaxOvertime: 5 * time.Minute,
				},
				DeviationFactor: DeviationFactorConfig{
					Threshold:    0.15,
					MaxDeviation: 0.50,
				},
			},
			wantErr: true,
		},
		{
			name: "超时阈值 >= 最大超时",
			config: ProgressConfig{
				Weights: ProgressWeights{
					Time:      0.4,
					Exposure:  0.3,
					Timeout:   0.4,
					Deviation: 0.5,
				},
				TimeoutFactor: TimeoutFactorConfig{
					Threshold:   5 * time.Minute,
					MaxOvertime: 3 * time.Minute,
				},
				DeviationFactor: DeviationFactorConfig{
					Threshold:    0.15,
					MaxDeviation: 0.50,
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if tt.wantErr {
				assert.Error(t, err, "期望验证失败")
			} else {
				assert.NoError(t, err, "期望验证成功")
			}
		})
	}
}

package pricing

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCalculateProgress(t *testing.T) {
	weights := ProgressWeights{
		Time:      0.4,
		Exposure:  0.3,
		Timeout:   0.4,
		Deviation: 0.5,
	}

	tests := []struct {
		name    string
		factors ProgressFactors
		want    float64
	}{
		{
			name: "初始状态（所有因子为0）",
			factors: ProgressFactors{
				Time:      0.0,
				Exposure:  0.0,
				Timeout:   0.0,
				Deviation: 0.0,
			},
			want: 0.0,
		},
		{
			name: "中期状态",
			factors: ProgressFactors{
				Time:      0.5,
				Exposure:  0.3,
				Timeout:   0.0,
				Deviation: 0.0,
			},
			want: 0.29, // 0.4*0.5 + 0.3*0.3 = 0.29
		},
		{
			name: "单边市场（偏离因子高）",
			factors: ProgressFactors{
				Time:      0.417,
				Exposure:  0.9,
				Timeout:   0.2,
				Deviation: 1.0,
			},
			want: 1.0, // 0.4*0.417 + 0.3*0.9 + 0.4*0.2 + 0.5*1.0 = 1.017 → clamp to 1.0
		},
		{
			name: "震荡市场（偏离因子低）",
			factors: ProgressFactors{
				Time:      0.167,
				Exposure:  1.0,
				Timeout:   0.0,
				Deviation: 0.309,
			},
			want: 0.522, // 0.4*0.167 + 0.3*1.0 + 0 + 0.5*0.309 = 0.522
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalculateProgress(tt.factors, weights)
			assert.InDelta(t, tt.want, got, 0.01, "Progress 计算错误")
		})
	}
}

func TestCalculateProgress_Clamping(t *testing.T) {
	// 测试权重叠加导致的超出 1.0 的情况
	weights := ProgressWeights{
		Time:      0.5,
		Exposure:  0.5,
		Timeout:   0.5,
		Deviation: 0.5,
	}

	factors := ProgressFactors{
		Time:      1.0,
		Exposure:  1.0,
		Timeout:   1.0,
		Deviation: 1.0,
	}

	got := CalculateProgress(factors, weights)
	assert.Equal(t, 1.0, got, "Progress 应该被限制在 1.0")
}

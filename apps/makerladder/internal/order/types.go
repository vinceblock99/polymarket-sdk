package order

import (
	"time"

	"github.com/shopspring/decimal"
)

// ============================================================================
// 常量
// ============================================================================

const (
	// MinOrderSize Polymarket 最小下单数量
	MinOrderSize = 5

	// MaxHedgeLevels 对冲订单最大档位数
	MaxHedgeLevels = 6

	// PriceStep 最小价格增量 (1 分)
	PriceStep = 0.01
)

// ============================================================================
// 类型定义
// ============================================================================

// Purpose 订单用途
//
// 区分不同用途的订单，便于管理和统计
type Purpose string

const (
	// PurposeGrid 网格订单 (挂单吃价差)
	PurposeGrid Purpose = "grid"

	// PurposeHedge 对冲订单 (平衡仓位)
	PurposeHedge Purpose = "hedge"
)

// ActiveOrder 活跃订单
//
// 跟踪已提交到交易所的订单状态
type ActiveOrder struct {
	// OrderID 订单唯一标识
	OrderID string

	// TokenID 交易的 token ID
	TokenID string

	// Side 订单方向: "BUY" 或 "SELL"
	Side string

	// Price 下单价格
	Price decimal.Decimal

	// OriginalSize 原始下单数量 (创建后不变)
	OriginalSize decimal.Decimal

	// Size 当前剩余挂单数量 (= OriginalSize - SizeMatched)
	Size decimal.Decimal

	// SizeMatched 累计成交数量
	SizeMatched decimal.Decimal

	// Status 订单状态 (LIVE, MATCHED, CANCELLED 等)
	Status string

	// Purpose 订单用途 (grid 或 hedge)
	Purpose Purpose

	// CreatedAt 订单创建时间 (UTC)
	CreatedAt time.Time
}

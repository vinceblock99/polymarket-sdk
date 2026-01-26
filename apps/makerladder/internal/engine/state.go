package engine

// ============================================================================
// 状态定义
// ============================================================================

// State 引擎生命周期状态
// 状态机控制何时以及执行什么交易操作
type State int

const (
	// StateInit 初始状态，等待市场开始，不下单
	StateInit State = iota

	// StateOpening 开盘状态，下 UP/DOWN 双边网格订单
	StateOpening

	// StateRunning 运行状态，监控成交、同步仓位、队列 merge
	// 此状态下净仓位 == 0
	StateRunning

	// StateHedging 对冲状态，下对冲单减少净敞口
	// 此状态下净仓位 != 0
	StateHedging

	// StateEndGame 收盘状态，取消所有挂单，评估仓位
	StateEndGame

	// StateWaitingNextMarket 等待下一市场状态
	// 服务启动太晚，跳过当前市场
	StateWaitingNextMarket

	// StateMarketSwitch 市场切换状态
	// 取消订单、赎回、重置后切换到下一市场
	StateMarketSwitch

	// StateStopped 终止状态，所有操作停止
	StateStopped
)

// String 返回状态的字符串表示
func (s State) String() string {
	switch s {
	case StateInit:
		return "INIT"
	case StateOpening:
		return "OPENING"
	case StateRunning:
		return "RUNNING"
	case StateHedging:
		return "HEDGING"
	case StateEndGame:
		return "ENDGAME"
	case StateWaitingNextMarket:
		return "WAITING_NEXT_MARKET"
	case StateMarketSwitch:
		return "MARKET_SWITCH"
	case StateStopped:
		return "STOPPED"
	default:
		return "UNKNOWN"
	}
}

// CanTransitionTo 检查从当前状态到目标状态的转换是否有效
//
// 状态转换规则:
//   - Init → Opening, WaitingNextMarket, Stopped
//   - Opening → Running, Hedging, EndGame, Stopped
//   - Running → Hedging, EndGame, Stopped
//   - Hedging → Running, EndGame, Stopped
//   - EndGame → MarketSwitch, Stopped
//   - WaitingNextMarket → MarketSwitch, Stopped
//   - MarketSwitch → Init, Stopped
//   - Stopped → (无法转换)
func (s State) CanTransitionTo(next State) bool {
	switch s {
	case StateInit:
		return next == StateOpening || next == StateWaitingNextMarket || next == StateStopped
	case StateOpening:
		return next == StateRunning || next == StateHedging || next == StateEndGame || next == StateStopped
	case StateRunning:
		return next == StateHedging || next == StateEndGame || next == StateStopped
	case StateHedging:
		return next == StateRunning || next == StateEndGame || next == StateStopped
	case StateEndGame:
		return next == StateMarketSwitch || next == StateStopped
	case StateWaitingNextMarket:
		return next == StateMarketSwitch || next == StateStopped
	case StateMarketSwitch:
		return next == StateInit || next == StateStopped
	case StateStopped:
		return false
	default:
		return false
	}
}

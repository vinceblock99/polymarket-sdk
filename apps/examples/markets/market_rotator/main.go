package main

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/market"
)

const (
	// Strategy Config
	BaseSlug            = "btc-updown-15m-1768747500"
	StepSeconds         = int64(900)
	StrategyName        = "Bitcoin Up or Down 15m"
	OpenWindowDuration  = 5 * time.Minute
	CloseWindowDuration = 1 * time.Minute
)

type MarketPhase string

const (
	PhaseOpening MarketPhase = "Opening (Open Grid)"     // First 5 mins
	PhaseTrading MarketPhase = "Trading (Dynamic Hedge)" // Middle
	PhaseClosing MarketPhase = "Closing (End Game)"      // Last 1 min
	PhaseExpired MarketPhase = "Expired"                 // Ended
	PhaseWaiting MarketPhase = "Waiting (Future)"        // Not started yet
)

func main() {
	fmt.Printf("=== Polymarket Bot Strategy: Market Rotator ===\n")
	fmt.Printf("Strategy Target: %s\n", StrategyName)
	fmt.Printf("Config: OpenWindow=%v | CloseWindow=%v\n\n", OpenWindowDuration, CloseWindowDuration)

	// 1. Initialize Public SDK
	sdk := polymarket.NewPublicSDK(nil)
	defer sdk.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 2. 使用 slug 规则直接定位当前盘
	now := time.Now()
	fmt.Printf("Current Time: %s\n", now.Format(time.RFC3339))
	fmt.Printf("Base Slug:    %s\n\n", BaseSlug)

	currentMarket, err := findCurrentMarketBySlug(ctx, sdk, BaseSlug, StepSeconds, now)
	if err != nil {
		log.Fatalf("Failed to locate current 15m market: %v", err)
	}

	analyzeMarket(*currentMarket, "Current Market (By Slug Rule)", true)
}

func analyzeMarket(m market.Market, label string, isCurrent bool) {
	fmt.Println(formatLine())
	fmt.Printf("📌 %s\n", label)
	fmt.Printf("   Question: %s\n", m.Question)
	fmt.Printf("   Slug:     %s\n", m.Slug)
	fmt.Printf("   ID:       %s\n", m.ID)

	endDate, _ := m.GetEndDate()

	// StartDate logic: 优先使用 EventStartTime，然后是 StartDate，最后回退到估算
	var startDate time.Time
	if m.EventStartTime != "" {
		// EventStartTime 更准确（如 "2026-01-15T15:30:00Z"）
		if t, err := m.GetEventStartTime(); err == nil {
			startDate = t
		}
	}
	// 如果 EventStartTime 不可用，尝试 StartDate
	if startDate.IsZero() {
		if t, err := m.GetStartDate(); err == nil {
			startDate = t
		}
	}
	// Fallback: 对于 15m 市场，如果无法解析，使用 EndDate - 15m 估算
	if startDate.IsZero() || endDate.Sub(startDate) > 20*time.Minute {
		startDate = endDate.Add(-15 * time.Minute)
	}

	now := time.Now()
	timeLeft := endDate.Sub(now)
	timeSinceStart := now.Sub(startDate)

	fmt.Printf("   Time Range: %s -> %s\n", startDate.Format("15:04:05"), endDate.Format("15:04:05"))
	fmt.Printf("   Remaining:  %s\n", timeLeft.Round(time.Second))

	// Determine Phase
	phase := PhaseTrading

	if now.Before(startDate) {
		phase = PhaseWaiting
	} else if now.After(endDate) {
		phase = PhaseExpired
	} else if timeLeft <= CloseWindowDuration {
		phase = PhaseClosing
	} else if timeSinceStart <= OpenWindowDuration {
		phase = PhaseOpening
	}

	fmt.Printf("   🚨 Phase:    [%s]\n", phase)

	// Actionable Advice based on Phase
	if isCurrent {
		fmt.Printf("\n   👉 Strategy Action:\n")
		switch phase {
		case PhaseOpening:
			fmt.Printf("      - [Grid] Deploy opening ladder bids (Stages 1).\n")
			fmt.Printf("      - [Hedge] Monitor for fills and hedge dynamically.\n")
		case PhaseTrading:
			fmt.Printf("      - [Hedge] Maintain delta neutral. Adjust hedge prices based on time decay.\n")
			fmt.Printf("      - [Grid] Stop deploying new opening grids (Window Closed).\n")
		case PhaseClosing:
			fmt.Printf("      - [EndGame] STOP all new quotes.\n")
			fmt.Printf("      - [Risk] Check net exposure. If not flat, PANIC SELL (Taker) to exit.\n")
			fmt.Printf("      - [Rotate] Prepare to switch to Next Market.\n")
		case PhaseExpired:
			fmt.Printf("      - [Rotate] Market ended. Switch immediately.\n")
		case PhaseWaiting:
			fmt.Printf("      - [Wait] Market starts soon.\n")
		}
	} else {
		// Next Market advice
		if now.Add(CloseWindowDuration).After(startDate) {
			fmt.Printf("\n   👉 Prepare:\n")
			fmt.Printf("      - Market starts soon. Ready your Grid config.\n")
		}
	}
	fmt.Println()
}

func findCurrentMarketBySlug(ctx context.Context, sdk *polymarket.SDK, baseSlug string, stepSeconds int64, now time.Time) (*market.Market, error) {
	base, err := sdk.Markets.GetMarketBySlug(ctx, baseSlug)
	if err != nil {
		return nil, fmt.Errorf("base slug not found: %w", err)
	}
	baseEnd, err := base.GetEndDate()
	if err != nil {
		return nil, fmt.Errorf("base end date invalid: %w", err)
	}

	baseEpoch, prefix, err := parseSlugEpoch(baseSlug)
	if err != nil {
		return nil, err
	}

	// 估算当前所在的 15m 段
	estimate := int64(0)
	if stepSeconds > 0 {
		estimate = (now.Unix() - baseEnd.Unix()) / stepSeconds
	}

	// 在估算附近做小范围探测，避免时间偏差
	offsets := []int64{estimate - 1, estimate, estimate + 1, estimate + 2}
	for _, off := range offsets {
		slug := fmt.Sprintf("%s%d", prefix, baseEpoch+(off*stepSeconds))
		market, err := sdk.Markets.GetMarketBySlug(ctx, slug)
		if err != nil {
			continue
		}
		start, end := getMarketWindow(market)
		if !start.IsZero() && !end.IsZero() && !now.Before(start) && now.Before(end) {
			return market, nil
		}
	}

	return nil, fmt.Errorf("current market not found for base slug %s", baseSlug)
}

func parseSlugEpoch(slug string) (int64, string, error) {
	if slug == "" {
		return 0, "", fmt.Errorf("slug is empty")
	}
	idx := strings.LastIndex(slug, "-")
	if idx <= 0 || idx == len(slug)-1 {
		return 0, "", fmt.Errorf("invalid slug: %s", slug)
	}
	prefix := slug[:idx+1]
	suffix := slug[idx+1:]
	epoch, err := strconv.ParseInt(suffix, 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("invalid slug suffix: %s", slug)
	}
	return epoch, prefix, nil
}

func getMarketWindow(m *market.Market) (time.Time, time.Time) {
	endDate, _ := m.GetEndDate()
	var startDate time.Time
	if m.EventStartTime != "" {
		if t, err := m.GetEventStartTime(); err == nil {
			startDate = t
		}
	}
	if startDate.IsZero() {
		if t, err := m.GetStartDate(); err == nil {
			startDate = t
		}
	}
	if startDate.IsZero() && !endDate.IsZero() {
		startDate = endDate.Add(-15 * time.Minute)
	}
	return startDate, endDate
}

func formatLine() string {
	return "─────────────────────────────────────────────────────────"
}

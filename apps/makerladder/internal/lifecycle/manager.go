package lifecycle

import (
	"context"
	"fmt"
	"log/slog"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/internal/market"
)

const (
	defaultResolutionTimeout = 10 * time.Minute
	defaultRedeemRetry       = 3
	resolutionPollInterval   = 10 * time.Second
)

// Manager handles market lifecycle including rotation and redemption.
type Manager struct {
	cfg       *config.LifecycleConfig
	marketCfg *config.MarketConfig
	sdk       *polymarket.SDK
	position  *position.Tracker

	mu            sync.Mutex
	currentSlug   string
	currentMarket *market.Market
	nextMarket    *market.Market

	// Previous market info for redeem on next opening
	prevConditionID string
	prevNegRisk     bool
}

// NewManager creates a new lifecycle manager.
func NewManager(
	cfg *config.LifecycleConfig,
	marketCfg *config.MarketConfig,
	sdk *polymarket.SDK,
	pos *position.Tracker,
) *Manager {
	return &Manager{
		cfg:         cfg,
		marketCfg:   marketCfg,
		sdk:         sdk,
		position:    pos,
		currentSlug: marketCfg.BaseSlug,
	}
}

// FindCurrentMarket locates the currently active market based on base slug and step.
func (m *Manager) FindCurrentMarket(ctx context.Context) (*market.Market, error) {
	if m.marketCfg.BaseSlug == "" {
		return nil, fmt.Errorf("base_slug is required for market rotation")
	}

	baseMarket, err := m.sdk.Markets.GetMarketBySlug(ctx, m.marketCfg.BaseSlug)
	if err != nil {
		return nil, fmt.Errorf("base market not found: %w", err)
	}

	baseEnd, err := baseMarket.GetEndDate()
	if err != nil {
		return nil, fmt.Errorf("base end date invalid: %w", err)
	}

	baseEpoch, prefix, err := parseSlugEpoch(m.marketCfg.BaseSlug)
	if err != nil {
		return nil, err
	}

	// Estimate current market offset
	now := time.Now()
	stepSeconds := m.marketCfg.StepSeconds
	if stepSeconds <= 0 {
		stepSeconds = 900 // default 15min
	}

	estimate := int64(0)
	if stepSeconds > 0 {
		estimate = (now.Unix() - baseEnd.Unix()) / stepSeconds
	}

	// Probe around the estimate (±2 for tolerance)
	offsets := []int64{estimate - 1, estimate, estimate + 1, estimate + 2}
	for _, off := range offsets {
		slug := fmt.Sprintf("%s%d", prefix, baseEpoch+(off*stepSeconds))

		mk, err := m.sdk.Markets.GetMarketBySlug(ctx, slug)
		if err != nil {
			continue
		}

		start, end := getMarketWindow(mk)
		if !start.IsZero() && !end.IsZero() {
			if !now.Before(start) && now.Before(end) {
				m.mu.Lock()
				m.currentMarket = mk
				m.currentSlug = slug
				m.mu.Unlock()

				// Update market config with current market info
				m.updateMarketConfig(mk)

				slog.Info("[lifecycle] found current market",
					"slug", slug,
					"market_id", mk.ID,
					"start", start,
					"end", end,
				)
				return mk, nil
			}
		}
	}

	return nil, fmt.Errorf("current market not found")
}

// PrepareNextMarket prepares the next market in sequence.
func (m *Manager) PrepareNextMarket(ctx context.Context) (*market.Market, error) {
	m.mu.Lock()
	currentSlug := m.currentSlug
	m.mu.Unlock()

	if currentSlug == "" {
		return nil, fmt.Errorf("current market not set")
	}

	baseEpoch, prefix, err := parseSlugEpoch(currentSlug)
	if err != nil {
		return nil, err
	}

	stepSeconds := m.marketCfg.StepSeconds
	if stepSeconds <= 0 {
		stepSeconds = 900
	}

	nextSlug := fmt.Sprintf("%s%d", prefix, baseEpoch+stepSeconds)

	mk, err := m.sdk.Markets.GetMarketBySlug(ctx, nextSlug)
	if err != nil {
		return nil, fmt.Errorf("next market not found: %w", err)
	}

	m.mu.Lock()
	m.nextMarket = mk
	m.mu.Unlock()

	slog.Info("[lifecycle] prepared next market",
		"slug", nextSlug,
		"market_id", mk.ID,
	)

	return mk, nil
}

// HandleMarketEnd handles cleanup when current market expires.
func (m *Manager) HandleMarketEnd(ctx context.Context, cancelOrders func(context.Context) error, forceFlush func()) error {
	slog.Info("[lifecycle] handling market end")

	// 1. Cancel all open orders
	if cancelOrders != nil {
		if err := cancelOrders(ctx); err != nil {
			slog.Warn("[lifecycle] failed to cancel orders", "error", err)
		}
	}

	// 2. Force flush pending merges
	if forceFlush != nil {
		forceFlush()
	}

	// 3. Wait for market resolution
	if err := m.waitForResolution(ctx); err != nil {
		slog.Warn("[lifecycle] wait for resolution failed", "error", err)
	}

	// 4. Redeem residual positions
	if err := m.redeemResidual(ctx); err != nil {
		slog.Warn("[lifecycle] redeem failed", "error", err)
	}

	return nil
}

// SwitchToNextMarket switches to the next market and updates config.
func (m *Manager) SwitchToNextMarket() (*market.Market, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.nextMarket == nil {
		return nil, fmt.Errorf("next market not prepared")
	}

	// Save previous market's condition ID for redeem on next opening
	if m.currentMarket != nil {
		m.prevConditionID = m.currentMarket.ConditionID
		m.prevNegRisk = m.currentMarket.NegRisk
		slog.Info("[lifecycle] saved previous market for redeem",
			"condition_id", m.prevConditionID,
			"neg_risk", m.prevNegRisk,
		)
	}

	// Update market config with next market info
	m.updateMarketConfigLocked(m.nextMarket)

	// Rotate markets
	m.currentMarket = m.nextMarket
	m.currentSlug = m.nextMarket.Slug
	m.nextMarket = nil

	// Reset position tracker
	m.position.Reset()

	slog.Info("[lifecycle] switched to next market",
		"market_id", m.currentMarket.ID,
		"slug", m.currentSlug,
	)

	return m.currentMarket, nil
}

// GetCurrentMarket returns the current market.
func (m *Manager) GetCurrentMarket() *market.Market {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.currentMarket
}

// IsAutoRotateEnabled returns whether auto-rotation is enabled.
func (m *Manager) IsAutoRotateEnabled() bool {
	return m.cfg != nil && m.cfg.AutoRotate
}

// GetPreviousConditionID returns the previous market's condition ID.
func (m *Manager) GetPreviousConditionID() (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.prevConditionID == "" {
		return "", false
	}
	return m.prevConditionID, m.prevNegRisk
}

// RedeemPreviousMarket redeems any remaining tokens from the previous market.
func (m *Manager) RedeemPreviousMarket(ctx context.Context) error {
	m.mu.Lock()
	conditionID := m.prevConditionID
	negRisk := m.prevNegRisk
	m.mu.Unlock()

	if conditionID == "" {
		slog.Debug("[lifecycle] no previous market to redeem")
		return nil
	}

	if m.sdk == nil || m.sdk.Polygon == nil {
		slog.Warn("[lifecycle] polygon client not available for redeem")
		return nil
	}

	slog.Info("[lifecycle] redeeming previous market tokens",
		"condition_id", conditionID,
		"neg_risk", negRisk,
	)

	conditionHash := common.HexToHash(conditionID)

	retryCount := defaultRedeemRetry
	if m.cfg != nil && m.cfg.RedeemRetry > 0 {
		retryCount = m.cfg.RedeemRetry
	}

	var lastErr error
	for i := 0; i < retryCount; i++ {
		var err error

		if negRisk {
			// For neg risk markets, we need to pass amounts
			// Use max values to redeem all possible tokens
			amounts := []*big.Int{
				new(big.Int).SetUint64(1e18), // Large amount to redeem all
				new(big.Int).SetUint64(1e18),
			}
			_, err = m.sdk.Polygon.RedeemPositionGaslessNegRisk(conditionHash, amounts)
		} else {
			_, err = m.sdk.Polygon.RedeemPositionGasless(conditionHash)
		}

		if err == nil {
			slog.Info("[lifecycle] previous market redeem completed", "condition_id", conditionID)
			// Clear previous condition ID after successful redeem
			m.mu.Lock()
			m.prevConditionID = ""
			m.prevNegRisk = false
			m.mu.Unlock()
			return nil
		}

		lastErr = err
		slog.Warn("[lifecycle] previous market redeem attempt failed",
			"attempt", i+1,
			"condition_id", conditionID,
			"error", err,
		)
		time.Sleep(time.Duration(i+1) * time.Second)
	}

	return fmt.Errorf("previous market redeem failed after %d attempts: %w", retryCount, lastErr)
}

func (m *Manager) updateMarketConfig(mk *market.Market) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.updateMarketConfigLocked(mk)
}

func (m *Manager) updateMarketConfigLocked(mk *market.Market) {
	m.marketCfg.MarketID = mk.ID
	m.marketCfg.ConditionID = mk.ConditionID

	// Get YES/NO token IDs
	yesID, noID, err := mk.GetYesNoTokenIDs()
	if err != nil {
		slog.Warn("[lifecycle] failed to get token IDs", "error", err)
		return
	}
	m.marketCfg.UpTokenID = yesID.String()
	m.marketCfg.DownTokenID = noID.String()

	// Check NegRisk (NegRisk markets have different contract interactions)
	m.marketCfg.NegRisk = mk.NegRisk
}

func (m *Manager) waitForResolution(ctx context.Context) error {
	timeout := defaultResolutionTimeout
	if m.cfg != nil && m.cfg.ResolutionTimeout != "" {
		if d, err := time.ParseDuration(m.cfg.ResolutionTimeout); err == nil {
			timeout = d
		}
	}

	ticker := time.NewTicker(resolutionPollInterval)
	defer ticker.Stop()

	timeoutCh := time.After(timeout)

	m.mu.Lock()
	marketID := ""
	if m.currentMarket != nil {
		marketID = m.currentMarket.ID
	}
	m.mu.Unlock()

	if marketID == "" {
		return fmt.Errorf("no current market to wait for")
	}

	for {
		select {
		case <-ticker.C:
			mk, err := m.sdk.Markets.GetMarket(ctx, marketID)
			if err != nil {
				slog.Warn("[lifecycle] failed to check market status", "error", err)
				continue
			}

			if mk.Closed {
				slog.Info("[lifecycle] market resolved", "market_id", marketID)
				return nil
			}

		case <-timeoutCh:
			slog.Warn("[lifecycle] resolution timeout, proceeding anyway")
			return nil

		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (m *Manager) redeemResidual(ctx context.Context) error {
	if m.sdk == nil || m.sdk.Polygon == nil {
		slog.Warn("[lifecycle] polygon client not available for redeem")
		return nil
	}

	upSize := m.position.UpSize()
	downSize := m.position.DownSize()

	if upSize == 0 && downSize == 0 {
		slog.Info("[lifecycle] no residual positions to redeem")
		return nil
	}

	slog.Info("[lifecycle] redeeming residual positions",
		"up_size", upSize,
		"down_size", downSize,
	)

	conditionID := common.HexToHash(m.marketCfg.ConditionID)

	retryCount := defaultRedeemRetry
	if m.cfg != nil && m.cfg.RedeemRetry > 0 {
		retryCount = m.cfg.RedeemRetry
	}

	var lastErr error
	for i := 0; i < retryCount; i++ {
		var err error

		if m.marketCfg.NegRisk {
			amounts := []*big.Int{
				big.NewInt(upSize),
				big.NewInt(downSize),
			}
			_, err = m.sdk.Polygon.RedeemPositionGaslessNegRisk(conditionID, amounts)
		} else {
			_, err = m.sdk.Polygon.RedeemPositionGasless(conditionID)
		}

		if err == nil {
			slog.Info("[lifecycle] redeem completed")
			m.position.Reset()
			return nil
		}

		lastErr = err
		slog.Warn("[lifecycle] redeem attempt failed",
			"attempt", i+1,
			"error", err,
		)
		time.Sleep(time.Duration(i+1) * time.Second)
	}

	return fmt.Errorf("redeem failed after %d attempts: %w", retryCount, lastErr)
}

// parseSlugEpoch extracts epoch timestamp and prefix from a market slug.
// Example: "btc-updown-15m-1768747500" -> (1768747500, "btc-updown-15m-", nil)
func parseSlugEpoch(slug string) (int64, string, error) {
	if slug == "" {
		return 0, "", fmt.Errorf("slug is empty")
	}

	idx := strings.LastIndex(slug, "-")
	if idx <= 0 || idx == len(slug)-1 {
		return 0, "", fmt.Errorf("invalid slug format: %s", slug)
	}

	prefix := slug[:idx+1]
	suffix := slug[idx+1:]

	epoch, err := strconv.ParseInt(suffix, 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("invalid epoch in slug: %s", slug)
	}

	return epoch, prefix, nil
}

// getMarketWindow returns the start and end time for a market.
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
	// Fallback: for 15m markets, estimate start as end - 15min
	if startDate.IsZero() && !endDate.IsZero() {
		startDate = endDate.Add(-15 * time.Minute)
	}

	return startDate, endDate
}

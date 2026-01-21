package marketinfo

import (
	"fmt"
	"math/big"
	"time"

	"github.com/polymarket/go-sdk/internal/market"
)

// MarketInfo is runtime market metadata resolved from Gamma.
type MarketInfo struct {
	MarketID    string
	ConditionID string
	Slug        string
	UpTokenID   string
	DownTokenID string
	NegRisk     bool
	Start       time.Time
	End         time.Time
}

func MarketInfoFromMarket(mk *market.Market) (*MarketInfo, error) {
	if mk == nil {
		return nil, fmt.Errorf("market is nil")
	}
	start, _ := mk.GetStartTime()
	end, err := mk.GetEndTime()
	if err != nil {
		return nil, err
	}
	yesID, noID, err := mk.GetYesNoTokenIDs()
	if err != nil {
		return nil, err
	}
	return &MarketInfo{
		MarketID:    mk.ID,
		Slug:        mk.Slug,
		UpTokenID:   bigIntString(yesID),
		DownTokenID: bigIntString(noID),
		ConditionID: mk.ConditionID,
		NegRisk:     mk.NegRisk,
		Start:       start,
		End:         end,
	}, nil
}

func bigIntString(v *big.Int) string {
	if v == nil {
		return ""
	}
	return v.String()
}

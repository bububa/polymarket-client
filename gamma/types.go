package gamma

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	pmtypes "github.com/bububa/polymarket-client/shared"
)

// ImageOptimization describes Gamma's optimized image metadata object.
type ImageOptimization struct {
	ID                        pmtypes.String   `json:"id"`
	ImageURLSource            string           `json:"imageUrlSource,omitempty"`
	ImageURLOptimized         string           `json:"imageUrlOptimized,omitempty"`
	ImageSizeKbSource         *pmtypes.Float64 `json:"imageSizeKbSource,omitempty"`
	ImageSizeKbOptimized      *pmtypes.Float64 `json:"imageSizeKbOptimized,omitempty"`
	ImageOptimizedComplete    *bool            `json:"imageOptimizedComplete,omitempty"`
	ImageOptimizedLastUpdated *pmtypes.Time    `json:"imageOptimizedLastUpdated,omitempty"`
	RelID                     *pmtypes.Int     `json:"relID,omitempty"`
	Field                     string           `json:"field,omitempty"`
	Relname                   string           `json:"relname,omitempty"`
}

// ClobReward describes a CLOB reward entry on a Gamma market.
type ClobReward struct {
	ID               pmtypes.String  `json:"id"`
	ConditionID      string          `json:"conditionId"`
	AssetAddress     string          `json:"assetAddress"`
	RewardsAmount    pmtypes.Float64 `json:"rewardsAmount"`
	RewardsDailyRate pmtypes.Float64 `json:"rewardsDailyRate"`
	StartDate        pmtypes.Time    `json:"startDate"`
	EndDate          *pmtypes.Time   `json:"endDate,omitempty"`
}

// FeeSchedule describes the fee schedule configured on a Gamma market.
type FeeSchedule struct {
	Rate       *pmtypes.Float64 `json:"rate,omitempty"`
	Exponent   *pmtypes.Float64 `json:"exponent,omitempty"`
	TakerOnly  *bool            `json:"takerOnly,omitempty"`
	RebateRate *pmtypes.Float64 `json:"rebateRate,omitempty"`
	Raw        json.RawMessage  `json:"-"`
}

func (f *FeeSchedule) UnmarshalJSON(data []byte) error {
	rawBuf := f.Raw[:0]
	type alias FeeSchedule
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	*f = FeeSchedule(out)
	f.Raw = append(rawBuf, data...)
	return nil
}

// MarketInstrumentKind identifies the role of a market inside a directional event.
type MarketInstrumentKind string

const (
	MarketInstrumentKindThreshold MarketInstrumentKind = "threshold"
	MarketInstrumentKindBucket    MarketInstrumentKind = "bucket"
	MarketInstrumentKindVoid      MarketInstrumentKind = "void"
)

// MarketInstrument pairs a directional market's instrument kind with its index.
type MarketInstrument struct {
	Kind  MarketInstrumentKind `json:"kind"`
	Index int                  `json:"index"`
}

// MarketMetadata describes a sports line and its external odds identifiers.
type MarketMetadata struct {
	OpticOddsPlayerID      *string          `json:"opticOddsPlayerId,omitempty"`
	GammaTeamID            *pmtypes.Int     `json:"gammaTeamId,omitempty"`
	LineFamily             string           `json:"line_family,omitempty"`
	LineKind               string           `json:"line_kind,omitempty"`
	LineAnchor             *pmtypes.Float64 `json:"line_anchor,omitempty"`
	OpticOddsFixtureID     string           `json:"opticOddsFixtureId,omitempty"`
	OpticOddsMarketID      string           `json:"opticOddsMarketId,omitempty"`
	OpticOddsMarketName    string           `json:"opticOddsMarketName,omitempty"`
	OpticOddsSelection     string           `json:"opticOddsSelection,omitempty"`
	OpticOddsPoints        *pmtypes.Float64 `json:"opticOddsPoints,omitempty"`
	OpticOddsSelectionLine string           `json:"opticOddsSelectionLine,omitempty"`
	OpticOddsTeamID        string           `json:"opticOddsTeamId,omitempty"`
}

// CryptoMarketConfigID holds the opaque Gamma identifier. Gamma encodes
// the reference as a single string, independently of the configuration object.
type CryptoMarketConfigID struct {
	Value string
}

func (id *CryptoMarketConfigID) UnmarshalText(text []byte) error {
	id.Value = string(text)
	return nil
}

func (id CryptoMarketConfigID) MarshalText() ([]byte, error) {
	return []byte(id.Value), nil
}

// CryptoMarketConfig describes the reference asset and settlement window.
type CryptoMarketConfig struct {
	ID                  string       `json:"id"`
	Asset               string       `json:"asset"`
	Duration            string       `json:"duration"`
	TWAPEnabled         bool         `json:"twapEnabled"`
	TWAPLookbackSeconds *pmtypes.Int `json:"twapLookbackSeconds,omitempty"`
}

// Market describes a Gamma market.
type Market struct {
	CryptoMarketConfigID *CryptoMarketConfigID `json:"cryptoMarketConfigId,omitempty"`
	CryptoMarketConfig   *CryptoMarketConfig   `json:"cryptoMarketConfig,omitempty"`

	MarketMetadata               *MarketMetadata      `json:"marketMetadata,omitempty"`
	ID                           pmtypes.Int          `json:"id"`
	Question                     string               `json:"question"`
	ConditionID                  string               `json:"conditionId"`
	Slug                         string               `json:"slug"`
	Description                  string               `json:"description"`
	ResolutionSource             string               `json:"resolutionSource"`
	EndDate                      pmtypes.Time         `json:"endDate"`
	StartDate                    pmtypes.Time         `json:"startDate"`
	Image                        string               `json:"image"`
	Icon                         string               `json:"icon"`
	Active                       bool                 `json:"active"`
	Closed                       bool                 `json:"closed"`
	Archived                     bool                 `json:"archived"`
	Resolved                     bool                 `json:"resolved"`
	New                          bool                 `json:"new"`
	Featured                     bool                 `json:"featured"`
	Restricted                   bool                 `json:"restricted"`
	Liquidity                    pmtypes.Float64      `json:"liquidity"`
	Volume                       pmtypes.Float64      `json:"volume"`
	OpenInterest                 pmtypes.Float64      `json:"openInterest"`
	VolumeNum                    pmtypes.Float64      `json:"volumeNum"`
	LiquidityNum                 pmtypes.Float64      `json:"liquidityNum"`
	EndDateISO                   pmtypes.Time         `json:"endDateIso"`
	StartDateISO                 pmtypes.Time         `json:"startDateIso"`
	CreatedAt                    pmtypes.Time         `json:"createdAt"`
	UpdatedAt                    pmtypes.Time         `json:"updatedAt"`
	CreationDate                 pmtypes.Time         `json:"creationDate"`
	PublishedAt                  pmtypes.Time         `json:"published_at"`
	CreatedBy                    pmtypes.Int          `json:"createdBy"`
	UpdatedBy                    pmtypes.Int          `json:"updatedBy"`
	Ready                        bool                 `json:"ready"`
	Funded                       bool                 `json:"funded"`
	AcceptingOrders              bool                 `json:"acceptingOrders"`
	AcceptingOrdersTimestamp     pmtypes.Time         `json:"acceptingOrdersTimestamp"`
	EnableOrderBook              bool                 `json:"enableOrderBook"`
	MinimumOrderSize             pmtypes.Float64      `json:"minimumOrderSize"`
	MinimumTickSize              pmtypes.Float64      `json:"minimumTickSize"`
	QuestionID                   pmtypes.String       `json:"questionID"`
	FPmm                         string               `json:"fpmm"`
	NotificationsEnabled         bool                 `json:"notificationsEnabled"`
	NegRisk                      bool                 `json:"negRisk"`
	NegRiskMarketID              pmtypes.String       `json:"negRiskMarketID"`
	NegRiskRequestID             pmtypes.String       `json:"negRiskRequestID"`
	Competitive                  pmtypes.Float64      `json:"competitive"`
	RewardsMinSize               pmtypes.Float64      `json:"rewardsMinSize"`
	RewardsMaxSpread             pmtypes.Float64      `json:"rewardsMaxSpread"`
	Spread                       pmtypes.Float64      `json:"spread"`
	LastTradePrice               pmtypes.Float64      `json:"lastTradePrice"`
	BestBid                      pmtypes.Float64      `json:"bestBid"`
	BestAsk                      pmtypes.Float64      `json:"bestAsk"`
	OneDayPriceChange            pmtypes.Float64      `json:"oneDayPriceChange"`
	OneHourPriceChange           pmtypes.Float64      `json:"oneHourPriceChange"`
	OneWeekPriceChange           pmtypes.Float64      `json:"oneWeekPriceChange"`
	OneMonthPriceChange          pmtypes.Float64      `json:"oneMonthPriceChange"`
	OneYearPriceChange           pmtypes.Float64      `json:"oneYearPriceChange"`
	Outcomes                     pmtypes.StringSlice  `json:"outcomes"`
	OutcomePrices                pmtypes.MarketPrices `json:"outcomePrices"`
	ClobTokenIDs                 pmtypes.StringSlice  `json:"clobTokenIds"`
	Version                      string               `json:"version"`
	PositionIDs                  pmtypes.StringSlice  `json:"positionIds"`
	OnchainEventID               string               `json:"onchainEventId,omitempty"`
	RequestID                    string               `json:"requestId,omitempty"`
	ComboStatus                  string               `json:"comboStatus,omitempty"`
	ResolutionStatus             string               `json:"resolutionStatus"`
	UMAResolutionStatus          string               `json:"umaResolutionStatus"`
	ResolvedBy                   string               `json:"resolvedBy,omitempty"`
	ClosedTime                   *pmtypes.Time        `json:"closedTime,omitempty"`
	TakerDelayMs                 *pmtypes.Int         `json:"takerDelayMs,omitempty"`
	FeesEnabled                  *bool                `json:"feesEnabled,omitempty"`
	FeeType                      string               `json:"feeType,omitempty"`
	MakerRebatesFeeShareBps      *pmtypes.Float64     `json:"makerRebatesFeeShareBps,omitempty"`
	FeeSchedule                  *FeeSchedule         `json:"feeSchedule,omitempty"`
	CLOBRewards                  []ClobReward         `json:"clobRewards,omitempty"`
	HoldingRewardsEnabled        *bool                `json:"holdingRewardsEnabled,omitempty"`
	RFQEnabled                   *bool                `json:"rfqEnabled,omitempty"`
	SportsMarketType             string               `json:"sportsMarketType,omitempty"`
	Line                         *pmtypes.Float64     `json:"line,omitempty"`
	GameID                       string               `json:"gameId,omitempty"`
	GameStartTime                *pmtypes.Time        `json:"gameStartTime,omitempty"`
	Tags                         []Tag                `json:"tags"`
	Events                       []Event              `json:"events"`
	Rewards                      []Reward             `json:"rewards"`
	Category                     string               `json:"category"`
	Subcategory                  string               `json:"subcategory"`
	SortBy                       string               `json:"sortBy"`
	IsTemplate                   bool                 `json:"isTemplate"`
	TemplateVariables            string               `json:"templateVariables"`
	MarketType                   string               `json:"marketType"`
	GroupItemTitle               string               `json:"groupItemTitle"`
	GroupItemThreshold           pmtypes.String       `json:"groupItemThreshold"`
	OrderPriceMinTickSize        pmtypes.Float64      `json:"orderPriceMinTickSize"`
	OrderMinSize                 pmtypes.Float64      `json:"orderMinSize"`
	Volume24hr                   pmtypes.Float64      `json:"volume24hr"`
	Volume1wk                    pmtypes.Float64      `json:"volume1wk"`
	Volume1mo                    pmtypes.Float64      `json:"volume1mo"`
	Volume1yr                    pmtypes.Float64      `json:"volume1yr"`
	LiquidityClob                pmtypes.Float64      `json:"liquidityClob"`
	VolumeClob                   pmtypes.Float64      `json:"volumeClob"`
	Volume24hrClob               pmtypes.Float64      `json:"volume24hrClob,omitempty"`
	Volume1wkClob                pmtypes.Float64      `json:"volume1wkClob,omitempty"`
	Volume1moClob                pmtypes.Float64      `json:"volume1moClob,omitempty"`
	Volume1yrClob                pmtypes.Float64      `json:"volume1yrClob,omitempty"`
	AutomaticallyResolved        *bool                `json:"automaticallyResolved,omitempty"`
	EventStartTime               *pmtypes.Time        `json:"eventStartTime,omitempty"`
	CYOM                         *bool                `json:"cyom,omitempty"`
	ImageOptimized               *ImageOptimization   `json:"imageOptimized,omitempty"`
	IconOptimized                *ImageOptimization   `json:"iconOptimized,omitempty"`
	UMAEndDate                   *pmtypes.Time        `json:"umaEndDate,omitempty"`
	UMABond                      pmtypes.String       `json:"umaBond,omitempty"`
	UMAReward                    pmtypes.String       `json:"umaReward,omitempty"`
	CustomLiveness               pmtypes.Int64        `json:"customLiveness,omitempty"`
	InstrumentKind               string               `json:"instrumentKind,omitempty"`
	InstrumentIndex              *pmtypes.Int         `json:"instrumentIndex,omitempty"`
	Raw                          json.RawMessage      `json:"-"`
	AutomaticallyActive          *bool                `json:"automaticallyActive,omitempty"`
	Categories                   []Category           `json:"categories,omitempty"`
	ChartColor                   *string              `json:"chartColor,omitempty"`
	ClearBookOnStart             *bool                `json:"clearBookOnStart,omitempty"`
	CommentsEnabled              *bool                `json:"commentsEnabled,omitempty"`
	Creator                      *string              `json:"creator,omitempty"`
	CurationOrder                *pmtypes.Int         `json:"curationOrder,omitempty"`
	DenominationToken            *string              `json:"denominationToken,omitempty"`
	Deploying                    *bool                `json:"deploying,omitempty"`
	DeployingTimestamp           *pmtypes.Time        `json:"deployingTimestamp,omitempty"`
	DisqusThread                 *string              `json:"disqusThread,omitempty"`
	Fee                          *pmtypes.String      `json:"fee,omitempty"`
	FormatType                   *string              `json:"formatType,omitempty"`
	FundedTimestamp              *pmtypes.Time        `json:"fundedTimestamp,omitempty"`
	GroupItemRange               *string              `json:"groupItemRange,omitempty"`
	HasReviewedDates             *bool                `json:"hasReviewedDates,omitempty"`
	LowerBound                   *pmtypes.String      `json:"lowerBound,omitempty"`
	LowerBoundDate               *string              `json:"lowerBoundDate,omitempty"`
	MailchimpTag                 *string              `json:"mailchimpTag,omitempty"`
	ManualActivation             *bool                `json:"manualActivation,omitempty"`
	MarketGroup                  *pmtypes.Int         `json:"marketGroup,omitempty"`
	NegRiskOther                 *bool                `json:"negRiskOther,omitempty"`
	PastSlugs                    *string              `json:"pastSlugs,omitempty"`
	PendingDeployment            *bool                `json:"pendingDeployment,omitempty"`
	ReadyForCron                 *bool                `json:"readyForCron,omitempty"`
	ReadyTimestamp               *pmtypes.Time        `json:"readyTimestamp,omitempty"`
	ScheduledDeploymentTimestamp *pmtypes.Time        `json:"scheduledDeploymentTimestamp,omitempty"`
	Score                        *pmtypes.Int         `json:"score,omitempty"`
	SeriesColor                  *string              `json:"seriesColor,omitempty"`
	ShortOutcomes                *string              `json:"shortOutcomes,omitempty"`
	ShowGMPOutcome               *bool                `json:"showGmpOutcome,omitempty"`
	ShowGMPSeries                *bool                `json:"showGmpSeries,omitempty"`
	SponsorImage                 *string              `json:"sponsorImage,omitempty"`
	SponsorName                  *string              `json:"sponsorName,omitempty"`
	TeamAID                      *string              `json:"teamAID,omitempty"`
	TeamBID                      *string              `json:"teamBID,omitempty"`
	TwitterCardImage             *string              `json:"twitterCardImage,omitempty"`
	UMAEndDateISO                *string              `json:"umaEndDateIso,omitempty"`
	UMAResolutionStatuses        *string              `json:"umaResolutionStatuses,omitempty"`
	UpperBound                   *pmtypes.String      `json:"upperBound,omitempty"`
	UpperBoundDate               *string              `json:"upperBoundDate,omitempty"`
	WideFormat                   *bool                `json:"wideFormat,omitempty"`
	XAxisValue                   *string              `json:"xAxisValue,omitempty"`
	YAxisValue                   *string              `json:"yAxisValue,omitempty"`

	InternalUsers            []InternalUser  `json:"internalUsers,omitempty"`
	Markets                  []RelatedMarket `json:"markets,omitempty"`
	TradingEligible          *bool           `json:"tradingEligible,omitempty"`
	ResolutionMechanism      *string         `json:"resolutionMechanism,omitempty"`
	FallbackResolutionType   *string         `json:"fallbackResolutionType,omitempty"`
	Approved                 *bool           `json:"approved,omitempty"`
	SubmittedBy              *string         `json:"submitted_by,omitempty"`
	CategoryMailchimpTag     *string         `json:"categoryMailchimpTag,omitempty"`
	SentDiscord              *bool           `json:"sentDiscord,omitempty"`
	TwitterCardLastRefreshed *string         `json:"twitterCardLastRefreshed,omitempty"`
	TwitterCardLastValidated *string         `json:"twitterCardLastValidated,omitempty"`
	TwitterCardLocation      *string         `json:"twitterCardLocation,omitempty"`
}

// Instrument returns the market's directional instrument metadata when both
// InstrumentKind and InstrumentIndex are present, or nil otherwise.
func (m *Market) Instrument() *MarketInstrument {
	if m == nil {
		return nil
	}
	kind := MarketInstrumentKind(strings.ToLower(strings.TrimSpace(m.InstrumentKind)))
	if kind == "" || m.InstrumentIndex == nil {
		return nil
	}
	return &MarketInstrument{
		Kind:  kind,
		Index: int(*m.InstrumentIndex),
	}
}

// OutcomeAssetIDs selects the trading outcome asset IDs according to the official
// Polymarket Protocol V2 rule: always inspect Market.Version first, even when both
// clobTokenIds and positionIds are present.
//   - version == "v2" -> PositionIDs
//   - version == "v1" -> ClobTokenIDs
func (m *Market) OutcomeAssetIDs() ([]string, error) {
	if m == nil {
		return nil, errors.New("gamma: market is nil")
	}
	switch strings.ToLower(strings.TrimSpace(m.Version)) {
	case "v2":
		if len(m.PositionIDs) == 0 {
			return nil, errors.New("gamma: v2 market has no positionIds")
		}
		return append([]string(nil), m.PositionIDs...), nil
	case "v1":
		if len(m.ClobTokenIDs) == 0 {
			return nil, errors.New("gamma: v1 market has no clobTokenIds")
		}
		return append([]string(nil), m.ClobTokenIDs...), nil
	case "":
		return nil, errors.New("gamma: market version is missing")
	default:
		return nil, fmt.Errorf("gamma: unsupported market version %q", m.Version)
	}
}

// OutcomeAsset associates an outcome with its tradable protocol-specific ID.
type OutcomeAsset struct {
	Label   string
	AssetID string
	Price   *pmtypes.Float64
}

// OutcomeAssets pairs the wire arrays by index, rejecting incomplete mappings.
func (m *Market) OutcomeAssets() ([]OutcomeAsset, error) {
	ids, err := m.OutcomeAssetIDs()
	if err != nil {
		return nil, err
	}
	if len(m.Outcomes) != len(ids) || (len(m.OutcomePrices) != 0 && len(m.OutcomePrices) != len(ids)) {
		return nil, errors.New("gamma: mismatched outcome, asset ID or price counts")
	}
	assets := make([]OutcomeAsset, len(ids))
	for i, id := range ids {
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("gamma: missing asset ID for outcome %d", i)
		}
		assets[i] = OutcomeAsset{Label: m.Outcomes[i], AssetID: id}
		if len(m.OutcomePrices) != 0 && m.OutcomePrices[i] != nil {
			assets[i].Price = new(*m.OutcomePrices[i])
		}
	}
	return assets, nil
}

// Event describes a Gamma event.
type Event struct {
	USID                   string             `json:"usId,omitempty"`
	MaxMarketCount         *pmtypes.Int       `json:"maxMarketCount,omitempty"`
	ID                     pmtypes.Int        `json:"id"`
	Ticker                 string             `json:"ticker"`
	Slug                   string             `json:"slug"`
	Title                  string             `json:"title"`
	Subtitle               string             `json:"subtitle"`
	Description            string             `json:"description"`
	ResolutionSource       string             `json:"resolutionSource"`
	StartDate              pmtypes.Time       `json:"startDate"`
	CreationDate           pmtypes.Time       `json:"creationDate"`
	EndDate                pmtypes.Time       `json:"endDate"`
	Image                  string             `json:"image"`
	Icon                   string             `json:"icon"`
	Active                 bool               `json:"active"`
	Closed                 bool               `json:"closed"`
	Archived               bool               `json:"archived"`
	New                    bool               `json:"new"`
	Featured               bool               `json:"featured"`
	Restricted             bool               `json:"restricted"`
	Liquidity              pmtypes.Float64    `json:"liquidity"`
	Volume                 pmtypes.Float64    `json:"volume"`
	OpenInterest           pmtypes.Float64    `json:"openInterest"`
	SortBy                 string             `json:"sortBy"`
	Category               string             `json:"category"`
	Subcategory            string             `json:"subcategory"`
	IsTemplate             bool               `json:"isTemplate"`
	TemplateVariables      string             `json:"templateVariables"`
	PublishedAt            pmtypes.Time       `json:"published_at"`
	CreatedAt              pmtypes.Time       `json:"createdAt"`
	UpdatedAt              pmtypes.Time       `json:"updatedAt"`
	CreatedBy              pmtypes.String     `json:"createdBy"`
	UpdatedBy              pmtypes.String     `json:"updatedBy"`
	Version                string             `json:"version,omitempty"`
	ModuleType             string             `json:"moduleType,omitempty"`
	Competitive            pmtypes.Float64    `json:"competitive"`
	Volume24hr             pmtypes.Float64    `json:"volume24hr"`
	Volume1wk              pmtypes.Float64    `json:"volume1wk"`
	Volume1mo              pmtypes.Float64    `json:"volume1mo"`
	Volume1yr              pmtypes.Float64    `json:"volume1yr"`
	LiquidityClob          pmtypes.Float64    `json:"liquidityClob"`
	NegRisk                bool               `json:"negRisk"`
	NegRiskMarketID        string             `json:"negRiskMarketID,omitempty"`
	NegRiskFeeBips         *pmtypes.Int       `json:"negRiskFeeBips,omitempty"`
	EnableNegRisk          *bool              `json:"enableNegRisk,omitempty"`
	EnableOrderBook        *bool              `json:"enableOrderBook,omitempty"`
	Ended                  *bool              `json:"ended,omitempty"`
	Live                   *bool              `json:"live,omitempty"`
	CYOM                   *bool              `json:"cyom,omitempty"`
	ClosedTime             *pmtypes.Time      `json:"closedTime,omitempty"`
	StartTime              *pmtypes.Time      `json:"startTime,omitempty"`
	EventDate              string             `json:"eventDate,omitempty"`
	EventWeek              *pmtypes.Int       `json:"eventWeek,omitempty"`
	FinishedTimestamp      *pmtypes.Time      `json:"finishedTimestamp,omitempty"`
	ParentEventID          *pmtypes.Int       `json:"parentEventId,omitempty"`
	GameID                 *pmtypes.Int       `json:"gameId,omitempty"`
	GameStatus             string             `json:"gameStatus,omitempty"`
	Score                  string             `json:"score,omitempty"`
	Elapsed                string             `json:"elapsed,omitempty"`
	Period                 string             `json:"period,omitempty"`
	Sport                  string             `json:"-"`
	SportObj               *SportsMetadata    `json:"-"`
	FeaturedImage          string             `json:"featuredImage,omitempty"`
	ImageOptimized         *ImageOptimization `json:"imageOptimized,omitempty"`
	IconOptimized          *ImageOptimization `json:"iconOptimized,omitempty"`
	FeaturedImageOptimized *ImageOptimization `json:"featuredImageOptimized,omitempty"`

	EventMetadata    map[string]json.RawMessage `json:"eventMetadata,omitempty"`
	Chats            []Chat                     `json:"chats,omitempty"`
	Templates        []Template                 `json:"templates,omitempty"`
	BestLines        []BestLine                 `json:"bestLines,omitempty"`
	ExternalPartners []EventExternalPartner     `json:"externalPartners,omitempty"`
	EventCreators    []EventCreator             `json:"eventCreators,omitempty"`
	Collections      []Collection               `json:"collections,omitempty"`
	Categories       []Category                 `json:"categories,omitempty"`

	Teams                        []Team           `json:"teams,omitempty"`
	CommentCount                 pmtypes.Int      `json:"commentCount"`
	Markets                      []Market         `json:"markets"`
	Tags                         []Tag            `json:"tags"`
	Series                       []Series         `json:"series"`
	Raw                          json.RawMessage  `json:"-"`
	AutomaticallyActive          *bool            `json:"automaticallyActive,omitempty"`
	AutomaticallyResolved        *bool            `json:"automaticallyResolved,omitempty"`
	CantEstimate                 *bool            `json:"cantEstimate,omitempty"`
	CarouselMap                  *string          `json:"carouselMap,omitempty"`
	CommentsEnabled              *bool            `json:"commentsEnabled,omitempty"`
	Deploying                    *bool            `json:"deploying,omitempty"`
	DeployingTimestamp           *pmtypes.Time    `json:"deployingTimestamp,omitempty"`
	DisqusThread                 *string          `json:"disqusThread,omitempty"`
	EstimateValue                *bool            `json:"estimateValue,omitempty"`
	EstimatedValue               *pmtypes.String  `json:"estimatedValue,omitempty"`
	FeaturedOrder                *pmtypes.Int     `json:"featuredOrder,omitempty"`
	GMPChartMode                 *string          `json:"gmpChartMode,omitempty"`
	PendingDeployment            *bool            `json:"pendingDeployment,omitempty"`
	ScheduledDeploymentTimestamp *pmtypes.Time    `json:"scheduledDeploymentTimestamp,omitempty"`
	SeriesSlug                   *string          `json:"seriesSlug,omitempty"`
	ShowAllOutcomes              *bool            `json:"showAllOutcomes,omitempty"`
	ShowMarketImages             *bool            `json:"showMarketImages,omitempty"`
	SpreadsMainLine              *pmtypes.Float64 `json:"spreadsMainLine,omitempty"`
	SubEvents                    []string         `json:"subEvents,omitempty"`
	TotalsMainLine               *pmtypes.Float64 `json:"totalsMainLine,omitempty"`
	TweetCount                   *pmtypes.Int     `json:"tweetCount,omitempty"`

	InternalUsers         []InternalUser `json:"internalUsers,omitempty"`
	CountryName           *string        `json:"countryName,omitempty"`
	ElectionType          *string        `json:"electionType,omitempty"`
	Color                 *string        `json:"color,omitempty"`
	SportsradarMatchID    *string        `json:"sportsradarMatchId,omitempty"`
	HomeTeamName          *string        `json:"homeTeamName,omitempty"`
	AwayTeamName          *string        `json:"awayTeamName,omitempty"`
	TurnProviderID        *string        `json:"turnProviderId,omitempty"`
	LastHighlight         *string        `json:"lastHighlight,omitempty"`
	LastHighlightType     *string        `json:"lastHighlightType,omitempty"`
	CumulativeMarkets     *bool          `json:"cumulativeMarkets,omitempty"`
	RescheduledFromGameID *pmtypes.Int   `json:"rescheduledFromGameId,omitempty"`
	LastHighlightAt       *pmtypes.Time  `json:"lastHighlightAt,omitempty"`
	TagLabels             []string       `json:"tag_labels,omitempty"`
	TagSlugs              []string       `json:"tag_slugs,omitempty"`
	NegRiskAugmented      *bool          `json:"negRiskAugmented,omitempty"`
	ParentEvent           *string        `json:"parentEvent,omitempty"`
}

// Series describes a Gamma series.
type Series struct {
	ID                pmtypes.Int     `json:"id"`
	Ticker            string          `json:"ticker"`
	Slug              string          `json:"slug"`
	Title             string          `json:"title"`
	Subtitle          string          `json:"subtitle"`
	Description       string          `json:"description"`
	Image             string          `json:"image"`
	Icon              string          `json:"icon"`
	Active            bool            `json:"active"`
	Closed            bool            `json:"closed"`
	Archived          bool            `json:"archived"`
	SeriesType        string          `json:"seriesType,omitempty"`
	Recurrence        string          `json:"recurrence,omitempty"`
	Volume            pmtypes.Float64 `json:"volume"`
	Volume24hr        pmtypes.Float64 `json:"volume24hr,omitempty"`
	Liquidity         pmtypes.Float64 `json:"liquidity"`
	CommentCount      pmtypes.Int     `json:"commentCount,omitempty"`
	TemplateVariables *bool           `json:"templateVariables,omitempty"`
	StartDate         pmtypes.Time    `json:"startDate"`
	EndDate           pmtypes.Time    `json:"endDate"`
	CreatedAt         pmtypes.Time    `json:"createdAt"`
	UpdatedAt         pmtypes.Time    `json:"updatedAt"`
	Chats             []Chat          `json:"chats,omitempty"`
	Collections       []Collection    `json:"collections,omitempty"`
	Categories        []Category      `json:"categories,omitempty"`
	Events            []Event         `json:"events"`
	Tags              []Tag           `json:"tags"`
	Raw               json.RawMessage `json:"-"`
	CGAssetName       *string         `json:"cgAssetName,omitempty"`
	CommentsEnabled   *bool           `json:"commentsEnabled,omitempty"`
	Competitive       *string         `json:"competitive,omitempty"`
	CreatedBy         *string         `json:"createdBy,omitempty"`
	Featured          *bool           `json:"featured,omitempty"`
	IsTemplate        *bool           `json:"isTemplate,omitempty"`
	Layout            *string         `json:"layout,omitempty"`
	New               *bool           `json:"new,omitempty"`
	PublishedAt       *pmtypes.Time   `json:"publishedAt,omitempty"`
	PythTokenID       *string         `json:"pythTokenID,omitempty"`
	Restricted        *bool           `json:"restricted,omitempty"`
	Score             *pmtypes.Int    `json:"score,omitempty"`
	UpdatedBy         *string         `json:"updatedBy,omitempty"`
}

// Tag describes a Gamma tag.
type Tag struct {
	ID                pmtypes.Int     `json:"id"`
	Label             string          `json:"label"`
	Slug              string          `json:"slug"`
	ForceShow         bool            `json:"forceShow"`
	PublishedAt       pmtypes.Time    `json:"publishedAt"`
	CreatedBy         pmtypes.Int     `json:"createdBy"`
	UpdatedBy         pmtypes.Int     `json:"updatedBy"`
	CreatedAt         pmtypes.Time    `json:"createdAt"`
	UpdatedAt         pmtypes.Time    `json:"updatedAt"`
	ForceHide         bool            `json:"forceHide"`
	IsCarousel        bool            `json:"isCarousel"`
	ActiveEventsCount *pmtypes.Int    `json:"activeEventsCount,omitempty"`
	Templates         []Template      `json:"templates,omitempty"`
	Raw               json.RawMessage `json:"-"`
}

// TagRelationship describes a ranked relationship between two tags.
type TagRelationship struct {
	ID           pmtypes.Int `json:"id"`
	TagID        pmtypes.Int `json:"tagID"`
	RelatedTagID pmtypes.Int `json:"relatedTagID"`
	Rank         pmtypes.Int `json:"rank"`
}

// Reward describes a Gamma market reward configuration.
type Reward struct {
	ID           pmtypes.Int     `json:"id"`
	AssetAddress string          `json:"assetAddress"`
	StartDate    pmtypes.Time    `json:"startDate"`
	EndDate      pmtypes.Time    `json:"endDate"`
	RatePerDay   pmtypes.Float64 `json:"ratePerDay"`
	TotalRewards pmtypes.Float64 `json:"totalRewards"`
	Raw          json.RawMessage `json:"-"`
}

func (r *Reward) UnmarshalJSON(data []byte) error {
	rawBuf := r.Raw[:0]
	type alias Reward
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	*r = Reward(out)
	r.Raw = append(rawBuf, data...)
	return nil
}

// SearchTag describes a tag facet returned by GET /public-search.
type SearchTag struct {
	ID         pmtypes.String `json:"id"`
	Label      string         `json:"label"`
	Slug       string         `json:"slug"`
	EventCount pmtypes.Int    `json:"event_count"`
}

// SearchPagination describes pagination metadata returned by GET /public-search.
type SearchPagination struct {
	HasMore      bool        `json:"hasMore"`
	TotalResults pmtypes.Int `json:"totalResults"`
}

// SearchResults contains public search matches from GET /public-search.
type SearchResults struct {
	Markets    []Market          `json:"markets"`
	Events     []Event           `json:"events"`
	Series     []Series          `json:"series"`
	Tags       []SearchTag       `json:"tags"`
	Profiles   []Profile         `json:"profiles"`
	Pagination *SearchPagination `json:"pagination,omitempty"`
}

// SportsMetadata describes a sport returned by GET /sports.
type SportsMetadata struct {
	PrimaryTagID *pmtypes.Int  `json:"primaryTagId,omitempty"`
	ID           pmtypes.Int   `json:"id"`
	Sport        string        `json:"sport"`
	Name         string        `json:"name"`
	Slug         string        `json:"slug"`
	Label        string        `json:"label"`
	TagID        pmtypes.Int   `json:"tagId"`
	CreatedAt    pmtypes.Time  `json:"createdAt"`
	Image        string        `json:"image"`
	Resolution   string        `json:"resolution"`
	Ordering     string        `json:"ordering"`
	Tags         string        `json:"tags"`
	Series       string        `json:"series"`
	UpdatedAt    *pmtypes.Time `json:"updatedAt,omitempty"`
}

// ResolvedColor contains the team colors for light and dark themes.
type ResolvedColor struct {
	Light string `json:"light"`
	Dark  string `json:"dark"`
}

// Team describes a sports team returned by GET /teams.
type Team struct {
	ResolvedColor *ResolvedColor `json:"resolvedColor,omitempty"`
	ID            pmtypes.Int    `json:"id"`
	ProviderID    *pmtypes.Int   `json:"providerId,omitempty"`
	Name          string         `json:"name"`
	League        string         `json:"league"`
	Record        string         `json:"record"`
	Sport         string         `json:"sport"`
	Logo          string         `json:"logo"`
	Abbreviation  string         `json:"abbreviation"`
	Alias         string         `json:"alias"`
	Image         string         `json:"image"`
	Color         string         `json:"color,omitempty"`
	Ordering      string         `json:"ordering,omitempty"`
	CreatedAt     pmtypes.Time   `json:"createdAt"`
	UpdatedAt     pmtypes.Time   `json:"updatedAt"`
}

// CommentPosition describes a user's position attached to a CommentProfile.
type CommentPosition struct {
	TokenID      pmtypes.String `json:"tokenId,omitempty"`
	PositionSize pmtypes.String `json:"positionSize,omitempty"`
}

// CommentProfile describes the author profile embedded in a Gamma comment or reaction.
type CommentProfile struct {
	Name                  string             `json:"name,omitempty"`
	Pseudonym             string             `json:"pseudonym,omitempty"`
	DisplayUsernamePublic *bool              `json:"displayUsernamePublic,omitempty"`
	Bio                   string             `json:"bio,omitempty"`
	IsMod                 *bool              `json:"isMod,omitempty"`
	IsCreator             *bool              `json:"isCreator,omitempty"`
	ProxyWallet           string             `json:"proxyWallet,omitempty"`
	BaseAddress           string             `json:"baseAddress,omitempty"`
	ProfileImage          string             `json:"profileImage,omitempty"`
	ProfileImageOptimized *ImageOptimization `json:"profileImageOptimized,omitempty"`
	Positions             []CommentPosition  `json:"positions,omitempty"`
}

// Reaction describes a reaction attached to a Gamma comment.
type Reaction struct {
	ID           pmtypes.String  `json:"id"`
	CommentID    *pmtypes.Int    `json:"commentID,omitempty"`
	ReactionType string          `json:"reactionType,omitempty"`
	Icon         string          `json:"icon,omitempty"`
	UserAddress  string          `json:"userAddress,omitempty"`
	CreatedAt    *pmtypes.Time   `json:"createdAt,omitempty"`
	Profile      *CommentProfile `json:"profile,omitempty"`
}

// CommentMedia describes media attached to a Gamma comment.
type CommentMedia struct {
	ID              pmtypes.String `json:"id"`
	CommentID       *pmtypes.Int   `json:"commentID,omitempty"`
	Provider        string         `json:"provider,omitempty"`
	ProviderMediaID string         `json:"providerMediaId,omitempty"`
	URL             string         `json:"url,omitempty"`
	MediaType       string         `json:"mediaType,omitempty"`
	AltText         string         `json:"altText,omitempty"`
	CreatedAt       *pmtypes.Time  `json:"createdAt,omitempty"`
}

// Comment describes a Gamma comment matching the official Gamma comment schema.
type Comment struct {
	ID               pmtypes.String  `json:"id"`
	Body             string          `json:"body,omitempty"`
	ParentEntityType string          `json:"parentEntityType,omitempty"`
	ParentEntityID   *pmtypes.Int    `json:"parentEntityID,omitempty"`
	ParentCommentID  *pmtypes.String `json:"parentCommentID,omitempty"`
	UserAddress      string          `json:"userAddress,omitempty"`
	ReplyAddress     string          `json:"replyAddress,omitempty"`
	CreatedAt        pmtypes.Time    `json:"createdAt"`
	UpdatedAt        pmtypes.Time    `json:"updatedAt"`
	Media            []CommentMedia  `json:"media,omitempty"`
	Profile          *CommentProfile `json:"profile,omitempty"`
	Reactions        []Reaction      `json:"reactions,omitempty"`
	ReportCount      pmtypes.Int     `json:"reportCount"`
	ReactionCount    pmtypes.Int     `json:"reactionCount"`
	TradeAsset       string          `json:"tradeAsset,omitempty"`
	Raw              json.RawMessage `json:"-"`
}

// CommentKeysetPage contains a cursor-paginated comment page from GET /comments/keyset.
type CommentKeysetPage struct {
	Comments   []Comment `json:"comments"`
	NextCursor string    `json:"next_cursor"`
}

// PublicProfileUser describes an associated user entry inside PublicProfile.
type PublicProfileUser struct {
	ID           string `json:"id"`
	CommunityMod bool   `json:"communityMod"`
	Creator      bool   `json:"creator"`
	Mod          bool   `json:"mod"`
}

// Profile describes a user profile returned inside GET /public-search results.
type Profile struct {
	ID                     pmtypes.String     `json:"id,omitempty"`
	Name                   string             `json:"name,omitempty"`
	User                   *pmtypes.Int       `json:"user,omitempty"`
	Referral               string             `json:"referral,omitempty"`
	CreatedBy              *pmtypes.Int       `json:"createdBy,omitempty"`
	UpdatedBy              *pmtypes.Int       `json:"updatedBy,omitempty"`
	CreatedAt              *pmtypes.Time      `json:"createdAt,omitempty"`
	UpdatedAt              *pmtypes.Time      `json:"updatedAt,omitempty"`
	UTMSource              string             `json:"utmSource,omitempty"`
	UTMMedium              string             `json:"utmMedium,omitempty"`
	UTMCampaign            string             `json:"utmCampaign,omitempty"`
	UTMContent             string             `json:"utmContent,omitempty"`
	UTMTerm                string             `json:"utmTerm,omitempty"`
	WalletActivated        *bool              `json:"walletActivated,omitempty"`
	Pseudonym              string             `json:"pseudonym,omitempty"`
	DisplayUsernamePublic  bool               `json:"displayUsernamePublic"`
	ProfileImage           string             `json:"profileImage,omitempty"`
	Bio                    string             `json:"bio,omitempty"`
	ProxyWallet            string             `json:"proxyWallet,omitempty"`
	ProfileImageOptimized  *ImageOptimization `json:"profileImageOptimized,omitempty"`
	IsCloseOnly            *bool              `json:"isCloseOnly,omitempty"`
	IsCertReq              *bool              `json:"isCertReq,omitempty"`
	CertReqDate            *pmtypes.Time      `json:"certReqDate,omitempty"`
	DiscordUsername        string             `json:"discordUsername,omitempty"`
	XUsername              string             `json:"xUsername,omitempty"`
	VerifiedBadge          bool               `json:"verifiedBadge"`
	DubPartnerID           string             `json:"dubPartnerId,omitempty"`
	TermsAcceptedAt        *pmtypes.Time      `json:"termsAcceptedAt,omitempty"`
	ViewOnlyAcknowledgedAt *pmtypes.Time      `json:"viewOnlyAcknowledgedAt,omitempty"`
	IsReferralRestricted   *bool              `json:"isReferralRestricted,omitempty"`
	Raw                    json.RawMessage    `json:"-"`
}

func (p *Profile) UnmarshalJSON(data []byte) error {
	rawBuf := p.Raw[:0]
	type alias Profile
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	*p = Profile(out)
	p.Raw = append(rawBuf, data...)
	return nil
}

// PublicProfile describes a public user profile returned by GET /public-profile.
type PublicProfile struct {
	Address                  string              `json:"address"`
	Name                     string              `json:"name"`
	Username                 string              `json:"username"`
	Pseudonym                string              `json:"pseudonym"`
	Bio                      string              `json:"bio"`
	ProfileImage             string              `json:"profileImage"`
	ProfileImageOptimized    string              `json:"-"`
	ProfileImageOptimizedObj *ImageOptimization  `json:"-"`
	DisplayUsernamePublic    bool                `json:"displayUsernamePublic"`
	ProxyWallet              string              `json:"proxyWallet"`
	Wallet                   string              `json:"wallet"`
	Users                    []PublicProfileUser `json:"users"`
	CreatedAt                pmtypes.Time        `json:"createdAt"`
	UpdatedAt                pmtypes.Time        `json:"updatedAt"`
	VolumeTraded             pmtypes.Float64     `json:"volumeTraded"`
	ProfitLoss               pmtypes.Float64     `json:"profitLoss"`
	PositionsValue           pmtypes.Float64     `json:"positionsValue"`
	Verified                 bool                `json:"verified"`
	VerifiedBadge            bool                `json:"verifiedBadge"`
	XUsername                string              `json:"xUsername"`
	Raw                      json.RawMessage     `json:"-"`
}

// MarketClarification describes a published clarification note from GET /market-clarifications.
type MarketClarification struct {
	ID               pmtypes.Int     `json:"id"`
	MarketID         *pmtypes.Int    `json:"marketId,omitempty"`
	EventID          *pmtypes.Int    `json:"eventId,omitempty"`
	QuestionID       *string         `json:"questionId,omitempty"`
	Content          *string         `json:"content,omitempty"`
	State            *string         `json:"state,omitempty"`
	ClearBook        *bool           `json:"clearBook,omitempty"`
	NotifyDiscord    *bool           `json:"notifyDiscord,omitempty"`
	ShowInFrontend   *bool           `json:"showInFrontend,omitempty"`
	AdapterAddress   *string         `json:"adapterAddress,omitempty"`
	NegRiskRequestID *string         `json:"negRiskRequestId,omitempty"`
	TxHash           *string         `json:"txHash,omitempty"`
	CreatedAt        *pmtypes.Time   `json:"createdAt,omitempty"`
	QueuedAt         *pmtypes.Time   `json:"queuedAt,omitempty"`
	ScheduledFor     *pmtypes.Time   `json:"scheduledFor,omitempty"`
	TxTimestamp      *pmtypes.Time   `json:"txTimestamp,omitempty"`
	Raw              json.RawMessage `json:"-"`
}

func (c *MarketClarification) UnmarshalJSON(data []byte) error {
	rawBuf := c.Raw[:0]
	type alias MarketClarification
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	*c = MarketClarification(out)
	c.Raw = append(rawBuf, data...)
	return nil
}

// TakerTier describes a single address entry returned by POST /tiers.
type TakerTier struct {
	Address  string          `json:"address"`
	Tier     pmtypes.Int     `json:"tier"`
	TierName string          `json:"tier_name"`
	WV30D    pmtypes.Float64 `json:"wv_30d"`
}

// TakerTiersResponse is returned by POST /tiers.
type TakerTiersResponse struct {
	Tiers []TakerTier `json:"tiers"`
}

// MakerTier describes a single address entry returned by POST /v1/maker-tier/tiers.
type MakerTier struct {
	Address      string          `json:"address"`
	SnapshotDate string          `json:"snapshot_date,omitempty"`
	Tier         pmtypes.Int     `json:"tier"`
	RebateBps    pmtypes.Int     `json:"rebate_bps"`
	WV30D        pmtypes.Float64 `json:"wv_30d"`
	OwnWV30D     pmtypes.Float64 `json:"own_wv_30d"`
}

// MakerTiersResponse is returned by POST /v1/maker-tier/tiers.
type MakerTiersResponse struct {
	Tiers []MakerTier `json:"tiers"`
}

func (m *Market) UnmarshalJSON(data []byte) error {
	prevID, prevSlug, rawBuf := m.ID, m.Slug, m.Raw[:0]
	type alias Market
	var wire struct {
		alias
		UMAEndDate json.RawMessage `json:"umaEndDate"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if raw := wire.UMAEndDate; len(raw) != 0 && !bytes.Equal(raw, []byte("null")) {
		var date pmtypes.Time
		if err := json.Unmarshal(raw, &date); err != nil {
			// Gamma also sends offsets with seconds and historical calendar dates.
			var value string
			if json.Unmarshal(raw, &value) != nil {
				return fmt.Errorf("gamma: umaEndDate: %w", err)
			}
			value = strings.TrimSpace(value)
			parsed, parseErr := time.Parse("2006-01-02 15:04:05Z07:00:00", value)
			if parseErr != nil {
				parsed, parseErr = time.Parse("January 2, 2006", value)
			}
			if parseErr != nil {
				return fmt.Errorf("gamma: umaEndDate: %w", err)
			}
			date = pmtypes.Time(parsed)
		}
		wire.alias.UMAEndDate = &date
	}
	*m = Market(wire.alias)
	if m.ID == 0 {
		m.ID = prevID
	}
	if m.Slug == "" {
		m.Slug = prevSlug
	}
	m.Raw = append(rawBuf, data...)
	return nil
}

func (e *Event) UnmarshalJSON(data []byte) error {
	prevID, prevSlug, rawBuf := e.ID, e.Slug, e.Raw[:0]
	type alias Event
	var aux struct {
		alias
		SportRaw json.RawMessage `json:"sport"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*e = Event(aux.alias)
	if e.ID == 0 {
		e.ID = prevID
	}
	if e.Slug == "" {
		e.Slug = prevSlug
	}
	if raw := bytes.TrimSpace(aux.SportRaw); len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
		if raw[0] == '"' {
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				return err
			}
			e.Sport = s
		} else {
			var obj SportsMetadata
			if err := json.Unmarshal(raw, &obj); err != nil {
				return err
			}
			e.SportObj = &obj
			e.Sport = obj.Sport
		}
	}
	e.Raw = append(rawBuf, data...)
	return nil
}

func (s *Series) UnmarshalJSON(data []byte) error {
	prevID, rawBuf := s.ID, s.Raw[:0]
	type alias Series
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	*s = Series(out)
	if s.ID == 0 {
		s.ID = prevID
	}
	s.Raw = append(rawBuf, data...)
	return nil
}

func (t *Tag) UnmarshalJSON(data []byte) error {
	prevID, prevSlug, rawBuf := t.ID, t.Slug, t.Raw[:0]
	type alias Tag
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	*t = Tag(out)
	if t.ID == 0 {
		t.ID = prevID
	}
	if t.Slug == "" {
		t.Slug = prevSlug
	}
	t.Raw = append(rawBuf, data...)
	return nil
}

func (c *Comment) UnmarshalJSON(data []byte) error {
	rawBuf := c.Raw[:0]
	type alias Comment
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	*c = Comment(out)
	c.Raw = append(rawBuf, data...)
	return nil
}

func (p *PublicProfile) UnmarshalJSON(data []byte) error {
	prevAddr, rawBuf := p.Address, p.Raw[:0]
	type alias PublicProfile
	var aux struct {
		alias
		ProfileImageOptimizedRaw json.RawMessage `json:"profileImageOptimized"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*p = PublicProfile(aux.alias)
	if p.Address == "" {
		p.Address = prevAddr
	}
	if raw := bytes.TrimSpace(aux.ProfileImageOptimizedRaw); len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
		if raw[0] == '"' {
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				return err
			}
			p.ProfileImageOptimized = s
		} else {
			var obj ImageOptimization
			if err := json.Unmarshal(raw, &obj); err != nil {
				return err
			}
			p.ProfileImageOptimizedObj = &obj
			if obj.ImageURLOptimized != "" {
				p.ProfileImageOptimized = obj.ImageURLOptimized
			} else if obj.ImageURLSource != "" {
				p.ProfileImageOptimized = obj.ImageURLSource
			}
		}
	}
	p.Raw = append(rawBuf, data...)
	return nil
}

// MarketGetOptions holds optional query parameters for GET /markets/{id} and GET /markets/slug/{slug}.
type MarketGetOptions struct {
	IncludeTag *bool
	Locale     string
}

func (o *MarketGetOptions) appendQuery(q url.Values) {
	setBool(q, "include_tag", o.IncludeTag)
	setString(q, "locale", o.Locale)
}

// EventGetOptions holds optional query parameters for GET /events/{id} and GET /events/slug/{slug}.
type EventGetOptions struct {
	IncludeChat      *bool
	IncludeTemplate  *bool
	IncludeBestLines *bool
	Locale           string
}

func (o *EventGetOptions) appendQuery(q url.Values) {
	setBool(q, "include_chat", o.IncludeChat)
	setBool(q, "include_template", o.IncludeTemplate)
	setBool(q, "include_best_lines", o.IncludeBestLines)
	setString(q, "locale", o.Locale)
}

// TagGetOptions holds optional query parameters for GET /tags/{id} and GET /tags/slug/{slug}.
type TagGetOptions struct {
	IncludeTemplate *bool
	Locale          string
}

func (o *TagGetOptions) appendQuery(q url.Values) {
	setBool(q, "include_template", o.IncludeTemplate)
	setString(q, "locale", o.Locale)
}

// SeriesGetOptions holds optional query parameters for GET /series/{id}.
type SeriesGetOptions struct {
	IncludeChat *bool
	Locale      string
}

func (o *SeriesGetOptions) appendQuery(q url.Values) {
	setBool(q, "include_chat", o.IncludeChat)
	setString(q, "locale", o.Locale)
}

// MarketFilterParams filters GET /markets requests.
type MarketFilterParams struct {
	IDs                 []int
	Slugs               []string
	Active              *bool
	Closed              *bool
	ClosedAny           bool
	Archived            *bool
	Resolved            *bool
	Limit               int
	Offset              int
	Order               string
	Ascending           *bool
	TagID               int
	RelatedTags         *bool
	EventID             int
	Slug                string
	NegativeRisk        *bool
	AcceptingOrders     *bool
	ClobTokenIDs        []string
	PositionIDs         []string
	ConditionIDs        []string
	QuestionIDs         []string
	RequestIDs          []string
	OnchainEventIDs     []string
	Version             []string
	ResolutionStatus    string
	MarketMakerAddress  []string
	LiquidityNumMin     *float64
	LiquidityNumMax     *float64
	VolumeNumMin        *float64
	VolumeNumMax        *float64
	StartDateMin        string
	StartDateMax        string
	EndDateMin          string
	EndDateMax          string
	CYOM                *bool
	UMAResolutionStatus string
	GameID              string
	SportsMarketTypes   []string
	RewardsMinSize      *float64
	IncludeTag          *bool
	Locale              string
}

func (p *MarketFilterParams) appendQuery(q url.Values) {
	setIntSlice(q, "id", p.IDs)
	setStringSlice(q, "slug", p.Slugs)
	if p.Slug != "" {
		q.Add("slug", p.Slug)
	}
	setBool(q, "active", p.Active)
	if p.ClosedAny {
		q.Set("closed", "any")
	} else {
		setBool(q, "closed", p.Closed)
	}
	setBool(q, "archived", p.Archived)
	setBool(q, "resolved", p.Resolved)
	setInt(q, "limit", p.Limit)
	setInt(q, "offset", p.Offset)
	setString(q, "order", p.Order)
	setBool(q, "ascending", p.Ascending)
	setInt(q, "tag_id", p.TagID)
	setBool(q, "related_tags", p.RelatedTags)
	setInt(q, "event_id", p.EventID)
	setBool(q, "negative_risk", p.NegativeRisk)
	setBool(q, "accepting_orders", p.AcceptingOrders)
	setStringSlice(q, "clob_token_ids", p.ClobTokenIDs)
	setStringSlice(q, "position_ids", p.PositionIDs)
	setStringSlice(q, "condition_ids", p.ConditionIDs)
	setStringSlice(q, "question_ids", p.QuestionIDs)
	setStringSlice(q, "request_ids", p.RequestIDs)
	setStringSlice(q, "onchain_event_ids", p.OnchainEventIDs)
	setStringSlice(q, "version", p.Version)
	setString(q, "resolution_status", p.ResolutionStatus)
	setStringSlice(q, "market_maker_address", p.MarketMakerAddress)
	setFloat(q, "liquidity_num_min", p.LiquidityNumMin)
	setFloat(q, "liquidity_num_max", p.LiquidityNumMax)
	setFloat(q, "volume_num_min", p.VolumeNumMin)
	setFloat(q, "volume_num_max", p.VolumeNumMax)
	setString(q, "start_date_min", p.StartDateMin)
	setString(q, "start_date_max", p.StartDateMax)
	setString(q, "end_date_min", p.EndDateMin)
	setString(q, "end_date_max", p.EndDateMax)
	setBool(q, "cyom", p.CYOM)
	setString(q, "uma_resolution_status", p.UMAResolutionStatus)
	setString(q, "game_id", p.GameID)
	setStringSlice(q, "sports_market_types", p.SportsMarketTypes)
	setFloat(q, "rewards_min_size", p.RewardsMinSize)
	setBool(q, "include_tag", p.IncludeTag)
	setString(q, "locale", p.Locale)
}

// EventFilterParams filters GET /events requests.
type EventFilterParams struct {
	IDs             []int
	Slugs           []string
	Slug            string
	TagID           int
	TagSlug         string
	ExcludeTagIDs   []int
	RelatedTags     *bool
	Active          *bool
	Closed          *bool
	ClosedAny       bool
	Ended           *bool
	Version         []string
	Archived        *bool
	Featured        *bool
	CYOM            *bool
	IncludeChat     *bool
	IncludeTemplate *bool
	Recurrence      string
	LiquidityMin    *float64
	LiquidityMax    *float64
	VolumeMin       *float64
	VolumeMax       *float64
	StartDateMin    string
	StartDateMax    string
	EndDateMin      string
	EndDateMax      string
	Limit           int
	Offset          int
	Order           string
	Ascending       *bool
	Locale          string
}

func (p *EventFilterParams) appendQuery(q url.Values) {
	setIntSlice(q, "id", p.IDs)
	setStringSlice(q, "slug", p.Slugs)
	if p.Slug != "" {
		q.Add("slug", p.Slug)
	}
	setInt(q, "tag_id", p.TagID)
	setString(q, "tag_slug", p.TagSlug)
	setIntSlice(q, "exclude_tag_id", p.ExcludeTagIDs)
	setBool(q, "related_tags", p.RelatedTags)
	setBool(q, "active", p.Active)
	if p.ClosedAny {
		q.Set("closed", "any")
	} else {
		setBool(q, "closed", p.Closed)
	}
	setBool(q, "ended", p.Ended)
	setStringSlice(q, "version", p.Version)
	setBool(q, "archived", p.Archived)
	setBool(q, "featured", p.Featured)
	setBool(q, "cyom", p.CYOM)
	setBool(q, "include_chat", p.IncludeChat)
	setBool(q, "include_template", p.IncludeTemplate)
	setString(q, "recurrence", p.Recurrence)
	setFloat(q, "liquidity_min", p.LiquidityMin)
	setFloat(q, "liquidity_max", p.LiquidityMax)
	setFloat(q, "volume_min", p.VolumeMin)
	setFloat(q, "volume_max", p.VolumeMax)
	setString(q, "start_date_min", p.StartDateMin)
	setString(q, "start_date_max", p.StartDateMax)
	setString(q, "end_date_min", p.EndDateMin)
	setString(q, "end_date_max", p.EndDateMax)
	setInt(q, "limit", p.Limit)
	setInt(q, "offset", p.Offset)
	setString(q, "order", p.Order)
	setBool(q, "ascending", p.Ascending)
	setString(q, "locale", p.Locale)
}

// MarketKeysetPage contains a cursor-paginated market page.
type MarketKeysetPage struct {
	Markets    []Market `json:"markets"`
	NextCursor string   `json:"next_cursor"`
}

// MarketKeysetParams filters GET /markets/keyset requests.
type MarketKeysetParams struct {
	// Limit sets the maximum number of results, up to 100.
	Limit int
	// Order is a comma-separated list of JSON field names to order by.
	Order string
	// Ascending sets the sort direction when Order is set.
	Ascending *bool
	// AfterCursor is the cursor returned as next_cursor by the previous page.
	AfterCursor string
	// IDs filters by market IDs.
	IDs []int
	// Slugs filters by market slugs.
	Slugs []string
	// Closed filters by closed status.
	Closed *bool
	// ClosedAny sends closed=any to include both open and closed markets (requires an identifier filter).
	ClosedAny bool
	// Decimalized filters by decimalized status.
	Decimalized *bool
	// ClobTokenIDs filters by conditional token IDs.
	ClobTokenIDs []string
	// PositionIDs filters by Protocol V2 position IDs.
	PositionIDs []string
	// ConditionIDs filters by condition IDs.
	ConditionIDs []string
	// QuestionIDs filters by question IDs.
	QuestionIDs []string
	// RequestIDs filters by Protocol V2 oracle request IDs.
	RequestIDs []string
	// OnchainEventIDs filters by Protocol V2 parent on-chain event IDs.
	OnchainEventIDs []string
	// Version filters by protocol version ("v1", "v2").
	Version []string
	// ResolutionStatus filters by Protocol V2 resolution status ("inactive", "active", "resolved").
	ResolutionStatus string
	// MarketMakerAddress filters by FPMM contract address.
	MarketMakerAddress []string
	// LiquidityNumMin filters by minimum numeric liquidity.
	LiquidityNumMin *float64
	// LiquidityNumMax filters by maximum numeric liquidity.
	LiquidityNumMax *float64
	// VolumeNumMin filters by minimum numeric volume.
	VolumeNumMin *float64
	// VolumeNumMax filters by maximum numeric volume.
	VolumeNumMax *float64
	// StartDateMin filters by minimum start date.
	StartDateMin string
	// StartDateMax filters by maximum start date.
	StartDateMax string
	// EndDateMin filters by minimum end date.
	EndDateMin string
	// EndDateMax filters by maximum end date.
	EndDateMax string
	// TagIDs filters by tag IDs.
	TagIDs []int
	// RelatedTags includes markets related to the supplied tags.
	RelatedTags *bool
	// TagMatch controls tag matching semantics.
	TagMatch string
	// CYOM filters by create-your-own-market status.
	CYOM *bool
	// RFQEnabled filters by RFQ status.
	RFQEnabled *bool
	// UMAResolutionStatus filters by UMA resolution status.
	UMAResolutionStatus string
	// GameID filters by game ID.
	GameID string
	// SportsMarketTypes filters by sports market type identifiers.
	SportsMarketTypes []string
	// RewardsMinSize filters by minimum reward size.
	RewardsMinSize *float64
	// IncludeTag includes Tags relation on each market.
	IncludeTag *bool
	// Locale sets the localized response language.
	Locale string
}

func (p *MarketKeysetParams) appendQuery(q url.Values) {
	setInt(q, "limit", p.Limit)
	setString(q, "order", p.Order)
	setBool(q, "ascending", p.Ascending)
	setString(q, "after_cursor", p.AfterCursor)
	setIntSlice(q, "id", p.IDs)
	setStringSlice(q, "slug", p.Slugs)
	if p.ClosedAny {
		q.Set("closed", "any")
	} else {
		setBool(q, "closed", p.Closed)
	}
	setBool(q, "decimalized", p.Decimalized)
	setStringSlice(q, "clob_token_ids", p.ClobTokenIDs)
	setStringSlice(q, "position_ids", p.PositionIDs)
	setStringSlice(q, "condition_ids", p.ConditionIDs)
	setStringSlice(q, "question_ids", p.QuestionIDs)
	setStringSlice(q, "request_ids", p.RequestIDs)
	setStringSlice(q, "onchain_event_ids", p.OnchainEventIDs)
	setStringSlice(q, "version", p.Version)
	setString(q, "resolution_status", p.ResolutionStatus)
	setStringSlice(q, "market_maker_address", p.MarketMakerAddress)
	setFloat(q, "liquidity_num_min", p.LiquidityNumMin)
	setFloat(q, "liquidity_num_max", p.LiquidityNumMax)
	setFloat(q, "volume_num_min", p.VolumeNumMin)
	setFloat(q, "volume_num_max", p.VolumeNumMax)
	setString(q, "start_date_min", p.StartDateMin)
	setString(q, "start_date_max", p.StartDateMax)
	setString(q, "end_date_min", p.EndDateMin)
	setString(q, "end_date_max", p.EndDateMax)
	setIntSlice(q, "tag_id", p.TagIDs)
	setBool(q, "related_tags", p.RelatedTags)
	setString(q, "tag_match", p.TagMatch)
	setBool(q, "cyom", p.CYOM)
	setBool(q, "rfq_enabled", p.RFQEnabled)
	setString(q, "uma_resolution_status", p.UMAResolutionStatus)
	setString(q, "game_id", p.GameID)
	setStringSlice(q, "sports_market_types", p.SportsMarketTypes)
	setFloat(q, "rewards_min_size", p.RewardsMinSize)
	setBool(q, "include_tag", p.IncludeTag)
	setString(q, "locale", p.Locale)
}

// EventKeysetPage contains a cursor-paginated event page.
type EventKeysetPage struct {
	Events     []Event `json:"events"`
	NextCursor string  `json:"next_cursor"`
}

// EventKeysetParams filters GET /events/keyset requests.
type EventKeysetParams struct {
	// Limit sets the maximum number of results, up to 100.
	Limit int
	// Order is a comma-separated list of JSON field names to order by.
	Order string
	// Ascending sets the sort direction when Order is set.
	Ascending *bool
	// AfterCursor is the cursor returned as next_cursor by the previous page.
	AfterCursor string
	// IDs filters by event IDs.
	IDs []int
	// Slugs filters by event slugs.
	Slugs []string
	// Closed filters by closed status.
	Closed *bool
	// ClosedAny sends closed=any to include both open and closed events.
	ClosedAny bool
	// Ended filters by ended status.
	Ended *bool
	// Version filters by protocol version ("v1", "v2").
	Version []string
	// Live filters by live status.
	Live *bool
	// Featured filters by featured status.
	Featured *bool
	// CYOM filters by create-your-own-market status.
	CYOM *bool
	// TitleSearch filters by title search text.
	TitleSearch string
	// LiquidityMin filters by minimum liquidity.
	LiquidityMin *float64
	// LiquidityMax filters by maximum liquidity.
	LiquidityMax *float64
	// VolumeMin filters by minimum volume.
	VolumeMin *float64
	// VolumeMax filters by maximum volume.
	VolumeMax *float64
	// StartDateMin filters by minimum start date.
	StartDateMin string
	// StartDateMax filters by maximum start date.
	StartDateMax string
	// EndDateMin filters by minimum end date.
	EndDateMin string
	// EndDateMax filters by maximum end date.
	EndDateMax string
	// StartTimeMin filters by minimum start time.
	StartTimeMin string
	// StartTimeMax filters by maximum start time.
	StartTimeMax string
	// TagIDs filters by tag IDs.
	TagIDs []int
	// TagSlug filters by tag slug.
	TagSlug string
	// ExcludeTagIDs excludes matching tag IDs.
	ExcludeTagIDs []int
	// RelatedTags includes events related to the supplied tags.
	RelatedTags *bool
	// TagMatch controls tag matching semantics.
	TagMatch string
	// SeriesIDs filters by series IDs.
	SeriesIDs []int
	// GameIDs filters by game IDs.
	GameIDs []int
	// EventDate filters by event date.
	EventDate string
	// EventWeek filters by event week.
	EventWeek int
	// FeaturedOrder filters by featured-order status.
	FeaturedOrder *bool
	// Recurrence filters by recurrence.
	Recurrence string
	// CreatedBy filters by creator IDs.
	CreatedBy []string
	// ParentEventID filters by parent event ID.
	ParentEventID int
	// IncludeChildren includes child events.
	IncludeChildren *bool
	// PartnerSlug attaches external partners to matching events.
	PartnerSlug string
	// IncludeChat includes Chats and Series.Chats relations.
	IncludeChat *bool
	// IncludeTemplate includes Templates relation.
	IncludeTemplate *bool
	// IncludeBestLines includes BestLines relation.
	IncludeBestLines *bool
	// Locale sets the localized response language.
	Locale string
}

func (p *EventKeysetParams) appendQuery(q url.Values) {
	setInt(q, "limit", p.Limit)
	setString(q, "order", p.Order)
	setBool(q, "ascending", p.Ascending)
	setString(q, "after_cursor", p.AfterCursor)
	setIntSlice(q, "id", p.IDs)
	setStringSlice(q, "slug", p.Slugs)
	if p.ClosedAny {
		q.Set("closed", "any")
	} else {
		setBool(q, "closed", p.Closed)
	}
	setBool(q, "ended", p.Ended)
	setStringSlice(q, "version", p.Version)
	setBool(q, "live", p.Live)
	setBool(q, "featured", p.Featured)
	setBool(q, "cyom", p.CYOM)
	setString(q, "title_search", p.TitleSearch)
	setFloat(q, "liquidity_min", p.LiquidityMin)
	setFloat(q, "liquidity_max", p.LiquidityMax)
	setFloat(q, "volume_min", p.VolumeMin)
	setFloat(q, "volume_max", p.VolumeMax)
	setString(q, "start_date_min", p.StartDateMin)
	setString(q, "start_date_max", p.StartDateMax)
	setString(q, "end_date_min", p.EndDateMin)
	setString(q, "end_date_max", p.EndDateMax)
	setString(q, "start_time_min", p.StartTimeMin)
	setString(q, "start_time_max", p.StartTimeMax)
	setIntSlice(q, "tag_id", p.TagIDs)
	setString(q, "tag_slug", p.TagSlug)
	setIntSlice(q, "exclude_tag_id", p.ExcludeTagIDs)
	setBool(q, "related_tags", p.RelatedTags)
	setString(q, "tag_match", p.TagMatch)
	setIntSlice(q, "series_id", p.SeriesIDs)
	setIntSlice(q, "game_id", p.GameIDs)
	setString(q, "event_date", p.EventDate)
	setInt(q, "event_week", p.EventWeek)
	setBool(q, "featured_order", p.FeaturedOrder)
	setString(q, "recurrence", p.Recurrence)
	setStringSlice(q, "created_by", p.CreatedBy)
	setInt(q, "parent_event_id", p.ParentEventID)
	setBool(q, "include_children", p.IncludeChildren)
	setString(q, "partner_slug", p.PartnerSlug)
	setBool(q, "include_chat", p.IncludeChat)
	setBool(q, "include_template", p.IncludeTemplate)
	setBool(q, "include_best_lines", p.IncludeBestLines)
	setString(q, "locale", p.Locale)
}

// SeriesFilterParams filters GET /series requests.
type SeriesFilterParams struct {
	Limit            int
	Offset           int
	Active           *bool
	Closed           *bool
	Archived         *bool
	Slug             string
	Slugs            []string
	TagID            int
	CategoriesIDs    []int
	CategoriesLabels []string
	IncludeChat      *bool
	Recurrence       string
	ExcludeEvents    *bool
	Ascending        *bool
	Order            string
	Locale           string
}

func (p *SeriesFilterParams) appendQuery(q url.Values) {
	setInt(q, "limit", p.Limit)
	setInt(q, "offset", p.Offset)
	setBool(q, "active", p.Active)
	setBool(q, "closed", p.Closed)
	setBool(q, "archived", p.Archived)
	setStringSlice(q, "slug", p.Slugs)
	if p.Slug != "" {
		q.Add("slug", p.Slug)
	}
	setInt(q, "tag_id", p.TagID)
	setIntSlice(q, "categories_ids", p.CategoriesIDs)
	setStringSlice(q, "categories_labels", p.CategoriesLabels)
	setBool(q, "include_chat", p.IncludeChat)
	setString(q, "recurrence", p.Recurrence)
	setBool(q, "exclude_events", p.ExcludeEvents)
	setBool(q, "ascending", p.Ascending)
	setString(q, "order", p.Order)
	setString(q, "locale", p.Locale)
}

// TagFilterParams filters GET /tags requests.
type TagFilterParams struct {
	Limit           int
	Offset          int
	Order           string
	Ascending       *bool
	IncludeTemplate *bool
	IsCarousel      *bool
	Locale          string
}

func (p *TagFilterParams) appendQuery(q url.Values) {
	setInt(q, "limit", p.Limit)
	setInt(q, "offset", p.Offset)
	setString(q, "order", p.Order)
	setBool(q, "ascending", p.Ascending)
	setBool(q, "include_template", p.IncludeTemplate)
	setBool(q, "is_carousel", p.IsCarousel)
	setString(q, "locale", p.Locale)
}

// TeamFilterParams filters GET /teams requests.
type TeamFilterParams struct {
	Limit         int
	Offset        int
	Order         string
	Ascending     *bool
	Leagues       []string
	Names         []string
	Abbreviations []string
	ProviderIDs   []int
}

func (p *TeamFilterParams) appendQuery(q url.Values) {
	setInt(q, "limit", p.Limit)
	setInt(q, "offset", p.Offset)
	setString(q, "order", p.Order)
	setBool(q, "ascending", p.Ascending)
	setStringSlice(q, "league", p.Leagues)
	setStringSlice(q, "name", p.Names)
	setStringSlice(q, "abbreviation", p.Abbreviations)
	setIntSlice(q, "provider_id", p.ProviderIDs)
}

// SearchParams filters GET /public-search requests.
type SearchParams struct {
	Q                 string
	Cache             *bool
	EventsStatus      string
	LimitPerType      int
	Page              int
	EventsTag         []string
	KeepClosedMarkets *int
	Sort              string
	Ascending         *bool
	SearchTags        *bool
	SearchProfiles    *bool
	Recurrence        string
	ExcludeTagIDs     []int
	Optimized         *bool
	Presets           []string
}

func (p *SearchParams) appendQuery(q url.Values) {
	setString(q, "q", strings.TrimSpace(p.Q))
	setBool(q, "cache", p.Cache)
	setString(q, "events_status", p.EventsStatus)
	setInt(q, "limit_per_type", p.LimitPerType)
	setInt(q, "page", p.Page)
	setStringSlice(q, "events_tag", p.EventsTag)
	if p.KeepClosedMarkets != nil {
		setIntPtr(q, "keep_closed_markets", p.KeepClosedMarkets)
	}
	setString(q, "sort", p.Sort)
	setBool(q, "ascending", p.Ascending)
	setBool(q, "search_tags", p.SearchTags)
	setBool(q, "search_profiles", p.SearchProfiles)
	setString(q, "recurrence", p.Recurrence)
	setIntSlice(q, "exclude_tag_id", p.ExcludeTagIDs)
	setBool(q, "optimized", p.Optimized)
	setStringSlice(q, "presets", p.Presets)
}

// MarketClarificationParams filters GET /market-clarifications requests.
type MarketClarificationParams struct {
	Limit          int
	Offset         int
	Order          string
	Ascending      *bool
	MarketIDs      []int
	EventIDs       []int
	QuestionIDs    []string
	State          string
	States         []string
	ShowInFrontend *bool
	TxHash         string
}

func (p *MarketClarificationParams) appendQuery(q url.Values) {
	setInt(q, "limit", p.Limit)
	setInt(q, "offset", p.Offset)
	setString(q, "order", p.Order)
	setBool(q, "ascending", p.Ascending)
	setIntSlice(q, "market_id", p.MarketIDs)
	setIntSlice(q, "event_id", p.EventIDs)
	setStringSlice(q, "question_id", p.QuestionIDs)
	setStringSlice(q, "state", p.States)
	if p.State != "" {
		q.Add("state", p.State)
	}
	setBool(q, "show_in_frontend", p.ShowInFrontend)
	setString(q, "tx_hash", p.TxHash)
}

// RelatedTagParams filters GET /tags/:id/related-tags requests.
type RelatedTagParams struct {
	// OmitEmpty removes tags with no related items.
	OmitEmpty *bool
	// Status filters by tag status.
	Status string
	// Locale sets the localized response language.
	Locale string
}

func (p *RelatedTagParams) appendQuery(q url.Values) {
	setBool(q, "omit_empty", p.OmitEmpty)
	setString(q, "status", p.Status)
	setString(q, "locale", p.Locale)
}

// SportsMarketTypesResponse contains valid sports market types.
type SportsMarketTypesResponse struct {
	// MarketTypes lists the valid market type identifiers.
	MarketTypes []string `json:"marketTypes"`
}

// CommentFilterParams filters GET /comments requests.
type CommentFilterParams struct {
	Limit            int
	Offset           int
	Order            string
	Ascending        *bool
	ParentEntityType string // "Event", "Series", or "market"
	ParentEntityID   int
	GetPositions     *bool
	HoldersOnly      *bool
}

func (p *CommentFilterParams) appendQuery(q url.Values) {
	setInt(q, "limit", p.Limit)
	setInt(q, "offset", p.Offset)
	setString(q, "order", p.Order)
	setBool(q, "ascending", p.Ascending)
	setString(q, "parent_entity_type", p.ParentEntityType)
	setInt(q, "parent_entity_id", p.ParentEntityID)
	setBool(q, "get_positions", p.GetPositions)
	setBool(q, "holders_only", p.HoldersOnly)
}

// CommentKeysetParams filters GET /comments/keyset requests.
type CommentKeysetParams struct {
	Limit            int
	Order            string
	Ascending        *bool
	AfterCursor      string
	ParentEntityType string
	ParentEntityID   int
}

func (p *CommentKeysetParams) appendQuery(q url.Values) {
	setInt(q, "limit", p.Limit)
	setString(q, "order", p.Order)
	setBool(q, "ascending", p.Ascending)
	setString(q, "after_cursor", p.AfterCursor)
	setString(q, "parent_entity_type", p.ParentEntityType)
	setInt(q, "parent_entity_id", p.ParentEntityID)
}

// UserCommentsParams filters GET /comments/user_address/{user_address} requests.
type UserCommentsParams struct {
	Limit     int
	Offset    int
	Order     string
	Ascending *bool
}

func (p *UserCommentsParams) appendQuery(q url.Values) {
	setInt(q, "limit", p.Limit)
	setInt(q, "offset", p.Offset)
	setString(q, "order", p.Order)
	setBool(q, "ascending", p.Ascending)
}

// Category is a Gamma market category.
type Category struct {
	CreatedAt      *pmtypes.Time  `json:"createdAt,omitempty"`
	CreatedBy      *string        `json:"createdBy,omitempty"`
	ID             pmtypes.String `json:"id,omitempty"`
	Label          *string        `json:"label,omitempty"`
	ParentCategory *string        `json:"parentCategory,omitempty"`
	PublishedAt    *string        `json:"publishedAt,omitempty"`
	Slug           *string        `json:"slug,omitempty"`
	UpdatedAt      *pmtypes.Time  `json:"updatedAt,omitempty"`
	UpdatedBy      *string        `json:"updatedBy,omitempty"`
}

// MarketNotificationParams selects a page of public market announcements.
type MarketNotificationParams struct {
	Limit       int
	AfterCursor string
}

// MarketNotification is a public announcement, independent of user notifications.
type MarketNotification struct {
	ID          pmtypes.Int64 `json:"id"`
	Message     string        `json:"message"`
	PublishedAt pmtypes.Time  `json:"publishedAt"`
}

// MarketNotificationsPage is ordered newest first.
type MarketNotificationsPage struct {
	Notifications []MarketNotification `json:"notifications"`
	NextCursor    string               `json:"next_cursor,omitempty"`
}

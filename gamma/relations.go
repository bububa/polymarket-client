package gamma

import pmtypes "github.com/bububa/polymarket-client/shared"

type Chat struct {
	ID           pmtypes.String `json:"id,omitempty"`
	ChannelID    pmtypes.String `json:"channelId,omitempty"`
	ChannelName  *string        `json:"channelName,omitempty"`
	ChannelImage *string        `json:"channelImage,omitempty"`
	Live         *bool          `json:"live,omitempty"`
	StartTime    *pmtypes.Time  `json:"startTime,omitempty"`
	EndTime      *pmtypes.Time  `json:"endTime,omitempty"`
}

type Collection struct {
	ID                   pmtypes.String     `json:"id,omitempty"`
	Ticker               *string            `json:"ticker,omitempty"`
	Slug                 *string            `json:"slug,omitempty"`
	Title                *string            `json:"title,omitempty"`
	Subtitle             *string            `json:"subtitle,omitempty"`
	CollectionType       *string            `json:"collectionType,omitempty"`
	Description          *string            `json:"description,omitempty"`
	Tags                 *string            `json:"tags,omitempty"`
	Image                *string            `json:"image,omitempty"`
	Icon                 *string            `json:"icon,omitempty"`
	HeaderImage          *string            `json:"headerImage,omitempty"`
	Layout               *string            `json:"layout,omitempty"`
	TemplateVariables    *string            `json:"templateVariables,omitempty"`
	CreatedBy            *string            `json:"createdBy,omitempty"`
	UpdatedBy            *string            `json:"updatedBy,omitempty"`
	DisqusThread         *string            `json:"disqusThread,omitempty"`
	Active               *bool              `json:"active,omitempty"`
	Closed               *bool              `json:"closed,omitempty"`
	Archived             *bool              `json:"archived,omitempty"`
	New                  *bool              `json:"new,omitempty"`
	Featured             *bool              `json:"featured,omitempty"`
	Restricted           *bool              `json:"restricted,omitempty"`
	IsTemplate           *bool              `json:"isTemplate,omitempty"`
	CommentsEnabled      *bool              `json:"commentsEnabled,omitempty"`
	PublishedAt          *pmtypes.Time      `json:"publishedAt,omitempty"`
	CreatedAt            *pmtypes.Time      `json:"createdAt,omitempty"`
	UpdatedAt            *pmtypes.Time      `json:"updatedAt,omitempty"`
	ImageOptimized       *ImageOptimization `json:"imageOptimized,omitempty"`
	IconOptimized        *ImageOptimization `json:"iconOptimized,omitempty"`
	HeaderImageOptimized *ImageOptimization `json:"headerImageOptimized,omitempty"`
}

type Template struct {
	ID                      pmtypes.String `json:"id,omitempty"`
	DisplayName             *string        `json:"displayName,omitempty"`
	EventTitle              *string        `json:"eventTitle,omitempty"`
	EventSlug               *string        `json:"eventSlug,omitempty"`
	EventImage              *string        `json:"eventImage,omitempty"`
	MarketTitle             *string        `json:"marketTitle,omitempty"`
	Description             *string        `json:"description,omitempty"`
	ResolutionSource        *string        `json:"resolutionSource,omitempty"`
	SortBy                  *string        `json:"sortBy,omitempty"`
	SeriesSlug              *string        `json:"seriesSlug,omitempty"`
	Outcomes                *string        `json:"outcomes,omitempty"`
	MarketsOrder            *string        `json:"marketsOrder,omitempty"`
	Markets                 *string        `json:"markets,omitempty"`
	UserVariables           *string        `json:"userVariables,omitempty"`
	CreatorUserID           *string        `json:"creatorUserId,omitempty"`
	NegRisk                 *bool          `json:"negRisk,omitempty"`
	ShowMarketImages        *bool          `json:"showMarketImages,omitempty"`
	MarketsNegRisk          *bool          `json:"marketsNegRisk,omitempty"`
	MarketsAugmentedNegRisk *bool          `json:"marketsAugmentedNegRisk,omitempty"`
	MarketsShowImages       *bool          `json:"marketsShowImages,omitempty"`
	CreatedAt               *pmtypes.Time  `json:"createdAt,omitempty"`
	UpdatedAt               *pmtypes.Time  `json:"updatedAt,omitempty"`
}

type EventCreator struct {
	ID            pmtypes.String `json:"id,omitempty"`
	CreatorName   *string        `json:"creatorName,omitempty"`
	CreatorHandle *string        `json:"creatorHandle,omitempty"`
	CreatorURL    *string        `json:"creatorUrl,omitempty"`
	CreatorImage  *string        `json:"creatorImage,omitempty"`
	CreatedAt     *pmtypes.Time  `json:"createdAt,omitempty"`
	UpdatedAt     *pmtypes.Time  `json:"updatedAt,omitempty"`
}

type BestLine struct {
	ID       pmtypes.String   `json:"id,omitempty"`
	LineType *string          `json:"lineType,omitempty"`
	Line     *pmtypes.Float64 `json:"line,omitempty"`
}

type Partner struct {
	ID        pmtypes.Int   `json:"id,omitempty"`
	Slug      string        `json:"slug,omitempty"`
	Name      string        `json:"name,omitempty"`
	CreatedAt *pmtypes.Time `json:"createdAt,omitempty"`
	UpdatedAt *pmtypes.Time `json:"updatedAt,omitempty"`
}

type EventExternalPartner struct {
	ID         pmtypes.Int    `json:"id,omitempty"`
	PartnerID  pmtypes.Int    `json:"partnerId,omitempty"`
	EventID    pmtypes.String `json:"eventId,omitempty"`
	ExternalID pmtypes.String `json:"externalId,omitempty"`
	Partner    *Partner       `json:"partner,omitempty"`
	CreatedAt  *pmtypes.Time  `json:"createdAt,omitempty"`
	UpdatedAt  *pmtypes.Time  `json:"updatedAt,omitempty"`
}

type InternalUser struct {
	ID       pmtypes.String `json:"id,omitempty"`
	Username *string        `json:"username,omitempty"`
}

type RelatedMarket struct {
	ID            pmtypes.String       `json:"id,omitempty"`
	ConditionID   *string              `json:"conditionId,omitempty"`
	Slug          *string              `json:"slug,omitempty"`
	Image         *string              `json:"image,omitempty"`
	Question      *string              `json:"question,omitempty"`
	EventSlug     *string              `json:"eventSlug,omitempty"`
	Volume        *pmtypes.String      `json:"volume,omitempty"`
	Outcomes      pmtypes.StringSlice  `json:"outcomes,omitempty"`
	OutcomePrices pmtypes.Float64Slice `json:"outcomePrices,omitempty"`
	StartDate     *pmtypes.Time        `json:"startDate,omitempty"`
}

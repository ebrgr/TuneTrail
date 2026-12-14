package models

// ListeningProfile is a public listening identity, independent of admin sessions.
type ListeningProfile struct {
	// IngestionKeyID is set only by player credential authentication.
	IngestionKeyID int64 `json:"-"`
	RequireLogin   bool  `json:"require_login"`
	// UserID is canonical ownership for server authorization, never a directory field.
	UserID        int32   `json:"-"`
	ID            int32   `json:"id"`
	Slug          string  `json:"slug"`
	DisplayName   string  `json:"display_name"`
	AvatarImageID *string `json:"avatar_image_id,omitempty"`
	AvatarIcon    *string `json:"avatar_icon,omitempty"`
	// AvatarColor is a palette entry (AvatarPalette) chosen as the avatar background; nil keeps the theme colour (ISSUE-202).
	AvatarColor *string `json:"avatar_color,omitempty"`
	CreatedAt   int64   `json:"created_at"`
	// HomeHidden lists the Home sections the owner hides from every viewer (ISSUE-359).
	HomeHidden string `json:"-"`
}

// Home sections an owner can hide (ISSUE-359). The values are stored in listening_profiles.home_hidden.
const (
	HomePeriodComparison = "period_comparison"
	HomeDailyActivity    = "daily_activity"
	HomeWeekdayActivity  = "weekday_activity"
	HomePeriodFacts      = "period_facts"
	HomeQuickFacts       = "quick_facts"
	HomeHours            = "hours"
	HomeFingerprint      = "fingerprint"
	HomeMetadata         = "metadata"
	HomeSoftware         = "software"
	HomeRediscovery      = "rediscovery"
)

// HomeSections is the display and storage order of the sections that can be hidden.
var HomeSections = []string{HomePeriodComparison, HomeDailyActivity, HomeWeekdayActivity, HomePeriodFacts, HomeQuickFacts, HomeHours, HomeFingerprint, HomeMetadata, HomeSoftware, HomeRediscovery}

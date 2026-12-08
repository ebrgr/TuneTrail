package handlers

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ebrgr/TuneTrail/engine/middleware"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/models"
	"github.com/ebrgr/TuneTrail/internal/utils"
)

// lbzTimeframe uses upstream calendar periods, not the web dashboard's rolling windows.
// SQL BETWEEN is inclusive, so the exclusive next-period boundary loses one second.
func lbzTimeframe(value string, now time.Time) (db.Timeframe, error) {
	now = now.UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	year := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	monday := day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
	var from, to time.Time
	switch value {
	case "all_time":
		return db.Timeframe{Period: db.PeriodAllTime, From: time.Time{}, To: now, Resolved: true}, nil
	case "this_week":
		from, to = monday, monday.AddDate(0, 0, 7)
	case "week":
		from, to = monday.AddDate(0, 0, -7), monday
	case "this_month":
		from, to = month, month.AddDate(0, 1, 0)
	case "month":
		from, to = month.AddDate(0, -1, 0), month
	case "this_year":
		from, to = year, year.AddDate(1, 0, 0)
	case "year":
		from, to = year.AddDate(-1, 0, 0), year
	case "quarter":
		to = time.Date(now.Year(), time.Month((int(now.Month())-1)/3*3+1), 1, 0, 0, 0, 0, time.UTC)
		from = to.AddDate(0, -3, 0)
	case "half_yearly":
		to = time.Date(now.Year(), time.Month((int(now.Month())-1)/6*6+1), 1, 0, 0, 0, 0, time.UTC)
		from = to.AddDate(0, -6, 0)
	default:
		return db.Timeframe{}, fmt.Errorf("invalid range")
	}
	return db.Timeframe{From: from, To: to.Add(-time.Second), Resolved: true}, nil
}

// lbzInteger rejects ambiguous and excessive pagination before issuing any ranking query.
func lbzInteger(r *http.Request, name string, fallback, max int) (int, error) {
	values, present := r.URL.Query()[name]
	if !present {
		return fallback, nil
	}
	if len(values) != 1 || values[0] == "" {
		return 0, fmt.Errorf("invalid %s", name)
	}
	for _, c := range values[0] {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("invalid %s", name)
		}
	}
	n, err := strconv.Atoi(values[0])
	if err != nil || n > max {
		return 0, fmt.Errorf("invalid %s", name)
	}
	return n, nil
}

// LbzListenCountHandler counts only the resolved profile, including undated listens.
func LbzListenCountHandler(store db.ProfileStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n, err := store.ProfileListenCount(r.Context(), db.ProfileID(r.Context()))
		if err != nil {
			utils.WriteError(w, "failed to count listens", 500)
			return
		}
		utils.WriteJSON(w, 200, map[string]any{"payload": map[string]any{"count": n}})
	}
}

type lbzStatsStore interface {
	GetTopArtistsPaginated(context.Context, db.GetItemsOpts) (*db.PaginatedResponse[db.RankedItem[*models.Artist]], error)
	GetTopTracksPaginated(context.Context, db.GetItemsOpts) (*db.PaginatedResponse[db.RankedItem[*models.Track]], error)
}

// LbzStatsHandler adapts existing profile-scoped rankings to the two supported LB resources.
func LbzStatsHandler(store lbzStatsStore, entity string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().UTC()
		value := "all_time"
		if values, ok := r.URL.Query()["range"]; ok {
			if len(values) != 1 {
				utils.WriteError(w, "invalid range", 400)
				return
			}
			value = values[0]
		}
		tf, err := lbzTimeframe(value, now)
		if err != nil {
			utils.WriteError(w, "invalid range", 400)
			return
		}
		count, err := lbzInteger(r, "count", 25, 1000)
		if err != nil {
			utils.WriteError(w, "invalid count (0-1000)", 400)
			return
		}
		offset, err := lbzInteger(r, "offset", 0, 10000)
		if err != nil {
			utils.WriteError(w, "invalid offset (0-10000)", 400)
			return
		}
		opts := db.GetItemsOpts{Limit: count, Page: 1, Offset: &offset, Timeframe: tf}
		// count=0 still needs a total; stores reserve limit=0 for their default page size.
		if count == 0 {
			opts.Limit = 1
		}
		items := make([]map[string]any, 0)
		var total int64
		if entity == "artists" {
			page, e := store.GetTopArtistsPaginated(r.Context(), opts)
			err = e
			if e == nil {
				total = page.TotalCount
				if len(page.Items) == 0 && offset > 0 {
					first := opts
					first.Offset = nil
					first.Limit = 1
					p, e := store.GetTopArtistsPaginated(r.Context(), first)
					err = e
					if e == nil {
						total = p.TotalCount
					}
				}
				if count > 0 {
					for _, row := range page.Items {
						a := row.Item
						item := map[string]any{"artist_name": a.Name, "listen_count": a.ListenCount}
						if a.MbzID != nil {
							item["artist_mbid"] = a.MbzID.String()
						}
						items = append(items, item)
					}
				}
			}
		} else {
			page, e := store.GetTopTracksPaginated(r.Context(), opts)
			err = e
			if e == nil {
				total = page.TotalCount
				if len(page.Items) == 0 && offset > 0 {
					first := opts
					first.Offset = nil
					first.Limit = 1
					p, e := store.GetTopTracksPaginated(r.Context(), first)
					err = e
					if e == nil {
						total = p.TotalCount
					}
				}
				if count > 0 {
					for _, row := range page.Items {
						t := row.Item
						names := make([]string, 0, len(t.Artists))
						for _, a := range t.Artists {
							names = append(names, a.Name)
						}
						item := map[string]any{"artist_name": strings.Join(names, ", "), "artist_mbids": []string{}, "track_name": t.Title, "release_name": t.AlbumTitle, "listen_count": t.ListenCount}
						if t.MbzID != nil {
							item["recording_mbid"] = t.MbzID.String()
						}
						items = append(items, item)
					}
				}
			}
		}
		if err != nil {
			utils.WriteError(w, "failed to read statistics", 500)
			return
		}
		from, to := db.TimeframeToTimeRange(tf)
		fromUnix := from.Unix()
		if value == "all_time" {
			fromUnix = 0
		}
		totalKey := "total_artist_count"
		if entity == "recordings" {
			totalKey = "total_recording_count"
		}
		utils.WriteJSON(w, 200, map[string]any{"payload": map[string]any{entity: items, "count": len(items), totalKey: total, "offset": offset, "range": value, "from_ts": fromUnix, "to_ts": to.Unix(), "last_updated": now.Unix(), "user_id": middleware.ProfileFromContext(r.Context()).Slug}})
	}
}

package webui

import (
	"context"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
)

// RediscoveryView is the "worth rediscovering" section of the Home page (ISSUE-301). Its
// universe is the whole dated history, independent of the selected period.
type RediscoveryView struct {
	Pending bool
	Cutoff  time.Time
	Items   []RediscoveredItem
}

type RediscoveredItem struct {
	Item       Item
	LastListen time.Time
}

// loadRediscovery leaves the section out when there is no candidate. The context already
// carries the authorized profile, so every read and link stays inside it.
func (h *Pages) loadRediscovery(ctx context.Context, p *LivePage, now time.Time) error {
	cutoff := db.RediscoveryCutoff(now)
	list, err := h.store.GetRediscovery(ctx, cutoff, now)
	if err != nil || (!list.Pending && len(list.Items) == 0) {
		return err
	}
	view := &RediscoveryView{Pending: list.Pending, Cutoff: cutoff}
	for _, v := range list.Items {
		item := trackItem(p.Profile.Slug, &v.Track, 0)
		item.Count = v.Plays
		view.Items = append(view.Items, RediscoveredItem{Item: item, LastListen: v.LastListen.In(now.Location())})
	}
	p.Rediscovery = view
	return nil
}

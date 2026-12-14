package handlers

import (
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/webquery"
	"net/http"
)

func OptsFromRequest(r *http.Request) db.GetItemsOpts   { return webquery.OptsFromRequest(r) }
func TimeframeFromRequest(r *http.Request) db.Timeframe { return webquery.TimeframeFromRequest(r) }

package engine

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ebrgr/TuneTrail/internal/admin"
	"github.com/ebrgr/TuneTrail/internal/adminui"
	"github.com/ebrgr/TuneTrail/internal/adminweb"
	"github.com/ebrgr/TuneTrail/internal/catalog"
	"github.com/ebrgr/TuneTrail/internal/i18n"
	"github.com/ebrgr/TuneTrail/internal/listenbrainz"
	"github.com/ebrgr/TuneTrail/internal/webui"

	"github.com/ebrgr/TuneTrail/engine/handlers"
	"github.com/ebrgr/TuneTrail/engine/middleware"
	"github.com/ebrgr/TuneTrail/internal/cfg"
	dbstore "github.com/ebrgr/TuneTrail/internal/db"
	mbz "github.com/ebrgr/TuneTrail/internal/mbz"
	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/go-chi/httprate"
)

// bindRoutes composes Go documents, actions and JSON routes.
func bindRoutes(
	r *chi.Mux,
	ready *atomic.Bool,
	db dbstore.DB,
	mbz mbz.MusicBrainzCaller,
	imageFetcher *catalog.ImageFetcher,
	streams ...context.Context, // ISSUE-084: ends live streams on shutdown.
) {
	if !(len(cfg.AllowedOrigins()) == 0) && !(cfg.AllowedOrigins()[0] == "") {
		handler := cors.Handler(cors.Options{
			AllowedOrigins: cfg.AllowedOrigins(),
			AllowedMethods: []string{"GET", "OPTIONS", "HEAD"},
		})
		r.Use(func(next http.Handler) http.Handler {
			corsNext := handler(next)
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Protocol routes own CORS; the retired stats probe must reach its 404, even on preflight.
				if strings.HasPrefix(r.URL.Path, "/apis/listenbrainz/1/") || r.URL.Path == "/apis/tunetrail/v1/stats" || r.URL.Path == "/apis/web/v1/stats" {
					next.ServeHTTP(w, r)
					return
				}
				corsNext.ServeHTTP(w, r)
			})
		})
	}
	r.Use(chimiddleware.GetHead)

	// Both current and legacy image URLs must pass the origin visibility gate.
	image := handlers.ImageHandler(db)
	r.With(chimiddleware.RequestSize(5<<20), handlers.ImageAccess(db)).
		Get("/image/{image_id}/{filename}", image)
	r.With(chimiddleware.RequestSize(5<<20), handlers.ImageAccess(db)).
		Get("/image/profile/{profile_id}/{image_id}/{filename}", image)

	// The administration login keeps the global brute-force budget.
	loginLimit := func(h http.Handler) http.Handler { return h }
	if !cfg.RateLimitDisabled() {
		loginLimit = httprate.Limit(10, time.Minute, httprate.WithLimitHandler(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, `{"error":"too many requests"}`, http.StatusTooManyRequests)
		}))
	}
	r.Route("/apis/web/v1", func(r chi.Router) {
		// Removed methods return 404 even when a surviving GET shares the path.
		r.MethodNotAllowed(http.NotFound)
		r.Use(func(next http.Handler) http.Handler {
			protected := middleware.SameOrigin(next)
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				// Read policies remain unchanged; only surviving relay mutations need origin protection.
				if req.Method == http.MethodGet || req.Method == http.MethodHead || req.Method == http.MethodOptions {
					protected.ServeHTTP(w, req)
					return
				}
				next.ServeHTTP(w, req)
			})
		})
		r.Get("/config", handlers.GetCfgHandler())

		r.Get("/profiles", handlers.ListProfilesHandler(db))
		r.Route("/profiles/{slug}", func(r chi.Router) {
			r.Use(middleware.ProfileScope(db))
			r.Get("/", handlers.GetProfileHandler())
			r.With(middleware.RequireExport(db)).Get("/export", handlers.ExportHandler(db))
			bindProfileReads(r.With(middleware.RequireListening(db)), db)
			bindProfileHistoryReads(r.With(middleware.RequireListening(db)), db)
			r.Group(func(r chi.Router) {
				r.Use(middleware.SameOrigin, middleware.RequireManagement(db, admin.ManageProfile))
				r.Get("/relay", handlers.GetProfileRelayHandler(db))
				if management, ok := db.(handlers.RelayManagementStore); ok {
					r.With(middleware.RequireAdmin(db)).Put("/relay/permissions", handlers.RelayManagementHandler(management, "permission"))
					r.With(middleware.RequireAdmin(db)).Delete("/relay/permissions", handlers.RelayManagementHandler(management, "permission"))
					r.With(middleware.RequireAdmin(db)).Post("/relay/resume", handlers.RelayManagementHandler(management, "resume"))
				}
				r.Post("/relay/test", handlers.TestProfileRelayHandler(db))
				r.Put("/relay", handlers.SetProfileRelayHandler(db))
				r.Delete("/relay", handlers.SetProfileRelayHandler(db))
			})
		})
		// Transitional endpoints only resolve an unambiguous single profile.
		r.Group(func(r chi.Router) {
			r.Use(middleware.ProfileScope(db))
			bindProfileReads(r.With(middleware.RequireListening(db)), db)
		})
		// Retired machine reads keep their explicit 404 contract.
		r.Get("/listens", http.NotFound)
		r.Get("/stats", http.NotFound)
		r.Options("/stats", http.NotFound)

		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			if !ready.Load() {
				http.Error(w, "not ready", http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
		})

		// Export keeps its existing profile and session authorization.
		r.With(middleware.ProfileScope(db), middleware.RequireExport(db)).Get("/export", handlers.ExportHandler(db))

	})

	r.Route("/apis/tunetrail/v1", func(r chi.Router) {
		// The stable extension keeps its unlimited legacy reads and isolated advisory budget.
		r.Group(func(r chi.Router) {
			r.Use(middleware.ListenBrainzProtocol)
			r.Use(middleware.StatsRateHeaders(30, 10*time.Second))
			r.Options("/stats", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "private, no-store")
				w.Header().Add("Vary", "Authorization")
				w.WriteHeader(http.StatusOK)
			})
			r.With(middleware.DashboardStatsRead(db)).Get("/stats", handlers.DashboardStatsHandler(db))
		})
		// The other decision-025 read retains its legacy transport unchanged.
		r.With(middleware.PlayerHistoryRead(db)).Get("/listens", handlers.GetListensHandler(db))
	})

	r.Route("/apis/listenbrainz/1", func(r chi.Router) {
		r.Use(middleware.ListenBrainzRequests)
		r.Use(middleware.ListenBrainzProtocol)
		lbLimit := func(h http.Handler) http.Handler { return h }
		if !cfg.RateLimitDisabled() {
			lbLimit = middleware.ListenBrainzRateLimit(30, 10*time.Second)
		}
		for _, path := range []string{"/submit-listens", "/validate-token", "/user/{user}/listen-count", "/user/{user}/playing-now", "/user/{user}/listens", "/stats/user/{user}/artists", "/stats/user/{user}/recordings", "/stats/user/{user}/releases", "/stats/user/{user}/listening-activity"} {
			r.Options(path, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
		}
		r.With(lbLimit, middleware.ListenBrainzIngestion(db)).
			Post("/submit-listens", handlers.LbzSubmitListenHandler(db, mbz))
		r.With(lbLimit).Get("/validate-token", handlers.LbzValidateTokenHandler(db))
		r.With(lbLimit, middleware.ListenBrainzStats(db)).Get("/user/{user}/listen-count", handlers.LbzListenCountHandler(db))
		// Playing-now and history share the existing profile privacy and transport contract.
		r.With(lbLimit, middleware.ListenBrainzStats(db)).Get("/user/{user}/playing-now", handlers.LbzPlayingNowHandler(db))
		r.With(lbLimit, middleware.ListenBrainzStats(db)).Get("/user/{user}/listens", handlers.LbzListensHandler(db))
		r.With(lbLimit, middleware.ListenBrainzStats(db)).Get("/stats/user/{user}/artists", handlers.LbzStatsHandler(db, "artists"))
		r.With(lbLimit, middleware.ListenBrainzStats(db)).Get("/stats/user/{user}/recordings", handlers.LbzStatsHandler(db, "recordings"))
		// Additional statistics reuse the same profile gate and shared request budget.
		r.With(lbLimit, middleware.ListenBrainzStats(db)).Get("/stats/user/{user}/releases", handlers.LbzStatsHandler(db, "releases"))
		r.With(lbLimit, middleware.ListenBrainzStats(db)).Get("/stats/user/{user}/listening-activity", handlers.LbzActivityHandler(db))
		// Unsupported machine routes must never reach HTML actions or ingestion.
		r.NotFound(func(w http.ResponseWriter, r *http.Request) { listenbrainz.WriteError(w, "Not Found", 404) })
		r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) { listenbrainz.WriteError(w, "Method Not Allowed", 405) })
	})

	// Serve Go documents and the external asset snapshot independently of the working directory.
	var pages *webui.Pages
	var administration *adminui.Handler
	{
		var err error
		langDir, err := i18n.Directory()
		if err != nil {
			panic(fmt.Errorf("locate language catalogs: %w", err))
		}
		catalog, err := i18n.Load(langDir)
		if err != nil {
			panic(fmt.Errorf("load language catalogs: %w", err))
		}
		r.With(adminweb.SameOrigin).Post("/language", catalog.SetLanguage)
		adminStore, ok := db.(adminui.Store)
		if !ok {
			panic("Go administration requires result-aware SQLite store")
		}
		settingsStore, err := cfg.NewSettingsStore(nil)
		if err != nil {
			panic(fmt.Errorf("initialize settings: %w", err))
		}
		administration, err = adminui.New(adminStore, adminui.Options{Languages: catalog, Settings: settingsStore, RequireSubmissionToken: true, MusicBrainz: mbz, LoginMiddleware: loginLimit, DisableRateLimit: cfg.RateLimitDisabled(), DefaultTheme: cfg.DefaultTheme()})
		if err != nil {
			panic(fmt.Errorf("initialize Go administration: %w", err))
		}
		pages, err = webui.NewHandler(db, webui.Options{EnrichmentEnabled: settingsStore.ActiveEnrichmentEnabled, Languages: catalog, DefaultTheme: cfg.DefaultTheme(), ForcedTimezone: cfg.ForceTZ() != nil, Sessions: db, StreamsDone: streamsDone(streams), RequestImage: imageFetcher.Request})
		if err != nil {
			panic(fmt.Errorf("initialize Go pages: %w", err))
		}
		r.Post("/admin/*", administration.ServeHTTP)
		r.Post("/{slug}/manage/{kind}/{id}/{action}", administration.ServeHTTP)
		r.Handle("/web-assets/*", http.StripPrefix("/web-assets", webui.Assets()))
		r.Handle("/favicon.svg", webui.LegacyAssets())
		// ISSUE-076: some clients request these fixed root URLs without reading the document links.
		r.Handle("/apple-touch-icon.png", webui.PublicAssets())
		r.Handle("/favicon.ico", webui.PublicAssets())
		goPageServer(r, pages, administration)
	}

	publicServer(r, "/public", webui.PublicAssets())
}

// streamsDone is nil, and so never fires, when no shutdown context was given.
func streamsDone(streams []context.Context) <-chan struct{} {
	if len(streams) == 0 {
		return nil
	}
	return streams[0].Done()
}

// goPageServer uses the shared task allowlist for GET and HEAD documents; POST contracts remain separate.
func goPageServer(r chi.Router, pages *webui.Pages, administration *adminui.Handler) {
	serve := func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodHead {
			w = documentHeadWriter{w}
		}
		w.Header().Set("Cache-Control", "no-store")
		if adminui.IsPage(req.URL.Path) {
			administration.ServeHTTP(w, req)
			return
		}
		if pages.RedirectLegacy(w, req) {
			return
		}
		if webui.IsPage(req.URL.Path) {
			pages.ServeHTTP(w, req)
			return
		}
		pages.NotFound(w, req)
	}
	r.Get("/*", serve)
}

// documentHeadWriter keeps the same status and headers as GET without a document body.
type documentHeadWriter struct{ http.ResponseWriter }

func (w documentHeadWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w documentHeadWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// publicServer mounts revalidatable legacy assets without exposing the underlying filesystem.
func publicServer(r chi.Router, path string, handler http.Handler) {
	if strings.ContainsAny(path, "{}*") {
		panic("FileServer does not permit any URL parameters.")
	}
	r.Get(path+"*", func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = strings.TrimPrefix(r.URL.Path, path)
		handler.ServeHTTP(w, r)
	})
}

func bindProfileReads(r chi.Router, db dbstore.DB) {
	// History reads are bound separately to keep player access narrowly scoped.
	r.Get("/artist/{id}", handlers.GetArtistHandler(db))                  // done
	r.Get("/artist/{id}/aliases", handlers.GetArtistAliasesHandler(db))   // done
	r.Get("/artist/{id}/interest", handlers.GetArtistInterestHandler(db)) // done

	r.Get("/album/{id}", handlers.GetAlbumHandler(db))                   // done
	r.Get("/album/{id}/artists", handlers.GetArtistsForAlbumHandler(db)) // done
	r.Get("/album/{id}/aliases", handlers.GetAlbumAliasesHandler(db))    // done
	r.Get("/album/{id}/interest", handlers.GetAlbumInterestHandler(db))  // done

	r.Get("/track/{id}", handlers.GetTrackHandler(db))                   // done
	r.Get("/track/{id}/artists", handlers.GetArtistsForTrackHandler(db)) // done
	r.Get("/track/{id}/aliases", handlers.GetTrackAliasesHandler(db))    // done
	r.Get("/track/{id}/interest", handlers.GetTrackInterestHandler(db))  // done

	r.Get("/top/tracks", handlers.GetTopTracksHandler(db))
	r.Get("/top/albums", handlers.GetTopAlbumsHandler(db))
	r.Get("/top/artists", handlers.GetTopArtistsHandler(db))

	r.Get("/listen-activity", handlers.GetListenActivityHandler(db))
	r.Get("/first-activity", handlers.FirstActivityHandler(db))
	r.Get("/now-playing", handlers.NowPlayingHandler(db))
	r.Get("/search", handlers.SearchHandler(db))
	r.Get("/summary", handlers.SummaryHandler(db))
}

// bindProfileHistoryReads shares handlers without broadening player-key permissions.
func bindProfileHistoryReads(r chi.Router, db dbstore.DB) {
	r.Get("/stats", handlers.StatsHandler(db))
	r.Get("/listens", handlers.GetListensHandler(db))
}

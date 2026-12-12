package engine

import (
	"context"
	"fmt"
	"github.com/ebrgr/TuneTrail/internal/admin"
	"github.com/ebrgr/TuneTrail/internal/adminui"
	"github.com/ebrgr/TuneTrail/internal/adminweb"
	"github.com/ebrgr/TuneTrail/internal/catalog"
	"github.com/ebrgr/TuneTrail/internal/i18n"
	"github.com/ebrgr/TuneTrail/internal/listenbrainz"
	"github.com/ebrgr/TuneTrail/internal/webui"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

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

	// The same global limiter instance counts HTML and JSON login attempts together.
	loginLimit := func(h http.Handler) http.Handler { return h }
	if !cfg.RateLimitDisabled() {
		loginLimit = httprate.Limit(10, time.Minute, httprate.WithLimitHandler(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, `{"error":"too many requests"}`, http.StatusTooManyRequests)
		}))
	}
	r.Route("/apis/web/v1", func(r chi.Router) {
		r.Use(middleware.SameOrigin)
		r.Get("/config", handlers.GetCfgHandler())

		r.Get("/profiles", handlers.ListProfilesHandler(db))
		r.With(middleware.RequireAdmin(db)).Post("/profiles", handlers.CreateProfileHandler(db))
		r.Route("/profiles/{slug}", func(r chi.Router) {
			r.Use(middleware.ProfileScope(db))
			r.Get("/", handlers.GetProfileHandler())
			r.With(middleware.RequireExport(db)).Get("/export", handlers.ExportHandler(db))
			bindProfileReads(r.With(middleware.RequireListening(db)), db)
			bindProfileHistoryReads(r.With(middleware.RequireListening(db)), db)
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireManagement(db, admin.ManageProfile))
				r.Patch("/", handlers.UpdateProfileHandler(db))
				r.Get("/management", handlers.ProfileManagementHandler(db))
				r.With(middleware.RequireAdmin(db)).Delete("/", handlers.DeleteProfileHandler(db))
				r.Put("/avatar", handlers.ProfileAvatarHandler(db))
				r.Delete("/avatar", handlers.ProfileAvatarHandler(db))
				r.Post("/import", profileImportHandler(db, mbz))
				r.Get("/relay", handlers.GetProfileRelayHandler(db))
				if management, ok := db.(handlers.RelayManagementStore); ok {
					r.With(middleware.RequireAdmin(db)).Put("/relay/permissions", handlers.RelayManagementHandler(management, "permission"))
					r.With(middleware.RequireAdmin(db)).Delete("/relay/permissions", handlers.RelayManagementHandler(management, "permission"))
					r.With(middleware.RequireAdmin(db)).Post("/relay/resume", handlers.RelayManagementHandler(management, "resume"))
				}
				r.Post("/relay/test", handlers.TestProfileRelayHandler(db))
				r.Put("/relay", handlers.SetProfileRelayHandler(db))
				r.Delete("/relay", handlers.SetProfileRelayHandler(db))
				r.Post("/listens", handlers.SubmitListenWithIDHandler(db))
				r.Delete("/listens", handlers.DeleteListenHandler(db))
				r.Get("/user/apikeys", handlers.GetApiKeysHandler(db))
				r.Post("/user/apikeys", handlers.GenerateApiKeyHandler(db))
				r.Patch("/user/apikeys/{id}", handlers.UpdateApiKeyLabelHandler(db))
				r.Delete("/user/apikeys/{id}", handlers.DeleteApiKeyHandler(db))
			})
		})
		// Transitional endpoints only resolve an unambiguous single profile.
		r.Group(func(r chi.Router) {
			r.Use(middleware.ProfileScope(db))
			bindProfileReads(r.With(middleware.RequireListening(db)), db)
		})
		// Retired reads must be 404 even while POST and DELETE still own this path.
		r.Get("/listens", http.NotFound)
		r.Get("/stats", http.NotFound)
		r.Options("/stats", http.NotFound)

		r.Post("/logout", handlers.LogoutHandler(db))
		r.With(loginLimit).Post("/login", handlers.LoginHandler(db))

		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			if !ready.Load() {
				http.Error(w, "not ready", http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
		})

		// Personal routes resolve their profile before authorizing the session.
		r.With(middleware.ProfileScope(db), middleware.RequireManagement(db, admin.ManageProfile)).Post("/listens", handlers.SubmitListenWithIDHandler(db))
		r.With(middleware.ProfileScope(db), middleware.RequireManagement(db, admin.ManageProfile)).Delete("/listens", handlers.DeleteListenHandler(db))

		r.With(middleware.ProfileScope(db), middleware.RequireManagement(db, admin.ManageProfile)).Get("/user/apikeys", handlers.GetApiKeysHandler(db))
		r.With(middleware.ProfileScope(db), middleware.RequireManagement(db, admin.ManageProfile)).Post("/user/apikeys", handlers.GenerateApiKeyHandler(db))
		r.With(middleware.ProfileScope(db), middleware.RequireManagement(db, admin.ManageProfile)).Patch("/user/apikeys/{id}", handlers.UpdateApiKeyLabelHandler(db))
		r.With(middleware.ProfileScope(db), middleware.RequireManagement(db, admin.ManageProfile)).Delete("/user/apikeys/{id}", handlers.DeleteApiKeyHandler(db))

		r.With(middleware.RequireManagement(db, admin.ManageAccount)).Get("/user", handlers.MeHandler())
		r.With(middleware.RequireManagement(db, admin.ManageAccount)).Patch("/user", handlers.UpdateUserHandler(db))

		r.With(middleware.ProfileScope(db), middleware.RequireExport(db)).Get("/export", handlers.ExportHandler(db))
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireAdmin(db))

			r.Delete("/artist/{id}", handlers.DeleteArtistHandler(db))
			r.Delete("/artist/{id}/aliases", handlers.DeleteArtistAliasHandler(db))
			r.Post("/artist/{id}/merge", handlers.MergeArtistsHandler(db))
			r.Post("/artist/{id}/aliases", handlers.CreateArtistAliasHandler(db))
			r.Patch("/artist/{id}", handlers.UpdateArtistHandler(db))
			r.Patch("/artist/{id}/image", handlers.ReplaceArtistImageHandler(db))
			r.Patch("/artist/{id}/aliases/primary", handlers.SetPrimaryArtistAliasHandler(db))

			r.Delete("/album/{id}", handlers.DeleteAlbumHandler(db))
			r.Delete("/album/{id}/aliases", handlers.DeleteAlbumAliasHandler(db))
			r.Post("/album/{id}/merge", handlers.MergeAlbumsHandler(db))
			r.Post("/album/{id}/aliases", handlers.CreateAlbumAliasHandler(db))
			r.Patch("/album/{id}", handlers.UpdateAlbumHandler(db))
			r.Patch("/album/{id}/image", handlers.ReplaceAlbumImageHandler(db))
			r.Patch("/album/{id}/aliases/primary", handlers.SetPrimaryAlbumAliasHandler(db))
			r.Patch("/album/{id}/artists/{artist_id}", handlers.SetPrimaryAlbumArtistHandler(db))

			r.Delete("/track/{id}", handlers.DeleteTrackHandler(db))
			r.Delete("/track/{id}/aliases", handlers.DeleteTrackAliasHandler(db))
			r.Delete("/track/{id}/artists/{artist_id}", handlers.DeleteTrackArtistHandler(db))
			r.Post("/track/{id}/merge", handlers.MergeTracksHandler(db))
			r.Post("/track/{id}/merge/undo", handlers.UndoTrackMergeHandler(db))
			r.Post("/track/{id}/aliases", handlers.CreateTrackAliasHandler(db))
			r.Post("/track/{id}/artists", handlers.AddTrackArtistsHandler(db))
			r.Patch("/track/{id}", handlers.UpdateTrackHandler(db))
			r.Patch("/track/{id}/aliases/primary", handlers.SetPrimaryTrackAliasHandler(db))
			r.Patch("/track/{id}/artists/{artist_id}", handlers.SetPrimaryTrackArtistHandler(db))

			r.Delete("/data", handlers.PurgeAllDataHandler(db))
		})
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

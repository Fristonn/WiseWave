package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"

	"wisewave-runtime/internal/cache"
	"wisewave-runtime/internal/config"
	"wisewave-runtime/internal/downloader"
	"wisewave-runtime/internal/err"
	"wisewave-runtime/internal/external/gaana"
	"wisewave-runtime/internal/external/jiosaavn"
	"wisewave-runtime/internal/external/spotify"
	"wisewave-runtime/internal/handlers"
	"wisewave-runtime/internal/innertube"
	"wisewave-runtime/internal/lyrics"
	"wisewave-runtime/internal/storage"
)

func Run() error {
	config.ConfigureDNS()
	cfg := config.Load()
	listener, failure := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", cfg.Port))
	if failure != nil {
		return fmt.Errorf("failed to listen: %w", failure)
	}
	defer listener.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app := fiber.New(fiber.Config{
		AppName:      "WiseWave Native Runtime (Go Fiber)",
		ServerHeader: "WiseWave",
		ErrorHandler: err.FiberErrorHandler,
		ReadTimeout:  15 * time.Second,
		IdleTimeout:  60 * time.Second,
	})

	addr := listener.Addr().String()
	baseURL := "http://" + addr
	_, port, _ := net.SplitHostPort(addr)
	localhost := net.JoinHostPort("localhost", port)
	trustedOrigin := runtimeOrigin(cfg.Environment, baseURL, "http://"+localhost)
	app.Use(recover.New())
	app.Use(logger.New(logger.Config{
		Format: "[${time}] ${status} - ${latency} ${method} ${path}\n",
	}))

	app.Use(requireLocalRequest(addr, localhost, trustedOrigin))

	app.Use(cors.New(cors.Config{
		AllowOriginsFunc: trustedOrigin,
		AllowHeaders:     "Origin, Content-Type, Accept, Range, Authorization",
		AllowMethods:     "GET, POST, HEAD, OPTIONS",
	}))

	catalog := storage.NewCatalog(cfg.MediaDir, baseURL)
	streamCache := cache.NewStreamCache()
	tubeClient := innertube.NewClient()
	saavnClient := jiosaavn.NewClient()
	gaanaClient := gaana.NewClient()
	spotifyClient := spotify.NewClient()
	lyricsService := lyrics.NewService(tubeClient.MusicClient)
	downloadService := downloader.NewService(catalog, cfg.MediaDir, tubeClient, saavnClient, gaanaClient, spotifyClient, lyricsService, streamCache)

	streamHandler := handlers.NewStreamHandler(catalog, cfg.MediaDir, tubeClient, streamCache, saavnClient, gaanaClient, spotifyClient)
	trackHandler := handlers.NewTrackHandler(catalog, tubeClient, spotifyClient)
	lyricsHandler := handlers.NewLyricsHandler(lyricsService)
	downloadHandler := handlers.NewDownloadHandler(downloadService)
	authorizeWrite := requireWriteToken(os.Getenv("WISEWAVE_RUNTIME_TOKEN"))

	api := app.Group("/api/v1")
	{
		api.Get("/health", func(c *fiber.Ctx) error {
			return c.JSON(fiber.Map{
				"app":            "wisewave",
				"status":         "online",
				"tracks_indexed": len(catalog.GetAllTracks()),
				"media_dir":      cfg.MediaDir,
			})
		})

		api.Get("/tracks", trackHandler.GetTracks)
		api.Get("/tracks/:id", trackHandler.GetTrack)
		api.Get("/search", trackHandler.Search)
		api.Get("/popular", trackHandler.Popular)
		api.Get("/radio", trackHandler.Radio)
		api.Post("/discover", trackHandler.Discover)
		api.Get("/albums", trackHandler.GetAlbums)
		api.Get("/catalog/artists/:id", trackHandler.CatalogArtist)
		api.Get("/catalog/albums/:id", trackHandler.CatalogAlbum)
		api.Get("/catalog/search", trackHandler.CatalogSearch)
		api.Get("/catalog/new-releases", trackHandler.CatalogNewReleases)
		api.Get("/music/:kind/:id?", trackHandler.Music)

		api.Get("/spotify/tracks/:id", trackHandler.GetSpotifyTrack)
		api.Get("/spotify/playlists/:id", trackHandler.GetSpotifyPlaylist)
		api.Get("/spotify/playlists", trackHandler.GetSpotifyPlaylist)

		api.Post("/download", authorizeWrite, downloadHandler.HandleDownload)
		api.Get("/offline/tracks", downloadHandler.HandleListOffline)
		api.Get("/download/:id/audio", downloadHandler.HandleDownloadAudio)
		api.Get("/download/:id/lyrics", downloadHandler.HandleDownloadLyrics)
		api.Get("/download/:id/bundle", downloadHandler.HandleDownloadBundle)

		api.Post("/rescan", authorizeWrite, func(c *fiber.Ctx) error {
			count := catalog.Rescan()
			return c.JSON(fiber.Map{
				"message":        "Library rescan complete",
				"indexed_tracks": count,
			})
		})

		api.Get("/stream/:id", streamHandler.HandleStream)
		api.Get("/resolve/:id", streamHandler.HandleResolve)
		api.Get("/artwork/:id", streamHandler.HandleArtwork)

		api.Get("/lyrics", lyricsHandler.HandleLyrics)
	}

	log.Printf("WiseWave Runtime starting on %s\n", baseURL)
	log.Printf("Audio media directory: %s\n", cfg.MediaDir)
	return serveRuntime(ctx, app, listener)
}

func requireLocalRequest(addr, localhost string, trustedOrigin func(string) bool) fiber.Handler {
	return func(c *fiber.Ctx) error {
		host := string(c.Request().Header.Host())
		if host != addr && !strings.EqualFold(host, localhost) {
			return c.SendStatus(fiber.StatusForbidden)
		}
		origin := c.Get("Origin")
		if (origin != "" && !trustedOrigin(origin)) || (origin == "" && c.Get("Sec-Fetch-Site") == "cross-site") {
			return c.Status(fiber.StatusForbidden).SendString("Forbidden cross-site request")
		}
		return c.Next()
	}
}

func runtimeOrigin(environment, bindOrigin, localhostOrigin string) func(string) bool {
	return func(origin string) bool {
		switch origin {
		case bindOrigin, localhostOrigin:
			return true
		case "http://127.0.0.1:5173", "http://localhost:5173":
			return environment == "development"
		default:
			return false
		}
	}
}

func requireWriteToken(token string) fiber.Handler {
	expected := sha256.Sum256([]byte(token))
	return func(c *fiber.Ctx) error {
		provided, hasBearer := strings.CutPrefix(c.Get(fiber.HeaderAuthorization), "Bearer ")
		actual := sha256.Sum256([]byte(provided))
		if token == "" || !hasBearer || subtle.ConstantTimeCompare(expected[:], actual[:]) != 1 {
			c.Set(fiber.HeaderWWWAuthenticate, "Bearer")
			return c.SendStatus(fiber.StatusUnauthorized)
		}
		return c.Next()
	}
}

func serveRuntime(ctx context.Context, app *fiber.App, listener net.Listener) error {
	ready := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- app.Listener(&runtimeListener{Listener: listener, ready: ready})
	}()
	select {
	case failure := <-result:
		return failure
	case <-ready:
	}
	select {
	case failure := <-result:
		return failure
	case <-ctx.Done():
		log.Println("Shutting down WiseWave runtime...")
		shutdownErr := app.ShutdownWithTimeout(5 * time.Second)
		serveErr := <-result
		if shutdownErr != nil {
			return shutdownErr
		}
		return serveErr
	}
}

type runtimeListener struct {
	net.Listener
	ready chan struct{}
	once  sync.Once
}

func (listener *runtimeListener) Accept() (net.Conn, error) {
	listener.once.Do(func() { close(listener.ready) })
	conn, err := listener.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return runtimeConn{Conn: conn}, nil
}

type runtimeConn struct {
	net.Conn
}

func (conn runtimeConn) Write(data []byte) (int, error) {
	if err := conn.SetWriteDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return 0, err
	}
	return conn.Conn.Write(data)
}

package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"doproj/internal/auth"
	"doproj/internal/config"
	"doproj/internal/database"
	"doproj/internal/middleware"
	"doproj/internal/repository"
	"doproj/internal/scraper"
	"doproj/internal/services/game"
	game_handlers "doproj/internal/services/game/transport"
	"doproj/internal/services/multiplayer"
	multiplayer_handlers "doproj/internal/services/multiplayer/transport"
	"doproj/internal/services/user"
	user_handlers "doproj/internal/services/user/transport"
	"doproj/pkg/opendota"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.LoadConfig()
	if err != nil {
		return err
	}
	db, err := database.InitDB(cfg)
	if err != nil {
		return err
	}
	defer func() {
		if sqlDB, err := db.DB(); err == nil {
			if err := sqlDB.Close(); err != nil {
				log.Printf("database close: %v", err)
			}
		}
	}()
	rdb, err := database.InitRedis(cfg)
	if err != nil {
		return err
	}
	defer func() {
		if err := rdb.Close(); err != nil {
			log.Printf("redis close: %v", err)
		}
	}()

	repo := repository.NewGormRepo(db)

	// Registered after the DB/Redis defers, so it runs before they close.
	stopScraper := startScraper(cfg, repo)
	defer stopScraper()

	tokenManager := auth.NewTokenManager(cfg)
	authBouncer := middleware.NewAuthMiddleware(tokenManager)

	gameHandler := game_handlers.NewGameHandler(game.NewGameService(repo))
	userHandler := user_handlers.NewUserHandler(user.NewUserService(repo, tokenManager))
	matchmaker := multiplayer.NewMatchmaker(repo)
	wsHandler := multiplayer_handlers.NewWebSocketHandler(auth.NewRedisTicketStore(rdb), matchmaker)

	mux := http.NewServeMux()
	// API
	mux.HandleFunc("GET /round", authBouncer.Authenticate(gameHandler.GetRound))
	mux.HandleFunc("POST /round", authBouncer.Authenticate(gameHandler.MakeGuess))
	mux.HandleFunc("GET /heroes", gameHandler.GetHeroes)
	mux.HandleFunc("GET /ws", wsHandler.HandleConnections)
	mux.HandleFunc("POST /ws-ticket", authBouncer.Authenticate(wsHandler.IssueTicket))
	mux.HandleFunc("POST /register", userHandler.Register)
	mux.HandleFunc("POST /login", userHandler.Login)
	mux.HandleFunc("GET /top-players", userHandler.GetTopPlayers)
	mux.HandleFunc("GET /stats", authBouncer.Authenticate(userHandler.GetUserStats))
	// Pages
	mux.Handle("GET /static/", revalidate(http.StripPrefix("/static/", http.FileServer(noDirectoryListing{http.Dir("static")}))))
	mux.HandleFunc("GET /{$}", servePage("static/index.html"))
	mux.HandleFunc("GET /login", servePage("static/login.html"))
	mux.HandleFunc("GET /game", servePage("static/game.html"))
	mux.HandleFunc("GET /duel", servePage("static/duel.html"))

	srv := &http.Server{
		Addr:              ":" + cfg.ServerPort,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		log.Printf("Server starting on %s", srv.Addr)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}

	log.Println("Shutting down")
	matchmaker.AbortActiveMatches()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP shutdown: %v", err)
	}
	return nil
}

// startScraper syncs OpenDota data in the background: once now, then every
// cfg.ScraperInterval. The returned function stops it and waits for it to exit.
func startScraper(cfg *config.Config, repo *repository.GormRepo) (stop func()) {
	if !cfg.ScraperEnabled {
		log.Println("scraper: disabled (SCRAPER_ENABLED=false)")
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	job := scraper.NewScraper(repo, opendota.NewOpenDotaClient())
	go func() {
		defer close(done)
		log.Printf("scraper: syncing now and every %s (%d games per run)", cfg.ScraperInterval, cfg.ScraperGamesPerRun)
		job.Schedule(ctx, cfg.ScraperInterval, cfg.ScraperGamesPerRun)
	}()
	return func() {
		cancel()
		<-done
	}
}

func servePage(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, path)
	}
}

// revalidate makes browsers check with the server before reusing a cached
// file, so a deploy is picked up on the next load. Unchanged files still cost
// only a 304 thanks to Last-Modified.
func revalidate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// noDirectoryListing hides directory indexes under /static/.
type noDirectoryListing struct {
	fs http.FileSystem
}

func (n noDirectoryListing) Open(name string) (http.File, error) {
	file, err := n.fs.Open(name)
	if err != nil {
		return nil, err
	}
	stat, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if stat.IsDir() {
		_ = file.Close()
		return nil, os.ErrNotExist
	}
	return file, nil
}

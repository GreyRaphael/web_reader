package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"web_reader/internal/auth"
	"web_reader/internal/config"
	workspacefs "web_reader/internal/filesystem"
	"web_reader/internal/server"
	"web_reader/internal/updater"
	"web_reader/internal/version"
	"web_reader/internal/webui"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "-version" || os.Args[1] == "--version" || os.Args[1] == "-v") {
		fmt.Printf("web-reader %s\n", version.Get())
		return
	}

	if err := runServer(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runServer(args []string) error {
	cfg, err := config.Parse(args)
	if err != nil {
		return fmt.Errorf("configuration error: %w", err)
	}
	files, err := workspacefs.New(cfg.Workspace, cfg.MaxTextSize)
	if err != nil {
		return fmt.Errorf("workspace error: %w", err)
	}
	assets, err := webui.Dist()
	if err != nil {
		return fmt.Errorf("frontend assets error: %w", err)
	}

	authState, err := config.EnsureAdminAuth(config.DefaultAdminPassword)
	if err != nil {
		return fmt.Errorf("admin auth error: %w", err)
	}
	if authState.Seeded || authState.MustChangePassword {
		slog.Warn("================================================================")
		slog.Warn("⚠️  当前管理员账号正在使用默认初始密码，请首次登录后立即修改！")
		slog.Warn("    用户名: " + cfg.Username)
		slog.Warn("    在修改默认密码前，系统将拦截所有业务操作。")
		slog.Warn("================================================================")
	}

	sessions := auth.NewStore(cfg.SessionTTL, cfg.SecureCookie)
	authHandler := auth.NewHandler(
		cfg.Username,
		authState.PasswordHash,
		sessions,
		auth.NewLoginLimiter(10, time.Minute),
		auth.WithMustChangePassword(authState.MustChangePassword),
		auth.WithPasswordSaver(func(_ context.Context, hash []byte, mustChange bool) error {
			return config.SaveAdminPassword(hash, mustChange)
		}),
		auth.WithChangePasswordLimiter(auth.NewLoginLimiter(20, time.Minute)),
	)

	var srvRef *http.Server
	restartTrigger := func() {
		go func() {
			slog.Info("preparing to restart server after update...")
			time.Sleep(1 * time.Second)
			if srvRef != nil {
				shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = srvRef.Shutdown(shutdownCtx)
				cancel()
			}
			exePath, err := os.Executable()
			if err != nil {
				slog.Error("failed to find executable for restart", "error", err)
				os.Exit(1)
			}
			exePath, err = filepath.EvalSymlinks(exePath)
			if err != nil {
				slog.Error("failed to resolve executable symlink", "error", err)
				os.Exit(1)
			}
			cmd := exec.Command(exePath, os.Args[1:]...)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			cmd.Env = os.Environ()
			updater.SetupDetachedProcess(cmd)
			if err := cmd.Start(); err != nil {
				slog.Error("failed to start new process after update", "error", err)
				return
			}
			slog.Info("new process started, exiting current process", "pid", cmd.Process.Pid)
			os.Exit(0)
		}()
	}

	app := server.New(server.Config{
		AppConfig:       cfg,
		Auth:            authHandler,
		Sessions:        sessions,
		Files:           files,
		Assets:          assets,
		TerminalEnabled: config.LoadSavedTerminalEnabled(),
		RestartTrigger:  restartTrigger,
	})
	srvRef = app.HTTPServer()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go sessions.RunCleanup(ctx)

	httpServer := srvRef
	serveErr := make(chan error, 1)
	go func() {
		slog.Info("web reader starting", "addr", cfg.Addr, "workspace", cfg.Workspace, "admin_user", cfg.Username)
		serveErr <- httpServer.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		stop()
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("web reader stopped unexpectedly", "error", err)
			return err
		}
		slog.Info("web reader stopped")
		return nil
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown failed", "error", err)
	}
	<-serveErr
	slog.Info("web reader stopped")
	return nil
}

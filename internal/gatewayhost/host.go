// Package gatewayhost 管理网关进程内的服务和共享资源，供原版和扩展版入口共用。
package gatewayhost

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"rf4server/internal/config"
	"rf4server/internal/gateway"
	"rf4server/internal/metrics"
	"rf4server/internal/store"
)

// Runtime 是网关扩展可以使用的共享运行时。
//
// 扩展应通过 Hooks.Configure 安装在服务启动前，复用已有的登录 HTTPS
// 端口和隧道，而不是另起一套网关进程或监听器。
type Runtime struct {
	DB       *store.DB
	Metrics  *metrics.Server
	Tunnel   *gateway.TunnelManager
	Realtime *gateway.RealtimeServer
	Login    *gateway.LoginServer
	// Ready 在登录、realtime 和隧道服务全部启动且观测服务标记就绪后关闭。
	// 扩展应在 Configure 中异步等待它，并继续监听 Configure 的 context 取消。
	Ready <-chan struct{}
}

// Hooks 只参与启动装配。零值使用原版网关。
type Hooks struct {
	// AfterMigrate 在共享数据库迁移后安装扩展表或默认数据。
	AfterMigrate func(context.Context, *store.DB) error
	// Configure 在所有网关服务构建后、开始监听前安装扩展。返回的清理函数
	// 会在停止网络服务后、关闭数据库前执行一次。
	Configure func(context.Context, Runtime) (cleanup func(), err error)
	// AfterReady 在登录和 realtime 服务已启动、但对外就绪状态发布前执行。
	// 适合启动依赖完整网关运行时的扩展任务。返回错误会走统一停机清理。
	AfterReady func(context.Context, Runtime) error
}

// Run 持有观测服务、数据库、登录服务、realtime 服务和隧道管理器，返回前
// 完成清理。调用方只负责进程信号。
func Run(ctx context.Context, cfg *config.Config, log *slog.Logger, hooks Hooks) error {
	if ctx.Err() != nil {
		return nil
	}

	obs := metrics.NewServer(cfg.Gateway.ObsAddr, "gateway")
	obsErr := obs.Start()
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := obs.Shutdown(shutdown); err != nil {
			log.Warn("关闭观测服务失败", "err", err)
		}
	}()

	db, err := store.OpenWithStatic(cfg.SQLite.Path, cfg.SQLite.StaticPath)
	if err != nil {
		return fmt.Errorf("SQLite 打开失败: %w", err)
	}
	defer db.Close()
	if err := db.Migrate(); err != nil {
		return fmt.Errorf("迁移失败: %w", err)
	}
	if ctx.Err() != nil {
		return nil
	}
	if hooks.AfterMigrate != nil {
		if err := hooks.AfterMigrate(ctx, db); err != nil {
			return fmt.Errorf("安装网关扩展: %w", err)
		}
	}
	if ctx.Err() != nil {
		return nil
	}

	if err := gateway.EnsureCertForHost(cfg.Gateway.CertFile, cfg.Gateway.KeyFile, cfg.Gateway.LoginDomain, cfg.Gateway.AdvertiseHost); err != nil {
		return fmt.Errorf("TLS 证书不可用: %w", err)
	}
	storage := gateway.NewSQLiteStore(db, log)
	log.Info("SQLite 已连接", "path", cfg.SQLite.Path, "static", cfg.SQLite.StaticPath)

	tm := gateway.NewTunnelManager(cfg.Gateway.Tunnel.Addr, cfg.Gateway.Tunnel.PSK, log, obs, nil)
	rt := gateway.NewRealtimeServer(cfg.Gateway, storage, log, tm, obs)
	tm.SetGateway(rt)

	login, err := gateway.NewLoginServer(cfg.Gateway, storage, log, obs)
	if err != nil {
		_ = rt.Close()
		tm.Close()
		return fmt.Errorf("登录服务构建失败: %w", err)
	}

	var hookCancel context.CancelFunc
	var hookCleanup func()
	runtimeCtx := ctx
	if hooks.Configure != nil || hooks.AfterReady != nil {
		runtimeCtx, hookCancel = context.WithCancel(ctx)
		defer func() {
			hookCancel()
			if hookCleanup != nil {
				hookCleanup()
			}
		}()
	}
	ready := make(chan struct{})
	runtime := Runtime{DB: db, Metrics: obs, Tunnel: tm, Realtime: rt, Login: login, Ready: ready}
	if hooks.Configure != nil {
		hookCleanup, err = hooks.Configure(runtimeCtx, runtime)
		if err != nil {
			_ = rt.Close()
			tm.Close()
			return fmt.Errorf("装配网关扩展: %w", err)
		}
	}

	var shutdownOnce sync.Once
	shutdown := func() {
		shutdownOnce.Do(func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := login.Shutdown(shutdownCtx); err != nil {
				log.Warn("关闭登录服务失败", "err", err)
			}
			if err := rt.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
				log.Warn("关闭 realtime 服务失败", "err", err)
			}
			tm.Close()
		})
	}
	defer shutdown()

	// Configure hooks must finish before either client-facing service binds a
	// socket. An extension failure therefore cannot leave a half-configured
	// realtime listener reachable.
	if err := rt.Listen(); err != nil {
		return err
	}
	rtErr := make(chan error, 1)
	go func() { rtErr <- rt.Serve() }()
	loginErr, err := login.Start()
	if err != nil {
		return err
	}
	if hooks.AfterReady != nil {
		if err := hooks.AfterReady(runtimeCtx, runtime); err != nil {
			return fmt.Errorf("启动网关扩展: %w", err)
		}
	}

	var lanStrs []string
	for _, ip := range config.LocalLANIPs() {
		lanStrs = append(lanStrs, ip.String())
	}
	log.Info("gateway 就绪", "login", cfg.Gateway.LoginAddr,
		"login_compat", cfg.Gateway.LoginCompatAddr,
		"advertise", fmt.Sprintf("%s:%d", cfg.Gateway.AdvertiseHost, cfg.Gateway.AdvertisePort),
		"lan_ips", lanStrs)
	obs.SetReady(true)
	close(ready)

	var cause error
	select {
	case <-ctx.Done():
	case err := <-obsErr:
		cause = fmt.Errorf("观测端口异常退出: %w", err)
	case err := <-rtErr:
		cause = fmt.Errorf("realtime 服务异常退出: %w", err)
	case err := <-loginErr:
		cause = fmt.Errorf("登录服务异常退出: %w", err)
	}
	obs.SetReady(false)
	if cause != nil {
		return cause
	}
	return nil
}

package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/deeplooplabs/igniti"
	infrahealth "github.com/torchwoodcloud/torchwood/internal/infra/health"
	"google.golang.org/grpc"
	grpchealth "google.golang.org/grpc/health"
	grpc_health_v1 "google.golang.org/grpc/health/grpc_health_v1"
)

// GRPCAPIService 是 grpcapi server.New 装配产物（gs）到 igniti.Unit 生命周期的
// 适配器：grpc.Server 由 grpcapi server.New 装配（服务注册、拦截器链、启动期
// 断言），listener 在构造期提前绑定（端口冲突同步暴露），Up/Down 委托 Run/Shutdown
// 托管 Serve 与 GracefulStop。依赖健康同时注册进共享的 *igniti.Health（HTTP
// /healthz/readiness 同源），gRPC grpc.health.v1 由轮询聚合（10s 周期、5s 限时，
// 摘流期自动 NOT_SERVING）。
type GRPCAPIService struct {
	name      string
	ln        net.Listener
	gs        *grpc.Server
	health    *grpchealth.Server
	appHealth *igniti.Health
	logger    *slog.Logger
	// timeout 是 GracefulStop 的上限（server.grpc.timeout，默认 30s）。
	timeout time.Duration

	started       atomic.Bool
	running       atomic.Bool
	stopRequested atomic.Bool

	mu         sync.Mutex
	pollCancel context.CancelFunc
	shutOnce   sync.Once
	shutErr    error
}

var _ igniti.Unit = (*GRPCAPIService)(nil)

func NewGRPCAPIService(name, addr string, gs *grpc.Server, h *igniti.Health, checkers *infrahealth.Checkers, timeout time.Duration, logger *slog.Logger) (*GRPCAPIService, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if h == nil {
		h = igniti.NewHealth()
	}
	if checkers != nil {
		if err := checkers.RegisterHealth(h); err != nil {
			return nil, fmt.Errorf("register dependency health checks: %w", err)
		}
	}
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen grpc addr %q: %w", addr, err)
	}
	s := &GRPCAPIService{
		name:      name,
		ln:        lis,
		gs:        gs,
		health:    grpchealth.NewServer(),
		appHealth: h,
		logger:    logger,
		timeout:   timeout,
	}
	// 自注册 grpc.health.v1（grpcapi server.New 以 DisableHealth 禁用了内置 health，
	// 避免双重注册）；初始 NOT_SERVING，进入 Run 并探测通过后置 SERVING。
	grpc_health_v1.RegisterHealthServer(gs, s.health)
	s.health.SetServingStatus("", grpc_health_v1.HealthCheckResponse_NOT_SERVING)
	s.health.SetServingStatus(s.name, grpc_health_v1.HealthCheckResponse_NOT_SERVING)
	return s, nil
}

func (s *GRPCAPIService) Name() string { return s.name }

// Ready 兼容旧的监听就绪等待语义（igniti 形态下 listener 已在构造期就绪并监听）。
func (s *GRPCAPIService) Ready() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

func (s *GRPCAPIService) Run(ctx context.Context) error {
	if !s.started.CompareAndSwap(false, true) {
		return errors.New("grpc api service: Run called more than once")
	}
	s.logger.InfoContext(ctx, "starting gRPC server, listening on "+s.ln.Addr().String())
	pollCtx, cancelPoll := context.WithCancel(context.Background())
	s.mu.Lock()
	s.pollCancel = cancelPoll
	s.mu.Unlock()
	defer func() {
		cancelPoll()
		s.running.Store(false)
	}()

	if s.appHealth.State() == igniti.StateDraining {
		s.setServing(false)
	} else {
		s.updateHealthStatus(pollCtx)
	}
	s.startHealthPoller(pollCtx)

	s.running.Store(true)
	serveErr := s.gs.Serve(s.ln)
	// 正常关停：Shutdown 关闭 listener / GracefulStop 导致 Serve 返回属关停流程。
	if s.stopRequested.Load() || errors.Is(serveErr, grpc.ErrServerStopped) || errors.Is(serveErr, net.ErrClosed) {
		return nil
	}
	return serveErr
}

func (s *GRPCAPIService) Shutdown(ctx context.Context) error {
	s.shutOnce.Do(func() {
		s.logger.InfoContext(ctx, "stopping gRPC server")
		s.running.Store(false)
		s.stopRequested.Store(true)
		s.setServing(false)

		s.mu.Lock()
		if s.pollCancel != nil {
			s.pollCancel()
			s.pollCancel = nil
		}
		s.mu.Unlock()

		// GracefulStop 上限 = min(ctx 剩余预算, s.timeout)。
		stopCtx := ctx
		var cancel context.CancelFunc
		if s.timeout > 0 {
			stopCtx, cancel = context.WithTimeout(ctx, s.timeout)
			defer cancel()
		}
		done := make(chan struct{})
		go func() {
			s.gs.GracefulStop()
			close(done)
		}()
		select {
		case <-done:
			s.shutErr = nil
		case <-stopCtx.Done():
			s.gs.Stop() // 预算耗尽：强制关停，不放大排水窗口
			s.shutErr = fmt.Errorf("grpc api service: graceful stop timed out: %w", stopCtx.Err())
		}
		if s.ln != nil {
			if err := s.ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) && s.shutErr == nil {
				s.shutErr = err
			}
		}
	})
	return s.shutErr
}

// Up adapts the service to igniti v0.4's Up/Down Unit contract.
func (s *GRPCAPIService) Up(ctx context.Context) error { return s.Run(ctx) }

// Down adapts the service to igniti v0.4's Up/Down Unit contract.
func (s *GRPCAPIService) Down(ctx context.Context) error { return s.Shutdown(ctx) }

func (s *GRPCAPIService) setServing(ok bool) {
	st := grpc_health_v1.HealthCheckResponse_NOT_SERVING
	if ok {
		st = grpc_health_v1.HealthCheckResponse_SERVING
	}
	s.health.SetServingStatus("", st)
	s.health.SetServingStatus(s.name, st)
}

// startHealthPoller 轮询依赖健康（10s 周期，5s 限时；摘流状态立即 NOT_SERVING）。
func (s *GRPCAPIService) startHealthPoller(ctx context.Context) {
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				s.updateHealthStatus(ctx)
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (s *GRPCAPIService) updateHealthStatus(ctx context.Context) {
	if s.appHealth.State() == igniti.StateDraining {
		s.setServing(false)
		return
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.appHealth.Check(probeCtx); err != nil {
		s.setServing(false)
		return
	}
	s.setServing(true)
}

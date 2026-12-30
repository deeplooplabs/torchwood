package bootkit

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/deeplooplabs/igniti"
)

// Runner 是可由 RunnerService 驱动的后台消费端口最小形态（如
// shared.RealtimeFanout、*infraevents.OutboxWorker）。
type Runner interface {
	Run(ctx context.Context) error
}

// RunnerService 把 Run(ctx) error 型后台消费端口适配为 igniti.Unit：Up/Down
// 委托给 Run/Shutdown；Run 阻塞运行底层消费循环，Shutdown 取消内部派生上下文
// 并有界等待退出（兼容与 Run 并发或 Run 返回后调用的 igniti 关停交错）。
type RunnerService struct {
	name   string
	runner Runner
	logger *slog.Logger

	mu      sync.Mutex
	cancel  context.CancelFunc
	started bool
	done    chan struct{}
}

var _ igniti.Unit = (*RunnerService)(nil)

// Up adapts RunnerService to igniti v0.4's Up/Down Unit contract.
func (s *RunnerService) Up(ctx context.Context) error { return s.Run(ctx) }

// Down adapts RunnerService to igniti v0.4's Up/Down Unit contract.
func (s *RunnerService) Down(ctx context.Context) error { return s.Shutdown(ctx) }

// NewRunnerService 构造后台消费服务壳。
func NewRunnerService(name string, runner Runner, logger *slog.Logger) *RunnerService {
	if logger == nil {
		logger = slog.Default()
	}
	return &RunnerService{
		name:   name,
		runner: runner,
		logger: logger,
		done:   make(chan struct{}),
	}
}

func (s *RunnerService) Name() string { return s.name }

// Run 阻塞运行底层 Runner 直至其返回。被取消导致的 context.Canceled 归一化为
// nil（igniti 自身也按取消归一）；非取消错误上抛给 igniti.Run 触发整体关停。
func (s *RunnerService) Run(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.cancel = cancel
	s.started = true
	s.mu.Unlock()
	defer cancel()
	defer close(s.done)

	err := s.runner.Run(runCtx)
	if err != nil && !errors.Is(err, context.Canceled) {
		s.logger.Error(s.name+" stopped with error", "error", err)
		return err
	}
	return nil
}

// Shutdown 取消内部运行上下文并在 ctx 预算内等待 Run 退出。幂等，可在 Run
// 启动前或返回后安全调用。
func (s *RunnerService) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	cancel := s.cancel
	started := s.started
	s.mu.Unlock()
	if !started {
		return nil
	}
	if cancel != nil {
		cancel()
	}
	select {
	case <-s.done:
		s.logger.Info(s.name + " stopped")
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

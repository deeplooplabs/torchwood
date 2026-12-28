package bootkit

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/deeplooplabs/igniti"
	"github.com/stretchr/testify/require"
)

type fakeRunner struct {
	entered chan struct{}
	exited  chan struct{}
	ctxErr  error
	err     error
}

func (f *fakeRunner) Run(ctx context.Context) error {
	if f.entered != nil {
		close(f.entered)
	}
	<-ctx.Done()
	f.ctxErr = ctx.Err()
	if f.exited != nil {
		close(f.exited)
	}
	if f.err != nil {
		return f.err
	}
	return ctx.Err()
}

// 契约：作为 igniti.Unit 运行——Run 阻塞到 Shutdown 取消上下文或有界等待退出。
func TestRunnerServiceLifecycle(t *testing.T) {
	r := &fakeRunner{entered: make(chan struct{}), exited: make(chan struct{})}
	svc := NewRunnerService("test-runner", r, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.Equal(t, "test-runner", svc.Name())

	runErr := make(chan error, 1)
	go func() { runErr <- svc.Run(context.Background()) }()
	<-r.entered

	select {
	case err := <-runErr:
		t.Fatalf("Run 在取消前就返回: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, svc.Shutdown(ctx))
	<-r.exited
	require.ErrorIs(t, r.ctxErr, context.Canceled)
	require.NoError(t, <-runErr)
	// 幂等：再次 Shutdown 仍立即成功。
	require.NoError(t, svc.Shutdown(ctx))
}

func TestRunnerServiceShutdownWithoutRun(t *testing.T) {
	svc := NewRunnerService("idle", &fakeRunner{}, nil)
	require.NoError(t, svc.Shutdown(context.Background()))
}

func TestRunnerServicePropagatesFailureToIgniti(t *testing.T) {
	boom := errors.New("consumer broken")
	r := &fakeRunner{entered: make(chan struct{})}
	// 用立即失败的 runner（不等 ctx.Done）。
	svc := NewRunnerService("fail-runner", runnerFunc(func(ctx context.Context) error { return boom }), slog.New(slog.NewTextHandler(io.Discard, nil)))
	err := igniti.Run(context.Background(), []igniti.Unit{svc},
		igniti.WithDrainTimeout(0), igniti.WithShutdownTimeout(time.Second), igniti.WithCloseTimeout(time.Second))
	require.ErrorIs(t, err, boom)
	_ = r
}

type runnerFunc func(ctx context.Context) error

func (f runnerFunc) Run(ctx context.Context) error { return f(ctx) }

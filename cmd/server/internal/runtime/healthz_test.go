package runtime

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deeplooplabs/orbit"
	orbithealth "github.com/deeplooplabs/orbit/contrib/builtin/health"
	orbithttp "github.com/deeplooplabs/orbit/contrib/builtin/http"
	"github.com/stretchr/testify/require"
)

// TestHealthz_Readiness 用真实监听验证 orbit.Health + contrib/builtin/health：
// Running 且 checkers 全 ok → readiness 200；任一失败 → 503；进入摘流
// （Draining）后 readiness → 503 而 liveness 恒 200。gateway 复用同一机制。
func TestHealthz_Readiness(t *testing.T) {
	probe := func(url string) (int, error) {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
		if err != nil {
			return 0, err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, err
		}
		defer func() { _ = resp.Body.Close() }()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, nil
	}

	getStatus := func(t *testing.T, url string) int {
		t.Helper()
		var code int
		var err error
		require.Eventually(t, func() bool {
			code, err = probe(url)
			return err == nil
		}, 5*time.Second, 20*time.Millisecond)
		return code
	}

	t.Run("running healthy and draining transitions", func(t *testing.T) {
		lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
		require.NoError(t, err)
		base := "http://" + lis.Addr().String()

		h := orbit.NewHealth()
		var failed atomic.Bool
		require.NoError(t, h.Register("db", func(ctx context.Context) error {
			if failed.Load() {
				return errors.New("db down")
			}
			return nil
		}))
		liveness := orbithealth.LivenessHandler(h)
		readiness, err := orbithealth.ReadinessHandler(h)
		require.NoError(t, err)
		mux := http.NewServeMux()
		mux.Handle("/healthz/liveness", liveness)
		mux.Handle("/healthz/readiness", readiness)

		srv := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
		unit := orbithttp.New(srv, lis)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			done <- orbit.Run(ctx, []orbit.Unit{unit},
				orbit.WithHealth(h),
				orbit.WithDrainTimeout(200*time.Millisecond),
				orbit.WithShutdownTimeout(2*time.Second),
			)
		}()
		defer func() {
			cancel()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
			}
		}()

		// 等 Run 进入 Running 状态。
		require.Eventually(t, func() bool {
			return h.State() == orbit.StateRunning
		}, 5*time.Second, 10*time.Millisecond)

		require.Equal(t, http.StatusOK, getStatus(t, base+"/healthz/liveness"))
		require.Equal(t, http.StatusOK, getStatus(t, base+"/healthz/readiness"))

		// 依赖失败 → readiness 503，liveness 仍 200。
		failed.Store(true)
		require.Equal(t, http.StatusServiceUnavailable, getStatus(t, base+"/healthz/readiness"))
		require.Equal(t, http.StatusOK, getStatus(t, base+"/healthz/liveness"))

		// 恢复依赖，然后取消 ctx 触发摘流 → draining 503。
		failed.Store(false)
		require.Equal(t, http.StatusOK, getStatus(t, base+"/healthz/readiness"))
		cancel()
		require.Eventually(t, func() bool {
			return h.State() == orbit.StateDraining
		}, 2*time.Second, 10*time.Millisecond)
		require.Equal(t, http.StatusServiceUnavailable, getStatus(t, base+"/healthz/readiness"))
		require.Equal(t, http.StatusOK, getStatus(t, base+"/healthz/liveness"))
		<-done
	})
}

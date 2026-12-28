package runtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"runtime"

	ignitidebug "github.com/deeplooplabs/igniti/contrib/builtin/debug"
	ignitihttp "github.com/deeplooplabs/igniti/contrib/builtin/http"
	ignitiweb "github.com/deeplooplabs/igniti/contrib/web"
	"github.com/torchwoodcloud/torchwood/internal/pkg/config"
	"github.com/torchwoodcloud/torchwood/pkg/buildinfo"
)

const defaultDebugAddr = "127.0.0.1:6060"

// DebugServer 是运维诊断 HTTP Unit（实现 igniti.Unit）。
type DebugServer struct {
	*ignitihttp.Unit
}

// NewDebugServer 装配运维诊断服务：pprof 端点与 /loglevel 复用 igniti builtin
// debug Handler（共享 logger 的 *slog.LevelVar，/loglevel 实时生效），并保留
// torchwood 既有的 /healthz 探活与 /version 完整字段（version/commit/date/go/os/arch）。
//
// 地址缺省 127.0.0.1:6060（仅本机回环）：pprof 暴露内存快照与源码路径，生产只
// 在容器内网命名空间可达（docker exec / SSH 转发诊断），不进 compose ports 映射。
func NewDebugServer(cfg *config.AppConfig, lv *slog.LevelVar, info buildinfo.BuildInfo) (*DebugServer, error) {
	addr := cfg.GetServer().GetDebug().GetAddr()
	if addr == "" {
		addr = defaultDebugAddr
	}
	dbg := ignitidebug.New(ignitidebug.WithLevelVar(lv))
	mux := http.NewServeMux()
	mux.Handle("/loglevel", dbg)
	mux.Handle("/debug/pprof/", dbg)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, _ *http.Request) {
		version, commit, date := info.Version, info.Commit, info.Date
		if version == "" {
			version = "dev"
		}
		if commit == "" {
			commit = "unknown"
		}
		if date == "" {
			date = "unknown"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"version": version,
			"commit":  commit,
			"date":    date,
			"go":      runtime.Version(),
			"os":      runtime.GOOS,
			"arch":    runtime.GOARCH,
		})
	})

	srv, err := ignitiweb.NewServer(mux)
	if err != nil {
		return nil, err
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, err
	}
	return &DebugServer{ignitihttp.New(srv, ln)}, nil
}

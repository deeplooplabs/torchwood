package runtime

import (
	"context"
	"net"
	"net/http"

	ignitihttp "github.com/deeplooplabs/igniti/contrib/builtin/http"
	ignitiweb "github.com/deeplooplabs/igniti/contrib/web"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/torchwoodcloud/torchwood/internal/pkg/config"
)

type MetricsServer struct {
	*ignitihttp.Unit
}

func NewMetricsServer(cfg *config.AppConfig) (*MetricsServer, error) {
	addr := cfg.GetServer().GetMetrics().GetAddr()
	if addr == "" {
		// 默认仅监听回环地址：metrics 端点无鉴权，暴露到所有接口会被内网
		// 任意主机抓取；生产可配置反向代理 + 网络策略后改为非回环地址。
		addr = "127.0.0.1:9040"
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	srv, err := ignitiweb.NewServer(mux)
	if err != nil {
		return nil, err
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, err
	}
	return &MetricsServer{ignitihttp.New(srv, ln)}, nil
}

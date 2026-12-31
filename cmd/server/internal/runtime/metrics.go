package runtime

import (
	"context"
	"net"
	"net/http"

	orbithttp "github.com/deeplooplabs/orbit/contrib/builtin/http"
	orbitweb "github.com/deeplooplabs/orbit/contrib/web"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/torchwoodcloud/torchwood/internal/pkg/config"
)

type MetricsServer struct {
	*orbithttp.Unit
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
	srv, err := orbitweb.NewServer(mux)
	if err != nil {
		return nil, err
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, err
	}
	return &MetricsServer{orbithttp.New(srv, ln)}, nil
}

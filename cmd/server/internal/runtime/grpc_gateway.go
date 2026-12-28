package runtime

import (
	"bufio"
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/deeplooplabs/grpcapi/gateway"
	"github.com/deeplooplabs/grpcapi/policy"
	"github.com/deeplooplabs/igniti"
	ignitihealth "github.com/deeplooplabs/igniti/contrib/builtin/health"
	ignitihttp "github.com/deeplooplabs/igniti/contrib/builtin/http"
	ignitiweb "github.com/deeplooplabs/igniti/contrib/web"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	clientv1 "github.com/torchwoodcloud/torchwood/genproto/client/v1"
	consolev1 "github.com/torchwoodcloud/torchwood/genproto/console/v1"
	serverv1 "github.com/torchwoodcloud/torchwood/genproto/server/v1"
	apirealtime "github.com/torchwoodcloud/torchwood/internal/api/realtime"
	"github.com/torchwoodcloud/torchwood/internal/api/serverhttp"
	"github.com/torchwoodcloud/torchwood/internal/pkg/config"
	"google.golang.org/grpc"
)

// GRPCGatewayServer 是基于 igniti builtin HTTP Unit 的 gRPC 网关服务。
type GRPCGatewayServer struct {
	*ignitihttp.Unit
}

// authIncomingHeaderMatcher / authOutgoingHeaderMatcher：入/出站 header
// 策略（gateway.HeaderPolicy，v0.3.0 形态；原 v0.2.1 的 IncomingMatcher/
// OutgoingMatcher 垫片已弃用），包级变量保留供矩阵测试与装配共用：
//   - 入站 authorization 恒拒绝（放行即双写 401），基础放行集
//     cookie/x-api-key/x-request-id/idempotency-key + 项目头 x-torchwood-project；
//   - 出站 set-cookie 与幂等重放标记 x-torchwood-replayed 直透为响应头，
//     其余 key 保持 Grpc-Metadata- 前缀默认行为。
var (
	authIncomingHeaderMatcher = incomingHeaderPolicy("x-torchwood-project")
	authOutgoingHeaderMatcher = outgoingHeaderPolicy("x-torchwood-replayed")
)

// incomingHeaderPolicy 在默认放行集之上追加项目头（与 v0.2.1
// IncomingMatcher 垫片行为等价）。
func incomingHeaderPolicy(extra string) func(string) (string, bool) {
	p := gateway.DefaultHeaderPolicy()
	p.Allow = append(p.Allow, extra)
	return gateway.IncomingPolicy(p)
}

// outgoingHeaderPolicy 在默认直透集之上追加项目头（与 v0.2.1
// OutgoingMatcher 垫片行为等价）。
func outgoingHeaderPolicy(extra string) func(string) (string, bool) {
	p := gateway.DefaultHeaderPolicy()
	p.Direct = append(p.Direct, extra)
	return gateway.OutgoingPolicy(p)
}

func NewGRPCGatewayServer(
	logger *slog.Logger,
	cfg *config.AppConfig,
	h *igniti.Health,
	fileHandler *serverhttp.FileHandler,
	oauthHandler *serverhttp.OAuthHandler,
	paymentsHandler *serverhttp.PaymentsHandler,
	functionTriggersHandler *serverhttp.FunctionTriggersHandler,
	realtimeHandler *apirealtime.Handler,
	policySet *policy.Set,
) (*GRPCGatewayServer, error) {
	if logger == nil {
		logger = slog.Default()
	}
	httpCfg := cfg.GetServer().GetHttp()
	timeout := parseDuration(httpCfg.GetTimeout(), 60*time.Second)
	ctx := context.Background()

	grpcAddr := cfg.GetServer().GetGrpc().GetAddr()

	mux := runtime.NewServeMux(
		runtime.WithErrorHandler(HTTPErrorHandler),
		runtime.WithIncomingHeaderMatcher(authIncomingHeaderMatcher),
		runtime.WithOutgoingHeaderMatcher(authOutgoingHeaderMatcher),
		runtime.WithMarshalerOption("*", gateway.NewMarshaler()),
		runtime.WithMarshalerOption("*/*", gateway.NewMarshaler()),
		runtime.WithMarshalerOption("application/json", gateway.NewMarshaler()),
	)

	// gateway.Dial = 端点归一（gateway.LocalEndpoint）+ insecure 凭证 + 惰性
	// grpc.NewClient；整条 gateway 共享一条连接。转发收包上限对齐服务端 8MiB。
	conn, err := gateway.Dial(ctx, grpcAddr, gateway.DialConfig{})
	if err != nil {
		return nil, err
	}

	register := []gateway.RegisterFunc{
		registerClient(clientv1.NewAccountServiceClient, clientv1.RegisterAccountServiceHandlerClient),
		registerClient(clientv1.NewDatabasesServiceClient, clientv1.RegisterDatabasesServiceHandlerClient),
		registerClient(clientv1.NewGroupsServiceClient, clientv1.RegisterGroupsServiceHandlerClient),
		registerClient(serverv1.NewHealthServiceClient, serverv1.RegisterHealthServiceHandlerClient),
		registerClient(serverv1.NewProjectsServiceClient, serverv1.RegisterProjectsServiceHandlerClient),
		registerClient(serverv1.NewStorageServiceClient, serverv1.RegisterStorageServiceHandlerClient),
		registerClient(serverv1.NewUsersServiceClient, serverv1.RegisterUsersServiceHandlerClient),
		// 对外 token 校验面（POST /v1/server/auth/tokens:verify，供桥接
		// 服务/Agent 经 HTTP 消费）。
		registerClient(serverv1.NewAuthServiceClient, serverv1.RegisterAuthServiceHandlerClient),
		registerClient(serverv1.NewAPIKeysServiceClient, serverv1.RegisterAPIKeysServiceHandlerClient),
		registerClient(serverv1.NewOAuthProvidersServiceClient, serverv1.RegisterOAuthProvidersServiceHandlerClient),
		registerClient(serverv1.NewGroupsServiceClient, serverv1.RegisterGroupsServiceHandlerClient),
		registerClient(serverv1.NewDatabasesServiceClient, serverv1.RegisterDatabasesServiceHandlerClient),
		registerClient(serverv1.NewFunctionsServiceClient, serverv1.RegisterFunctionsServiceHandlerClient),
		// Webhooks 一等公民（functions-v4.md §6，D5）：/v1/server/webhooks
		// CRUD + deliveries 浏览/重投（Console/CLI/Agent 经 gateway 消费）。
		registerClient(serverv1.NewWebhooksServiceClient, serverv1.RegisterWebhooksServiceHandlerClient),
		registerClient(serverv1.NewPaymentsServiceClient, serverv1.RegisterPaymentsServiceHandlerClient),
		registerClient(serverv1.NewBillingServiceClient, serverv1.RegisterBillingServiceHandlerClient),
		registerClient(clientv1.NewPaymentsServiceClient, clientv1.RegisterPaymentsServiceHandlerClient),
		registerClient(serverv1.NewAssetsServiceClient, serverv1.RegisterAssetsServiceHandlerClient),
		registerClient(serverv1.NewSubscriptionsServiceClient, serverv1.RegisterSubscriptionsServiceHandlerClient),
		registerClient(clientv1.NewAssetsServiceClient, clientv1.RegisterAssetsServiceHandlerClient),
		registerClient(clientv1.NewSubscriptionsServiceClient, clientv1.RegisterSubscriptionsServiceHandlerClient),
		registerClient(clientv1.NewFunctionsServiceClient, clientv1.RegisterFunctionsServiceHandlerClient),
		registerClient(consolev1.NewConsoleAuthServiceClient, consolev1.RegisterConsoleAuthServiceHandlerClient),
		registerClient(consolev1.NewAdminsServiceClient, consolev1.RegisterAdminsServiceHandlerClient),
		// 审计日志查询面（outbox 走 gRPC-only 未登记；Console 前端经
		// /v1/server/audit-logs 消费，必须挂 gateway）。
		registerClient(serverv1.NewAuditLogsServiceClient, serverv1.RegisterAuditLogsServiceHandlerClient),
		registerClient(clientv1.NewLeaderboardsServiceClient, clientv1.RegisterLeaderboardsServiceHandlerClient),
		registerClient(serverv1.NewLeaderboardsServiceClient, serverv1.RegisterLeaderboardsServiceHandlerClient),
		registerClient(consolev1.NewLeaderboardsServiceClient, consolev1.RegisterLeaderboardsServiceHandlerClient),
		// Analytics 摄入双面（PR2）：POST /v1/analytics/events（端侧会话）
		// 与 POST /v1/server/analytics/events（API Key/admin）。
		registerClient(clientv1.NewAnalyticsServiceClient, clientv1.RegisterAnalyticsServiceHandlerClient),
		registerClient(serverv1.NewAnalyticsServiceClient, serverv1.RegisterAnalyticsServiceHandlerClient),
		// Runbook 迁移状态面（阶段 A）：/v1/server/runbooks/{runbook}/steps
		//（CLI 经 gRPC InvokeJSON，gateway 供 Agent/OpenAPI 面）。
		registerClient(serverv1.NewRunbookServiceClient, serverv1.RegisterRunbookServiceHandlerClient),
		// RuntimeVars server 面（阶段 2 服务面）：/v1/server/runtime-var-sets
		// CRUD + vars + versions（Console/CLI/Agent 经 gateway 消费）。
		registerClient(serverv1.NewRuntimeVarsServiceClient, serverv1.RegisterRuntimeVarsServiceHandlerClient),
		// RuntimeVars client 面（阶段 3 匿名拉取端点）：GET /v1/runtime-vars/
		// {var_set_id}——客户端 SDK 轮询入口，必须挂 gateway。
		registerClient(clientv1.NewRuntimeVarsServiceClient, clientv1.RegisterRuntimeVarsServiceHandlerClient),
	}
	if err := gateway.Register(ctx, mux, conn, register...); err != nil {
		return nil, err
	}

	// Custom HTTP handlers for file upload/download and OAuth callbacks.
	fileHandler.Register(mux)
	oauthHandler.Register(mux)
	paymentsHandler.Register(mux)
	// /f/{project_id}/{trigger_token}（P1 触发器模块）：公开触发路由，
	// token 即鉴权，不经 gRPC 拦截器链。
	functionTriggersHandler.Register(mux)
	// /.well-known/torchwood（B10）：Agent 可发现性目录——纯 HTTP 面静态
	// 路由（无 gRPC 对应物、公开端点），payload 构造期直读单一事实源。
	wellKnown := serverhttp.NewWellKnownHandler(policySet)
	wellKnown.Register(mux)

	handler := http.Handler(mux)

	consoleHandler, err := NewConsoleHandler()
	if err != nil {
		return nil, err
	}

	// / 站点首页 landing 页（精确匹配，不影响其余路径的 404 语义）。
	landingHandler := NewLandingHandler()

	// 健康探针路径与 igniti 内建对齐并保留 torchwood 既有 /healthz/liveness、
	// /healthz/readiness 契约（readiness 聚合 igniti.Health 检查项并感知摘流状态）。
	liveness := ignitihealth.LivenessHandler(h)
	readiness, err := ignitihealth.ReadinessHandler(h)
	if err != nil {
		return nil, err
	}

	// /v1/realtime 是长连接 WebSocket：不套 TimeoutHandler（下放
	// 握手超时与 ping 滑窗自行管理）；其余路径统一 TimeoutHandler
	// 兜底慢 handler；探针路由不套 TimeoutHandler（内部自带检查预算）。
	var routed http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/healthz/liveness":
			liveness.ServeHTTP(w, r)
		case r.URL.Path == "/healthz/readiness":
			readiness.ServeHTTP(w, r)
		case r.URL.Path == "/":
			landingHandler.ServeHTTP(w, r)
		case r.URL.Path == "/v1/realtime":
			realtimeHandler.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/console/") || r.URL.Path == "/console":
			http.TimeoutHandler(consoleHandler, timeout, "timeout").ServeHTTP(w, r)
		default:
			http.TimeoutHandler(handler, timeout, "timeout").ServeHTTP(w, r)
		}
	})

	if cors := httpCfg.GetCors(); cors != nil {
		routed = CORSMiddleware(cors, logger)(routed)
	}

	// 最外层 Recovery（panic → 500 JSON Problem + 堆栈日志），内层 Debug 级
	// 访问日志（仅路径不含 query，避免 OAuth code 外泄；默认 info 级别下静默）。
	chained := ignitiweb.Chain(routed,
		gatewayAccessLog(logger),
		ignitiweb.Recover(logger),
	)

	// ReadTimeout / WriteTimeout 保持 0（保护 WS Hijack 与大文件上传下载），
	// ReadHeaderTimeout 10s（防 Slowloris）。
	srv, err := ignitiweb.NewServer(chained)
	if err != nil {
		return nil, err
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", httpCfg.GetAddr())
	if err != nil {
		return nil, err
	}
	return &GRPCGatewayServer{ignitihttp.New(srv, ln)}, nil
}

// gatewayAccessLog 输出 Debug 级请求访问日志（状态 >=500 时升 Error）；
// 跳过健康探针与 WebSocket 长连接（探针防刷屏，WS 不经额外 writer 包装）。
func gatewayAccessLog(logger *slog.Logger) ignitiweb.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/healthz/") || r.URL.Path == "/v1/realtime" {
				next.ServeHTTP(w, r)
				return
			}
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			lvl := slog.LevelDebug
			if rec.status >= 500 {
				lvl = slog.LevelError
			}
			logger.LogAttrs(r.Context(), lvl, "http request",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", rec.status),
				slog.Duration("duration", time.Since(start)),
			)
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wrote {
		r.status = code
		r.wrote = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if !r.wrote {
		r.wrote = true
	}
	return r.ResponseWriter.Write(p)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *statusRecorder) Flush() {
	_ = http.NewResponseController(r.ResponseWriter).Flush()
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(r.ResponseWriter).Hijack()
}

// registerClient 以闭包适配 genproto 生成的 New*Client + Register*HandlerClient
// 对为 gateway.RegisterFunc（与原 Register*HandlerFromEndpoint 注册同源，
// 仅建连方式由"每注册一连接"收敛为共享连接）。
func registerClient[T any](
	newClient func(grpc.ClientConnInterface) T,
	register func(context.Context, *runtime.ServeMux, T) error,
) gateway.RegisterFunc {
	return func(ctx context.Context, mux *runtime.ServeMux, conn grpc.ClientConnInterface) error {
		return register(ctx, mux, newClient(conn))
	}
}

//nolint:unused
func portFromAddr(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return "8088"
	}
	return port
}

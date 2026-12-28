// Package buildinfo 承载编译期注入的构建信息：三个包级变量是 ldflags -X
// 的唯一注入目标（应用 /v1/server/health/version 与 debug /version 端点共用）：
//
//	go build -ldflags "\
//	  -X github.com/torchwoodcloud/torchwood/pkg/buildinfo.Version=v1.0.0 \
//	  -X github.com/torchwoodcloud/torchwood/pkg/buildinfo.Commit=$(git rev-parse --short HEAD) \
//	  -X github.com/torchwoodcloud/torchwood/pkg/buildinfo.Date=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
package buildinfo

// 构建信息三件套：ldflags -X 注入目标。未注入时为零值，展示层以 Display /
// 运维端点兜底（version→dev，commit/date→unknown）。
var (
	// Version 是构建版本号（如 git tag）。
	Version string
	// Commit 是构建对应的提交（如 git short sha）。
	Commit string
	// Date 是构建时间（UTC，RFC3339 建议格式）。
	Date string
)

// BuildInfo 是版本三元组：Current() 产出，应用可直接持有、传递（如经依赖
// 注入收敛给接口层）。
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

// Current 返回当前编译期注入的版本信息快照。
func Current() BuildInfo {
	return BuildInfo{Version: Version, Commit: Commit, Date: Date}
}

// IsZero 报告是否完全没有注入版本信息。
func (b BuildInfo) IsZero() bool {
	return b.Version == "" && b.Commit == "" && b.Date == ""
}

// Display 返回人读版本串：Version 为空兜底 "dev"（go run / 测试形态）；
// Commit 非空时追加 "(commit …[, built …])" 修饰。
func (b BuildInfo) Display() string {
	version := b.Version
	if version == "" {
		version = "dev"
	}
	if b.Commit == "" {
		return version
	}
	line := version + " (commit " + b.Commit
	if b.Date != "" {
		line += ", built " + b.Date
	}
	return line + ")"
}

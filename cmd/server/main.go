package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"os"
	"syscall"
	"time"

	// 嵌入 IANA 时区库：leaderboard period_tz（如 Asia/Shanghai）的期边界
	// 派生依赖 time.LoadLocation；不依赖宿主 /usr/share/zoneinfo，镜像精简
	// 不致静默回落 UTC（domain Location() 的回落是 fail-open）。
	_ "time/tzdata"

	"github.com/deeplooplabs/igniti"
	"github.com/joho/godotenv"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"github.com/torchwoodcloud/torchwood/internal/pkg/bootkit"
	"github.com/torchwoodcloud/torchwood/internal/pkg/config"
	"github.com/torchwoodcloud/torchwood/pkg/buildinfo"
)

// 版本元数据：ldflags 由构建脚本注入本仓 pkg/buildinfo（Version/Commit/Date）。

func main() {
	_ = godotenv.Load()
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return
		}
		log.Fatalln(err)
	}
}

// run 解析命令行配置、构造日志器（共享 LevelVar 给 debug /loglevel）并进入生命周期。
func run(args []string) error {
	v, err := config.Load(config.NewFlagSet("server"), args)
	if err != nil {
		return err
	}
	lv := new(slog.LevelVar)
	info := buildinfo.Current()
	logger, err := bootkit.BuildLogger(v, lv, "Torchwood", info.Display())
	if err != nil {
		return err
	}
	return runWithConfig(context.Background(), v, logger, lv)
}

// runWithConfig 是生产 run 与 L2 装配测试（main_test.go）共用的运行函数：
// Wire 构造依赖 → 同步执行 PreStart 钩子（失败即拒绝启动）→ igniti.Run 托管
// 全部 Unit（优雅信号 SIGINT/SIGTERM 或 ctx 取消触发摘流/关停）。
// 测试与生产唯一的环境差异经配置注入（viper），组装代码不写测试分支。
func runWithConfig(ctx context.Context, v *viper.Viper, logger *slog.Logger, lv *slog.LevelVar) error {
	drainTimeout := config.CurrentDrainTimeout()
	logger.Info("runtime environment",
		"env", string(config.CurrentRuntimeEnv()),
		"drain_timeout", drainTimeout.String())

	asm, cleanup, err := wireApp(v, logger, lv)
	if err != nil {
		return err
	}
	// cleanup 关闭 DB/Redis 等底层连接池：必须在所有 Unit 停止后执行，不能
	// 早于服务关停（会掐断排水/关停期间在途请求的连接池）。defer 覆盖
	// PreStart 失败、igniti.Run 正常/异常退出的全部路径。
	defer cleanup()

	if err := bootkit.RunPreStart(ctx, asm.hooks); err != nil {
		return err
	}

	return igniti.Run(ctx, asm.units,
		igniti.WithLogger(logger),
		igniti.WithHealth(asm.health),
		igniti.WithSignals(os.Interrupt, syscall.SIGTERM),
		igniti.WithDrainTimeout(drainTimeout),
		igniti.WithShutdownTimeout(30*time.Second),
		igniti.WithCloseTimeout(15*time.Second),
	)
}

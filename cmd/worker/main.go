package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"os"
	"syscall"
	"time"

	// 嵌入 IANA 时区库：leaderboard 结算/retention 的期边界派生依赖
	// time.LoadLocation；不依赖宿主 /usr/share/zoneinfo（与 cmd/server 同因）。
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

func run(args []string) error {
	v, err := config.Load(config.NewFlagSet("worker"), args)
	if err != nil {
		return err
	}
	lv := new(slog.LevelVar)
	info := buildinfo.Current()
	logger, err := bootkit.BuildLogger(v, lv, "Torchwood Worker", info.Display())
	if err != nil {
		return err
	}
	return runWithConfig(context.Background(), v, logger)
}

// runWithConfig：Wire 装配 → PreStart 钩子 → igniti.Run 托管全部后台 Unit。
func runWithConfig(ctx context.Context, v *viper.Viper, logger *slog.Logger) error {
	asm, cleanup, err := wireApp(v, logger)
	if err != nil {
		return err
	}
	// cleanup 关闭 DB/Redis 等底层连接池：必须在所有 Unit 停止后执行
	//（不能先于服务关停掐断在途任务连接池）。
	defer cleanup()

	if err := bootkit.RunPreStart(ctx, asm.hooks); err != nil {
		return err
	}

	// Worker 无需 LB 摘流窗口（仅消费队列与定时任务），仅需有界关停。
	return igniti.Run(ctx, asm.units,
		igniti.WithLogger(logger),
		igniti.WithSignals(os.Interrupt, syscall.SIGTERM),
		igniti.WithDrainTimeout(0),
		igniti.WithShutdownTimeout(30*time.Second),
		igniti.WithCloseTimeout(15*time.Second),
	)
}

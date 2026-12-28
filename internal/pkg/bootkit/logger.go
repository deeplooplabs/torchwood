package bootkit

import (
	"log/slog"
	"os"

	ignitilog "github.com/deeplooplabs/igniti/contrib/builtin/log"
	ignitizap "github.com/deeplooplabs/igniti/contrib/log-zap"
	"github.com/spf13/viper"
	"github.com/torchwoodcloud/torchwood/internal/pkg/config"
)

// BuildLogger 构造基于 zap JSON 编码的 *slog.Logger（与 igniti contrib/log-zap
// 对齐），输出到 stdout，不使用采样。级别取 config.LogLevel(v)（logging.level
// YAML → --log-level → 环境变量 TORCHWOOD_LOGGING_LEVEL → 缺省 info），并写入
// 共享的 *slog.LevelVar：debug 运维面的 /loglevel 调整同一 LevelVar 即实时生效。
// serviceName / serviceVersion 非空时作为公共字段附加。
func BuildLogger(v *viper.Viper, lv *slog.LevelVar, serviceName, serviceVersion string) (*slog.Logger, error) {
	if lv == nil {
		lv = new(slog.LevelVar)
	}
	h, err := ignitizap.JSON(ignitilog.Config{
		Level:    config.LogLevel(v),
		LevelVar: lv,
		Writer:   os.Stdout,
	})
	if err != nil {
		return nil, err
	}
	logger := slog.New(ignitilog.NewAttrsHandler(h))
	if serviceName != "" {
		logger = logger.With("service.name", serviceName)
	}
	if serviceVersion != "" {
		logger = logger.With("service.version", serviceVersion)
	}
	// 统一标准库 slog 默认出口，避免第三方/存量 slog.Default() 调用绕开级别与后端。
	slog.SetDefault(logger)
	return logger, nil
}

//go:build wireinject
// +build wireinject

package main

import (
	"log/slog"

	"github.com/deeplooplabs/igniti"
	"github.com/google/wire"
	"github.com/spf13/viper"
	"github.com/torchwoodcloud/torchwood/internal/pkg/bootkit"
)

type serverAssembly struct {
	units  []igniti.Unit
	health *igniti.Health
	hooks  bootkit.PreStartHooks
}

func wireApp(v *viper.Viper, logger *slog.Logger, lv *slog.LevelVar) (*serverAssembly, func(), error) {
	panic(wire.Build(ProviderSet, wire.Struct(new(serverAssembly), "units", "health", "hooks")))
}

//go:build wireinject
// +build wireinject

package main

import (
	"log/slog"

	"github.com/deeplooplabs/orbit"
	"github.com/google/wire"
	"github.com/spf13/viper"
	"github.com/torchwoodcloud/torchwood/internal/pkg/bootkit"
)

type workerAssembly struct {
	units []orbit.Unit
	hooks bootkit.PreStartHooks
}

func wireApp(v *viper.Viper, logger *slog.Logger) (*workerAssembly, func(), error) {
	panic(wire.Build(ProviderSet, wire.Struct(new(workerAssembly), "units", "hooks")))
}

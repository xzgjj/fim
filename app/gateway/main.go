// Command fim-gateway is the FIM HTTP/WebSocket entry point.
package main

import (
	"encoding/json"
	"flag"
	"log/slog"
	"net/http"
	"os"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"

	gatewaycfg "fim/app/gateway/config"
	"fim/pkg/logging"
	"fim/pkg/middleware"
)

type healthData struct {
	Status  string `json:"status"`
	Service string `json:"service"`
}

func main() {
	configPath := flag.String("f", os.Getenv("FIM_CONFIG"), "gateway config yaml path")
	flag.Parse()
	if *configPath == "" {
		*configPath = "configs/gateway.yaml"
	}
	cfg, err := gatewaycfg.Load(*configPath)
	if err != nil {
		panic(err)
	}
	cfg.ApplyEnv(os.Getenv)
	// M0 minimal boot: JWT key is validated when the full M1 wiring is enabled.
	logger := logging.New(cfg.Log.Level, cfg.Log.Format)
	logx.Disable()
	goZeroConf := rest.RestConf{
		ServiceConf: service.ServiceConf{
			Name: cfg.Name,
			Log:  logx.LogConf{Mode: "console", Level: "error"},
		},
		Host:    cfg.Host,
		Port:    cfg.Port,
		Timeout: cfg.Timeout,
		Middlewares: rest.MiddlewaresConf{
			Trace: false, Log: false, Prometheus: false, MaxConns: false,
			Breaker: false, Shedding: false, Timeout: false, Recover: false,
			Metrics: false, MaxBytes: false, Gunzip: false,
		},
	}
	server := rest.MustNewServer(goZeroConf)
	defer server.Stop()

	health := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":    0,
			"message": "ok",
			"data":    healthData{Status: "ok", Service: cfg.Name},
			"traceId": middleware.TraceID(r.Context()),
		})
	})
	chain := middleware.Chain(health, middleware.RequestID, func(next http.Handler) http.Handler {
		return middleware.AccessLog(logger, next)
	}, func(next http.Handler) http.Handler {
		return middleware.Recovery(logger, next)
	})
	server.AddRoutes([]rest.Route{{Method: http.MethodGet, Path: "/healthz", Handler: chain.ServeHTTP}})
	logger.Info("gateway listening", slog.String("addr", cfg.Host), slog.Int("port", cfg.Port))
	server.Start()
}

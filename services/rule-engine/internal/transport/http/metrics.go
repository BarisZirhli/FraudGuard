package http

import (
	"fmt"
	"net/http"
	"runtime"
	"time"
)

var serviceStartTime = time.Now()

func metricsHandler(serviceName string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		uptime := time.Since(serviceStartTime).Seconds()

		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w,
			"# HELP fraudguard_service_up Whether the service is up (1 = up).\n"+
				"# TYPE fraudguard_service_up gauge\n"+
				"fraudguard_service_up{service=%q} 1\n"+
				"# HELP fraudguard_service_uptime_seconds Service uptime in seconds.\n"+
				"# TYPE fraudguard_service_uptime_seconds gauge\n"+
				"fraudguard_service_uptime_seconds{service=%q} %.3f\n"+
				"# HELP go_goroutines Number of goroutines that currently exist.\n"+
				"# TYPE go_goroutines gauge\n"+
				"go_goroutines %d\n"+
				"# HELP go_memstats_alloc_bytes Number of bytes allocated and still in use.\n"+
				"# TYPE go_memstats_alloc_bytes gauge\n"+
				"go_memstats_alloc_bytes %d\n",
			serviceName, serviceName, uptime, runtime.NumGoroutine(), mem.Alloc,
		)
	}
}

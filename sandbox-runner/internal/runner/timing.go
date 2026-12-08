package runner

import (
	"log/slog"
	"time"
)

// Timings contain only local stage durations and state labels. They never
// include source/tool content, filesystem paths, endpoints or credentials.
type bindingTiming struct {
	state                 string
	lock, config, builtin time.Duration
	stages                builtinTiming
}

type builtinTiming struct {
	localSetup time.Duration
	spawn      time.Duration
	waitReady  time.Duration
	node       *builtinNodeTiming
}

type builtinNodeTiming struct {
	InitializationMS      int64 `json:"initialization_ms"`
	ConfigMS              int64 `json:"config_ms"`
	DependenciesMS        int64 `json:"dependencies_ms"`
	RGCheckMS             int64 `json:"rg_check_ms"`
	FDCheckMS             int64 `json:"fd_check_ms"`
	ImportsMS             int64 `json:"imports_ms"`
	LedgerMS              int64 `json:"ledger_ms"`
	GuardMS               int64 `json:"guard_ms"`
	FileWorkerMS          int64 `json:"file_worker_ms"`
	FileWorkerConnectMS   int64 `json:"file_worker_connect_ms"`
	FileWorkerListToolsMS int64 `json:"file_worker_list_tools_ms"`
	HTTPReadyMS           int64 `json:"http_ready_ms"`
}

func (t bindingTiming) attrs() []slog.Attr {
	attrs := []slog.Attr{
		slog.String("binding", t.state),
		slog.Int64("runner_lock_wait_ms", t.lock.Milliseconds()),
		slog.Int64("binding_config_ms", t.config.Milliseconds()),
		slog.Int64("builtin_total_ms", t.builtin.Milliseconds()),
		slog.Int64("builtin_local_setup_ms", t.stages.localSetup.Milliseconds()),
		slog.Int64("builtin_process_spawn_ms", t.stages.spawn.Milliseconds()),
		slog.Int64("builtin_ready_wait_ms", t.stages.waitReady.Milliseconds()),
	}
	if n := t.stages.node; n != nil {
		attrs = append(attrs,
			slog.Int64("node_initialization_ms", n.InitializationMS), slog.Int64("node_config_ms", n.ConfigMS),
			slog.Int64("node_dependency_check_ms", n.DependenciesMS), slog.Int64("node_rg_check_ms", n.RGCheckMS), slog.Int64("node_fd_check_ms", n.FDCheckMS), slog.Int64("node_imports_ms", n.ImportsMS),
			slog.Int64("node_ledger_ms", n.LedgerMS), slog.Int64("node_state_guard_ms", n.GuardMS),
			slog.Int64("node_file_worker_ms", n.FileWorkerMS), slog.Int64("node_file_worker_connect_ms", n.FileWorkerConnectMS),
			slog.Int64("node_file_worker_list_tools_ms", n.FileWorkerListToolsMS), slog.Int64("node_http_ready_ms", n.HTTPReadyMS),
		)
	}
	return attrs
}

package service

// Harness compatibility is application configuration, not editable business data.
// codex_local is the native Codex login transport for Responses, not another wire API.
var harnessConfig = []struct {
	id        string
	available bool
	protocols []string
}{
	{"pi", true, []string{"chat_completions", "openai_responses", "anthropic_messages"}},
	{"codex", true, []string{"openai_responses", LocalCodexProtocol}},
	{"claude_code", false, []string{"anthropic_messages"}},
}

func HarnessProtocols(id string) []string {
	for _, h := range harnessConfig {
		if h.id == id && h.available {
			return append([]string(nil), h.protocols...)
		}
	}
	return []string{}
}

func HarnessSupportsModel(harness, protocol string) bool {
	for _, p := range HarnessProtocols(harness) {
		if p == protocol {
			return true
		}
	}
	return false
}

func DefaultEmployeeHarness(protocol string) string {
	if protocol == LocalCodexProtocol {
		return "codex"
	}
	return "pi"
}

func NormalizeEmployeeHarness(harness, protocol string) (string, error) {
	if harness == "" {
		harness = DefaultEmployeeHarness(protocol)
	}
	if !HarnessSupportsModel(harness, protocol) {
		return "", Fail("agent_harness_model_mismatch", 409, "模型协议与所选执行引擎不兼容")
	}
	return harness, nil
}

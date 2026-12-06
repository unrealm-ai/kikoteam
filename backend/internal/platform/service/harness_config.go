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

func DefaultModelHarness(protocol string) string {
	if protocol == LocalCodexProtocol {
		return "codex"
	}
	return "pi"
}

func NormalizeModelHarness(harness, protocol string) (string, error) {
	if harness == "" {
		harness = DefaultModelHarness(protocol)
	}
	if !HarnessSupportsModel(harness, protocol) {
		return "", Fail("model_harness_protocol_mismatch", 400, "模型协议与所选执行引擎不兼容")
	}
	return harness, nil
}

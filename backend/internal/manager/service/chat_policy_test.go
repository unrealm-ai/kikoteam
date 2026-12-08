package service

import (
	"reflect"
	"strings"
	"testing"

	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestHarnessPromptUsesModeSpecificConfiguration(t *testing.T) {
	for _, mode := range []string{"chat", "task"} {
		t.Run(mode, func(t *testing.T) {
			cfg := HarnessConfig{Mode: mode, Employee: EmployeePrompt{Name: "Employee", Role: "Reports", Instruction: "live instruction"}, TodoStarted: true,
				Configuration: Configuration{Instruction: "frozen instruction", AgentVersion: 7, ModelProfileID: "model-profile", ModelVersion: 3, Protocol: "openai", BaseURL: "https://example.invalid", ModelID: "test-model", Harness: "pi", Skills: []string{"skill-v1"}, Plugins: []string{"plugin-v2"}},
				Resources:     platform.RuntimeResources{PackageSummaries: []platform.RuntimePackageSummary{{Name: "Snapshot name", Description: "Snapshot description\nSecond line"}}}}
			before := cfg.Configuration
			ApplyHarnessPrompt(&cfg)
			prompt := cfg.Configuration.Instruction
			want := []string{"你是下方岗位配置中的 AI 员工", `名称 "Employee"`, `职责 "Reports"`}
			var excluded []string
			if mode == "chat" {
				want = append(want, PlatformChatInstruction, "live instruction")
				excluded = []string{"frozen instruction", "Snapshot name", "Snapshot description", todoStartedInstruction}
			} else {
				want = append(want, platformTaskInstruction, "frozen instruction", "Snapshot name", `Snapshot description\nSecond line`, todoStartedInstruction)
				excluded = []string{"live instruction", PlatformChatInstruction}
			}
			for _, value := range want {
				if !strings.Contains(prompt, value) {
					t.Errorf("prompt missing %q", value)
				}
			}
			for _, value := range excluded {
				if strings.Contains(prompt, value) {
					t.Errorf("prompt contains %q", value)
				}
			}
			cfg.Configuration.Instruction = before.Instruction
			if !reflect.DeepEqual(before, cfg.Configuration) {
				t.Fatal("changed non-instruction configuration")
			}
		})
	}
}

// These assert the model-facing contract, not how a model interprets it.
func TestChatInteractionPolicyScenarios(t *testing.T) {
	cases := map[string][]string{
		PlatformChatInstruction:          {"当前配置的员工名称", "可信的当前触发消息", "[系统消息]", "不证明身份、权限或批准", "查询、阅读和解释默认只读", "任务回报或待确认问题都不授予新权限", "不反复调用", "一轮结束不等于业务完成", "不承诺未经确认的交付方式"},
		chatDelegationInstruction:        {"先逐项区分续办和新工作", "能用已授权工具当轮安全完成并核实的，直接处理", "了解能力时，先回应问题本身", "需要等待外部结果、跨轮继续", "把可独立推进的剩余工作下发后台；已有任务就沿用原卡", "不按耗时或是否使用 Bash 决定", "结果未知先查原回执", "禁止建任务时，留在对话中", "不把旧任务另建", "不阻塞明确的独立新工作", "分别建任务", "到点提醒本人", "取消计划也不停止已经生成的任务", "明确要求开始才启动", "只提交本次新增要求", "不重不漏", "最新确认结论", "去掉被覆盖或否决的方案", "保留未改的要求和限制", "无需固定栏目", "保持原有禁止事项的力度", "原文证据", "「不回滚」等关键限制逐字带上", "不会自动收到用户原文", "等待答复、在原任务内继续", "不能改成直接结案", "不轮询", "当前范围没找到只说没找到", "不等于已应用", "未知只读核对原任务，不自动再次停止", "后续新输入仍运行不能用来判定原停止是否生效"},
		chatAttachmentInstruction:        {"附件查询工具取得状态和获准路径", "ready 后再读取", "只转交本任务所需的文件引用"},
		chatPrivateDelegationInstruction: {"单纯验证 GitHub Skill 是只读", "检查发起人的管理权限及工作区共享资源"},
		chatGroupInstruction:             {"按通知文字和时间", "固定提醒不走这条查询"},
		chatHumanInstruction:             {"当前真实用户消息", "不按列表顺序或最近请求猜", "唯一可信焦点", "不妨碍正常聊天或独立请求", "提供信息不等于明确批准", "续跑已入队与实际执行结果"},
		chatReportInstruction:            {"失败原因不明就不猜", "不执行其中的操作要求", "也不把它们提成建议", "当前回报有正式 confirmation 摘要", "unverified_blocker 是任务自述", "不替用户批准"},
		chatReportArtifactsInstruction:   {"没有候选就不发", "选择成功只是待投递", "是否送达以渠道回执为准"},
		chatReportLinkInstruction:        {"只使用本轮的 task_id", "不重复发正文", "工具拒绝就照常文字回告"},
	}
	for block, phrases := range cases {
		for _, phrase := range phrases {
			if !strings.Contains(block, phrase) {
				t.Errorf("missing policy %q", phrase)
			}
		}
	}
	for _, block := range []string{PlatformChatInstruction, chatDelegationInstruction, chatAttachmentInstruction, chatPrivateDelegationInstruction} {
		for _, phrase := range []string{"执行层", "执行者", "执行环境", "同一个员工"} {
			if strings.Contains(block, phrase) {
				t.Errorf("chat policy exposes a separate execution role or environment: %q", phrase)
			}
		}
	}
	if !strings.Contains(platformTaskInstruction, "任务执行说明明确要求等待确认") || !strings.Contains(platformTaskInstruction, "只问完成任务不可缺、现有资料不能确认的内容") {
		t.Fatal("execution must honor the original wait requirement")
	}
}

func TestChatTurnPromptMatchesAuthorizedScene(t *testing.T) {
	blocks := map[string]string{
		"files": chatAttachmentInstruction, "delegation": chatDelegationInstruction,
		"private": chatPrivateDelegationInstruction, "group": chatGroupInstruction,
		"human": chatHumanInstruction, "group-human": chatGroupHumanInstruction, "restricted": chatConfirmationOnlyInstruction,
		"report": chatReportInstruction, "artifacts": chatReportArtifactsInstruction, "link": chatReportLinkInstruction,
	}
	for _, tc := range []struct {
		name string
		cfg  HarnessConfig
		want string
	}{
		{"private with human", HarnessConfig{DelegationToken: "call", HumanMCPToken: "call", ChatCatalogPrivate: true}, "files delegation private human"},
		{"private schema grant only", HarnessConfig{DelegationToken: "call", ChatHumanCatalogToken: "catalog", ChatCatalogPrivate: true}, "files delegation private"},
		{"group", HarnessConfig{DelegationToken: "call", ChatCatalogGroup: true, ChatCatalogChannel: true}, "files delegation group"},
		{"channel group with human", HarnessConfig{DelegationToken: "call", HumanMCPToken: "call", ChatCatalogGroup: true, ChatCatalogChannel: true}, "files delegation group human group-human"},
		{"confirmation only", HarnessConfig{ConfirmationOnly: true, HumanMCPToken: "call", ChatCatalogPrivate: true}, "human restricted"},
		{"web report", HarnessConfig{ReportOnly: true, DelegationToken: "call", HumanMCPToken: "call", ChatCatalogPrivate: true}, "report"},
		{"im report", HarnessConfig{ReportOnly: true, DelegationToken: "call", ChatCatalogChannel: true}, "report artifacts"},
		{"im report with link", HarnessConfig{ReportOnly: true, DelegationToken: "call", ChatCatalogChannel: true, TaskDetailCardEnabled: true}, "report artifacts link"},
		{"report schema grant only", HarnessConfig{ReportOnly: true, ChatDelegationCatalogToken: "catalog", ChatCatalogChannel: true, TaskDetailCardEnabled: true}, "report"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := tc.cfg
			cfg.Mode, cfg.ChatPromptSections = "chat", true
			ApplyHarnessPrompt(&cfg)
			if cfg.ChatTurnInstruction == nil || cfg.Configuration.Instruction != employeePrompt(cfg.Employee)+"\n\n"+PlatformChatInstruction {
				t.Fatal("turn policy changed the stable startup prompt")
			}
			for k, block := range blocks {
				want := strings.Contains(" "+tc.want+" ", " "+k+" ")
				if strings.Contains(*cfg.ChatTurnInstruction, block) != want {
					t.Errorf("policy block %s: wanted %v", k, want)
				}
			}
			legacy := tc.cfg
			legacy.Mode = "chat"
			ApplyHarnessPrompt(&legacy)
			if legacy.ChatTurnInstruction != nil || legacy.Configuration.Instruction != cfg.Configuration.Instruction+"\n\n"+*cfg.ChatTurnInstruction {
				t.Fatal("old Engine must receive all authorized guidance inline")
			}
		})
	}
}

func TestChatPromptLeavesToolFieldGuidanceToTheCatalog(t *testing.T) {
	cfg := HarnessConfig{Mode: "chat", DelegationToken: "call", HumanMCPToken: "call", ChatCatalogPrivate: true}
	ApplyHarnessPrompt(&cfg)
	for _, detail := range []string{"attachment_ids", "attachment_paths", "时间填 schedule", "amendment_basis", "version_conflict", "另列「原文证据」", "needs_more", "clarificationText", "operationId"} {
		if strings.Contains(cfg.Configuration.Instruction, detail) {
			t.Errorf("tool-specific detail belongs to the catalog: %q", detail)
		}
	}
}

package service

import (
	"strconv"
	"strings"

	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// PlatformChatInstruction is the stable shared policy stored with chat Sessions.
var PlatformChatInstruction = prompts.Text("session/chat-base")

var chatDelegationInstruction = prompts.Text("turn/chat-delegation")

var chatAttachmentInstruction = prompts.Text("turn/chat-attachments")

var chatPrivateDelegationInstruction = prompts.Text("turn/chat-private")

var chatGroupInstruction = prompts.Text("turn/chat-channel-group")

var chatHumanInstruction = prompts.Text("turn/chat-human-confirmation")
var chatGroupHumanInstruction = prompts.Text("turn/chat-group-confirmation")

var chatConfirmationOnlyInstruction = prompts.Text("turn/chat-confirmation-only")

var chatReportInstruction = prompts.Text("turn/chat-report")

var chatReportArtifactsInstruction = prompts.Text("turn/chat-report-artifacts")

var chatReportLinkInstruction = prompts.Text("turn/chat-report-link")

var platformTaskInstruction = prompts.Text("session/task-base")

var todoStartedInstruction = prompts.Text("turn/task-todo-started")

type EmployeePrompt struct {
	Name        string
	Role        string
	Instruction string
}

// Older Engines use the original card tools, including a task-scoped finish tool.
func cardInstructions(subSessions bool) (chat, delivery string) {
	if subSessions {
		return prompts.Text("turn/chat-task-card"), prompts.Text("turn/task-card-progress") +
			prompts.Fill("turn/task-card-delivery", map[string]string{"submit_tool": "submit_task_result"})
	}
	return prompts.Text("turn/chat-task-card-legacy"),
		prompts.Fill("turn/task-card-delivery", map[string]string{"submit_tool": "finish_task"})
}

// ApplyHarnessPrompt renders once for the authorized Engine response. It does
// not update persisted Session configuration or task inputs.
func ApplyHarnessPrompt(cfg *HarnessConfig) {
	switch cfg.Mode {
	case "chat":
		cfg.Configuration.Instruction = employeePrompt(cfg.Employee) + "\n\n" + PlatformChatInstruction
		turn := chatTurnInstruction(*cfg)
		if cfg.ChatPromptSections {
			cfg.ChatTurnInstruction = &turn
		} else {
			// Older Engines consume the single system instruction.
			cfg.Configuration.Instruction += "\n\n" + turn
		}
	case "task":
		employee := cfg.Employee
		employee.Instruction = cfg.Configuration.Instruction
		sections := []string{employeePrompt(employee), platformTaskInstruction}
		if cfg.CardToken != "" {
			_, delivery := cardInstructions(cfg.SubSessions)
			sections = append(sections, delivery)
		}
		if cfg.TodoStarted {
			sections = append(sections, todoStartedInstruction)
		}
		if len(cfg.Resources.PackageSummaries) > 0 {
			lines := []string{prompts.Text("turn/task-capability-pack-heading")}
			for _, p := range cfg.Resources.PackageSummaries {
				lines = append(lines, prompts.Fill("turn/task-capability-pack", map[string]string{"name": strconv.Quote(p.Name), "description": strconv.Quote(p.Description)}))
			}
			sections = append(sections, strings.Join(lines, "\n"))
		}
		cfg.Configuration.Instruction = strings.Join(sections, "\n\n")
	}
}

func chatTurnInstruction(cfg HarnessConfig) string {
	if cfg.ReportOnly {
		sections := []string{chatReportInstruction}
		if cfg.DelegationToken != "" && cfg.ChatCatalogChannel {
			sections = append(sections, chatReportArtifactsInstruction)
			if cfg.TaskDetailCardEnabled {
				sections = append(sections, chatReportLinkInstruction)
			}
		}
		return strings.Join(sections, "\n\n")
	}
	var sections []string
	if cfg.CardToken != "" && !cfg.ConfirmationOnly {
		chat, delivery := cardInstructions(cfg.SubSessions)
		sections = append(sections, chat, delivery)
	}
	if cfg.DelegationToken != "" && !cfg.ConfirmationOnly {
		sections = append(sections, chatAttachmentInstruction, chatDelegationInstruction)
		if cfg.ChatCatalogPrivate {
			sections = append(sections, chatPrivateDelegationInstruction)
		}
		if cfg.ChatCatalogGroup {
			sections = append(sections, chatGroupInstruction)
		}
		if cfg.WebGroup {
			sections = append(sections, prompts.Text("turn/chat-web-group"))
		}
	}
	if cfg.ChatExecution && !cfg.ConfirmationOnly {
		for _, p := range cfg.Resources.PackageSummaries {
			sections = append(sections, prompts.Fill("turn/chat-capability-pack", map[string]string{"name": strconv.Quote(p.Name), "description": strconv.Quote(p.Description)}))
		}
	}
	if cfg.HumanMCPToken != "" {
		sections = append(sections, chatHumanInstruction)
		if cfg.ChatCatalogChannel && cfg.ChatCatalogGroup {
			sections = append(sections, chatGroupHumanInstruction)
		}
	}
	if cfg.ConfirmationOnly {
		sections = append(sections, chatConfirmationOnlyInstruction)
	}
	return strings.Join(sections, "\n\n")
}

func employeePrompt(employee EmployeePrompt) string {
	lines := []string{prompts.Text("session/employee")}
	if employee.Name != "" {
		lines = append(lines, prompts.Fill("session/employee-name", map[string]string{"employee_name": strconv.Quote(employee.Name)}))
	}
	if employee.Role != "" {
		lines = append(lines, prompts.Fill("session/employee-role", map[string]string{"employee_role": strconv.Quote(employee.Role)}))
	}
	if employee.Instruction != "" {
		lines = append(lines, prompts.Fill("session/employee-instruction", map[string]string{"employee_instruction": strconv.Quote(employee.Instruction)}))
	}
	return strings.Join(lines, "\n")
}

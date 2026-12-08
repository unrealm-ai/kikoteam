package service

import (
	"strconv"
	"strings"

	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// PlatformChatInstruction is the stable shared policy stored with chat Sessions.
var PlatformChatInstruction = strings.Join([]string{
	platformChatBaseInstruction,
	prompts.Text("session/chat-routing"),
	prompts.Text("session/chat-task-flow"),
}, "\n\n")

var platformChatBaseInstruction = prompts.Text("session/chat-base")

var platformTaskInstruction = prompts.Text("session/task-base")

var todoStartedInstruction = prompts.Text("turn/task-todo-started")

type EmployeePrompt struct {
	Name        string
	Role        string
	Instruction string
}

// ApplyHarnessPrompt renders once for the authorized Engine response. It does
// not update persisted Session configuration or task inputs.
func ApplyHarnessPrompt(cfg *HarnessConfig) {
	switch cfg.Mode {
	case "chat":
		instruction := PlatformChatInstruction
		if cfg.ConfirmationOnly {
			instruction = platformChatBaseInstruction + "\n\n" + prompts.Text("turn/chat-confirmation-only")
		}
		cfg.Configuration.Instruction = employeeSection("session/chat-identity-heading", cfg.Employee) + "\n\n" + instruction
		if scene := cfg.ChatScene.instruction(); !cfg.ConfirmationOnly && scene != "" {
			cfg.Configuration.Instruction += "\n\n" + scene
		}
		if cfg.ChatPromptSections {
			// Negotiate the dedicated system reminder section without
			// forwarding another copy of the stable chat policy.
			empty := ""
			cfg.ChatTurnInstruction = &empty
		}
	case "task":
		employee := cfg.Employee
		employee.Instruction = cfg.Configuration.Instruction
		sections := []string{employeeSection("session/employee", employee), platformTaskInstruction}
		if cfg.CardToken != "" {
			sections = append(sections, prompts.Text("turn/task-card-delivery"))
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

func employeeSection(heading string, employee EmployeePrompt) string {
	lines := []string{prompts.Text(heading)}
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

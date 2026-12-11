package service

import "github.com/unrealm-ai/kikoteam/contracts/prompts"

// PlatformChatInstruction is the stable shared policy stored with chat Sessions.
var PlatformChatInstruction = prompts.ChatPolicy(false)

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
			instruction = prompts.ChatPolicy(true)
		}
		cfg.Configuration.Instruction = employeeSection(false, cfg.Employee) + "\n\n" + instruction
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
		policy := prompts.TaskPolicy{Card: cfg.CardToken != "", Todo: cfg.TodoStarted}
		for _, p := range cfg.Resources.PackageSummaries {
			policy.Packages = append(policy.Packages, prompts.CapabilityPackage{Name: p.Name, Description: p.Description})
		}
		cfg.Configuration.Instruction = employeeSection(true, employee) + "\n\n" + prompts.Render("session/task-policy", policy)
	}
}

func employeeSection(task bool, employee EmployeePrompt) string {
	return prompts.EmployeeIdentity(prompts.Identity{
		Name: employee.Name, Role: employee.Role, Instruction: employee.Instruction, Task: task,
	})
}

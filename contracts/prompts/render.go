package prompts

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"text/template"
)

var (
	templates              sync.Map
	employeeInstructionTag = regexp.MustCompile(`(?i)</?employee_instruction\b`)
	templateFuncs          = template.FuncMap{
		"escapeInstructionTag": func(s string) string {
			return employeeInstructionTag.ReplaceAllStringFunc(s, func(match string) string {
				return "&lt;" + match[1:]
			})
		},
	}
)

// Render renders a named platform-authored conditional block. Runtime values
// are passed as data and are never re-parsed as template source.
func Render(name string, values any) string {
	return render(name, "", values)
}

func render(name, section string, values any) string {
	cached, ok := templates.Load(name)
	if !ok {
		t, err := template.New(name).Funcs(templateFuncs).Option("missingkey=error").Parse(templateBody(name + ".gotmpl"))
		if err != nil {
			panic(err)
		}
		cached, _ = templates.LoadOrStore(name, t)
	}
	t, ok := cached.(*template.Template)
	if !ok {
		panic(fmt.Sprintf("invalid cached prompt %s", name))
	}
	if section == "" {
		section = name
	}
	var text strings.Builder
	if err := t.ExecuteTemplate(&text, section, values); err != nil {
		panic(err)
	}
	return text.String()
}

type Identity struct {
	Name, Role, Instruction string
	Task                    bool
}

func EmployeeIdentity(profile Identity) string {
	return Render("session/employee-identity", profile)
}

func ChatPolicy(confirmationOnly bool) string {
	return Render("session/chat-policy", struct{ ConfirmationOnly bool }{confirmationOnly})
}

func ChatConfirmationOnly() string {
	return render("session/chat-policy", "confirmation", nil)
}

func ChatTaskFlow() string {
	return render("session/chat-policy", "task-flow", nil)
}

type ChatScene struct {
	Group bool
	Name  string
}

type CapabilityPackage struct{ Name, Description string }

type TaskCardHandoff struct {
	Payload        string
	HasAttachments bool
}

type BashCompletion struct{ ProcessID, Outcome, ExitCode string }

type ChatReminder struct {
	Clock, Instruction                     string
	RelayUnavailable, AssistantUnavailable bool
}

func ChatClock(current, zone string) string {
	return render("turn/chat-system-reminder", "clock", struct{ Current, Zone string }{current, zone})
}

type TaskPolicy struct {
	Card, Todo bool
	Packages   []CapabilityPackage
}

func TaskBase() string {
	return render("session/task-policy", "base", nil)
}

func TaskTodoStarted() string {
	return render("session/task-policy", "todo", nil)
}

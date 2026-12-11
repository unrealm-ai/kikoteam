// render-prompts lets the offline evaluation reuse the product prompt engine
// without teaching Node how to parse the platform templates.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

type request struct {
	Template string            `json:"template"`
	Values   map[string]string `json:"values"`
}

func main() {
	var input request
	decoder := json.NewDecoder(os.Stdin)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	switch input.Template {
	case "eval-checkout":
		out := map[string]string{
			"system": prompts.ChatPolicy(false), "reportCopy": prompts.ChatTaskFlow(),
			"employee": prompts.EmployeeIdentity(prompts.Identity{
				Name: input.Values["employee_name"], Role: input.Values["employee_role"],
			}),
			"reportFormat": prompts.Fill("input/report-body", map[string]string{"result_json": "{{result_json}}"}),
		}
		if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "input/report-body", "input/task-card-context":
		if _, err := fmt.Print(prompts.Fill(input.Template, input.Values)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "unsupported eval prompt block")
		os.Exit(1)
	}
}

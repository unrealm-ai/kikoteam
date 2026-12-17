package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFixedTaskProjection(t *testing.T) {
	for _, name := range []string{"task_card_confirmation_request", "generate_video", "file_materialize",
		"task_card_get", "task_card_submit_result", "task_card_update_progress", "save_artifact_to_task_card",
		"task_card_handoff", "task_card_list_eligible_employees", "task_card_confirmation_replace"} {
		t.Run(name, func(t *testing.T) {
			read := func(task bool) (Definition, map[string]any) {
				t.Helper()
				spec, err := Load(name, task)
				if err != nil {
					t.Fatal(err)
				}
				var shape map[string]any
				if err = json.Unmarshal(spec.InputSchema, &shape); err != nil {
					t.Fatal(err)
				}
				return spec, shape
			}
			chat, base := read(false)
			task, projected := read(true)
			if chat.Name != name || chat.Description != task.Description || bytes.Contains(task.InputSchema, []byte(`"task_id"`)) || bytes.Contains(chat.InputSchema, []byte(`"taskBinding"`)) {
				t.Fatal("runtime metadata leaked or task contract diverged")
			}
			props := base["properties"].(map[string]any)
			if props["task_id"] == nil {
				t.Fatal("chat contract lost task_id")
			}
			delete(props, "task_id")
			req := base["required"].([]any)
			base["required"] = slices.DeleteFunc(req, func(x any) bool { return x == "task_id" })
			if !reflect.DeepEqual(base, projected) {
				t.Fatal("task projection changed more than task_id")
			}
		})
	}
}

var (
	forbiddenSchemaKeys = []string{"$schema", "$defs", "$ref", "allOf", "if", "then", "else"}
	ecmaUnicodeEscape   = regexp.MustCompile(`\\u([0-9a-fA-F]{4})`)
)

func compileSchemaPattern(pattern string) (*regexp.Regexp, error) {
	converted := ecmaUnicodeEscape.ReplaceAllString(pattern, `\x{$1}`)
	return regexp.Compile(converted)
}

func lintToolContract(name string, raw []byte) []string {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return []string{fmt.Sprintf("invalid json: %v", err)}
	}
	var errs []string
	desc, _ := doc["description"].(string)
	if strings.TrimSpace(desc) == "" {
		errs = append(errs, "missing top-level description")
	} else if desc != strings.TrimSpace(desc) {
		errs = append(errs, "top-level description has leading/trailing whitespace")
	}
	schema, ok := doc["inputSchema"].(map[string]any)
	if !ok {
		return append(errs, "missing inputSchema object")
	}
	if schema["type"] != "object" {
		errs = append(errs, "inputSchema.type must be \"object\"")
	}
	if addl, ok := schema["additionalProperties"].(bool); !ok || addl {
		errs = append(errs, "inputSchema.additionalProperties must be false")
	}
	if _, dup := schema["description"]; dup {
		errs = append(errs, "inputSchema must not duplicate top-level description")
	}
	lintSchemaNode(schema, "inputSchema", false, &errs)

	if examples, exists := schema["examples"]; exists {
		list, ok := examples.([]any)
		if !ok || len(list) == 0 {
			errs = append(errs, "inputSchema.examples must be a non-empty array")
		} else {
			for i, item := range list {
				validateExampleValue(item, schema, fmt.Sprintf("examples[%d]", i), &errs)
			}
		}
	}
	return errs
}

func lintSchemaNode(node map[string]any, path string, inBranch bool, errs *[]string) {
	for k := range node {
		if slices.Contains(forbiddenSchemaKeys, k) || strings.HasPrefix(k, "x-") {
			*errs = append(*errs, fmt.Sprintf("%s uses disallowed schema keyword %q", path, k))
		}
	}
	if _, hasEnum := node["enum"]; hasEnum {
		if _, hasType := node["type"]; !hasType {
			*errs = append(*errs, fmt.Sprintf("%s declares enum without type", path))
		}
	}
	checkBounds(node, "minLength", "maxLength", path, errs)
	checkBounds(node, "minimum", "maximum", path, errs)
	checkBounds(node, "minItems", "maxItems", path, errs)
	checkBounds(node, "minProperties", "maxProperties", path, errs)

	if pattern, ok := node["pattern"].(string); ok {
		if _, err := compileSchemaPattern(pattern); err != nil {
			*errs = append(*errs, fmt.Sprintf("%s has invalid regex %q: %v", path, pattern, err))
		}
	}

	props, hasProps := node["properties"].(map[string]any)
	if req, ok := node["required"].([]any); ok && !inBranch {
		for _, r := range req {
			field, _ := r.(string)
			if !hasProps || props[field] == nil {
				*errs = append(*errs, fmt.Sprintf("%s.required references unknown property %q", path, field))
			}
		}
	}
	if hasProps {
		keys := make([]string, 0, len(props))
		for k := range props {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			child, ok := props[k].(map[string]any)
			if !ok {
				*errs = append(*errs, fmt.Sprintf("%s.properties.%s must be an object", path, k))
				continue
			}
			if !inBranch {
				d, _ := child["description"].(string)
				if strings.TrimSpace(d) == "" {
					*errs = append(*errs, fmt.Sprintf("%s.properties.%s missing description", path, k))
				}
			}
			lintSchemaNode(child, path+".properties."+k, inBranch, errs)
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		lintSchemaNode(items, path+".items", inBranch, errs)
	}
	if addl, ok := node["additionalProperties"].(map[string]any); ok {
		lintSchemaNode(addl, path+".additionalProperties", inBranch, errs)
	}
	for _, combinator := range []string{"oneOf", "anyOf"} {
		if list, ok := node[combinator].([]any); ok {
			for i, item := range list {
				if branch, ok := item.(map[string]any); ok {
					lintSchemaNode(branch, fmt.Sprintf("%s.%s[%d]", path, combinator, i), true, errs)
				}
			}
		}
	}
	if notBranch, ok := node["not"].(map[string]any); ok {
		lintSchemaNode(notBranch, path+".not", true, errs)
	}
}

func checkBounds(node map[string]any, lowKey, highKey, path string, errs *[]string) {
	low, okLow := node[lowKey].(float64)
	high, okHigh := node[highKey].(float64)
	if okLow && okHigh && low > high {
		*errs = append(*errs, fmt.Sprintf("%s has %s (%v) > %s (%v)", path, lowKey, low, highKey, high))
	}
}

func validateExampleValue(val any, schema map[string]any, path string, errs *[]string) {
	if expectedType, ok := schema["type"].(string); ok {
		switch expectedType {
		case "object":
			obj, ok := val.(map[string]any)
			if !ok {
				*errs = append(*errs, fmt.Sprintf("%s must be object", path))
				return
			}
			props, _ := schema["properties"].(map[string]any)
			if req, ok := schema["required"].([]any); ok {
				for _, r := range req {
					field, _ := r.(string)
					if _, present := obj[field]; !present {
						*errs = append(*errs, fmt.Sprintf("%s missing required field %q", path, field))
					}
				}
			}
			for k, v := range obj {
				prop, known := props[k].(map[string]any)
				if !known {
					if addl, ok := schema["additionalProperties"].(bool); ok && !addl {
						*errs = append(*errs, fmt.Sprintf("%s has unexpected property %q", path, k))
					}
					continue
				}
				validateExampleValue(v, prop, path+"."+k, errs)
			}
		case "string":
			s, ok := val.(string)
			if !ok {
				*errs = append(*errs, fmt.Sprintf("%s must be string", path))
				return
			}
			runes := float64(utf8.RuneCountInString(s))
			if minLen, ok := schema["minLength"].(float64); ok && runes < minLen {
				*errs = append(*errs, fmt.Sprintf("%s length %v < minLength %v", path, runes, minLen))
			}
			if maxLen, ok := schema["maxLength"].(float64); ok && runes > maxLen {
				*errs = append(*errs, fmt.Sprintf("%s length %v > maxLength %v", path, runes, maxLen))
			}
			if pattern, ok := schema["pattern"].(string); ok {
				if re, err := compileSchemaPattern(pattern); err == nil && !re.MatchString(s) {
					*errs = append(*errs, fmt.Sprintf("%s value %q does not match pattern %q", path, s, pattern))
				}
			}
		case "integer", "number":
			n, ok := val.(float64)
			if !ok {
				*errs = append(*errs, fmt.Sprintf("%s must be %s", path, expectedType))
				return
			}
			if expectedType == "integer" && math.Trunc(n) != n {
				*errs = append(*errs, fmt.Sprintf("%s must be integer, got %v", path, n))
			}
			if minVal, ok := schema["minimum"].(float64); ok && n < minVal {
				*errs = append(*errs, fmt.Sprintf("%s value %v < minimum %v", path, n, minVal))
			}
			if maxVal, ok := schema["maximum"].(float64); ok && n > maxVal {
				*errs = append(*errs, fmt.Sprintf("%s value %v > maximum %v", path, n, maxVal))
			}
		case "boolean":
			if _, ok := val.(bool); !ok {
				*errs = append(*errs, fmt.Sprintf("%s must be boolean", path))
				return
			}
		case "array":
			arr, ok := val.([]any)
			if !ok {
				*errs = append(*errs, fmt.Sprintf("%s must be array", path))
				return
			}
			if itemSchema, ok := schema["items"].(map[string]any); ok {
				for i, elem := range arr {
					validateExampleValue(elem, itemSchema, fmt.Sprintf("%s[%d]", path, i), errs)
				}
			}
		}
	}
	if enumVals, ok := schema["enum"].([]any); ok {
		matched := false
		for _, allowed := range enumVals {
			if reflect.DeepEqual(val, allowed) {
				matched = true
				break
			}
		}
		if !matched {
			*errs = append(*errs, fmt.Sprintf("%s value %v not in enum %v", path, val, enumVals))
		}
	}
}

func TestAllToolContractsLint(t *testing.T) {
	entries, err := fs.ReadDir(contracts, ".")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		count++
		name := strings.TrimSuffix(entry.Name(), ".json")
		t.Run(name, func(t *testing.T) {
			raw, err := contracts.ReadFile(entry.Name())
			if err != nil {
				t.Fatal(err)
			}
			if errs := lintToolContract(name, raw); len(errs) != 0 {
				t.Fatalf("contract lint failed:\n- %s", strings.Join(errs, "\n- "))
			}
			def, err := Load(name, false)
			if err != nil {
				t.Fatalf("Load(%s, false): %v", name, err)
			}
			wire := MustWireJSON(name, false)
			var wireDoc map[string]any
			if err := json.Unmarshal(wire, &wireDoc); err != nil {
				t.Fatal(err)
			}
			for _, leaked := range []string{"taskBinding", "employeeSelf", "source"} {
				if _, exists := wireDoc[leaked]; exists {
					t.Fatalf("non-model metadata %q leaked into wire definition", leaked)
				}
			}
			var schemaDoc map[string]any
			if err := json.Unmarshal(def.InputSchema, &schemaDoc); err != nil {
				t.Fatal(err)
			}
			for _, leaked := range []string{"taskBinding", "employeeSelf", "source"} {
				if _, exists := schemaDoc[leaked]; exists {
					t.Fatalf("non-model metadata %q leaked into inputSchema", leaked)
				}
			}
			var meta struct {
				TaskBinding  string       `json:"taskBinding"`
				EmployeeSelf employeeSelf `json:"employeeSelf"`
			}
			if err := json.Unmarshal(raw, &meta); err != nil {
				t.Fatal(err)
			}
			if meta.TaskBinding != "" {
				if _, err := Load(name, true); err != nil {
					t.Fatalf("Load(%s, true): %v", name, err)
				}
			}
			if meta.EmployeeSelf.Description != "" {
				if _, err := LoadEmployee(name, false); err != nil {
					t.Fatalf("LoadEmployee(%s, false): %v", name, err)
				}
				if _, err := LoadEmployee(name, true); err != nil {
					t.Fatalf("LoadEmployee(%s, true): %v", name, err)
				}
			}
		})
	}
	if count == 0 {
		t.Fatal("expected embedded tool contracts")
	}
}

func TestContractLintRejectsViolations(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "example violates regex pattern",
			raw: `{
				"description": "Demo",
				"inputSchema": {
					"type": "object",
					"additionalProperties": false,
					"required": ["id"],
					"properties": {
						"id": {"type": "string", "description": "UUID", "pattern": "^[0-9a-f]{8}$"}
					},
					"examples": [{"id": "proc-0001"}]
				}
			}`,
			want: "does not match pattern",
		},
		{
			name: "enum without type",
			raw: `{
				"description": "Demo",
				"inputSchema": {
					"type": "object",
					"additionalProperties": false,
					"properties": {
						"mode": {"enum": ["a", "b"], "description": "Mode"}
					}
				}
			}`,
			want: "declares enum without type",
		},
		{
			name: "missing property description",
			raw: `{
				"description": "Demo",
				"inputSchema": {
					"type": "object",
					"additionalProperties": false,
					"properties": {
						"query": {"type": "string"}
					}
				}
			}`,
			want: "missing description",
		},
		{
			name: "duplicate inputSchema description and disallowed keywords",
			raw: `{
				"description": "Demo",
				"inputSchema": {
					"$schema": "https://json-schema.org/draft/2020-12/schema",
					"description": "Demo",
					"type": "object",
					"additionalProperties": false,
					"properties": {
						"cmd": {"type": "string", "description": "Command", "x-max-utf8-bytes": 100}
					}
				}
			}`,
			want: "disallowed schema keyword",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := lintToolContract("fixture", []byte(tc.raw))
			joined := strings.Join(errs, "; ")
			if !strings.Contains(joined, tc.want) {
				t.Fatalf("got errors %q, want substring %q", joined, tc.want)
			}
		})
	}
}

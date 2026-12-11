// Package prompts embeds model-facing platform text. Values are data, never new
// templates or authority; callers retain serialization and admission checks.
package prompts

import (
	"embed"
	"fmt"
	"regexp"
	"strings"
)

//go:embed session/*.md turn/*.md input/*.md session/*.gotmpl turn/*.gotmpl input/*.gotmpl
var source embed.FS

var placeholder = regexp.MustCompile(`\{\{([a-z][a-z0-9_]*)\}\}`)

// Text returns a static block. See README.md for the assembly order.
func Text(name string) string {
	return Fill(name, nil)
}

// Fill expands named fields once, preserving the authored whitespace and all
// bytes in each value. Names and field keys are owned by the calling code.
func Fill(name string, values map[string]string) string {
	text := templateBody(name + ".md")
	return placeholder.ReplaceAllStringFunc(text, func(token string) string {
		key := token[2 : len(token)-2]
		value, ok := values[key]
		if !ok {
			panic(fmt.Sprintf("missing prompt value %q for %q", key, name))
		}
		return value
	})
}

func templateBody(name string) string {
	data, err := source.ReadFile(name)
	if err != nil {
		panic(err)
	}
	text := strings.TrimSuffix(string(data), "\n")
	if strings.HasPrefix(text, "<!-- ") {
		_, body, found := strings.Cut(text, " -->\n")
		if !found {
			panic("invalid prompt comment: " + name)
		}
		text = body
	}
	return text
}

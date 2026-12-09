// Package harness assembles platform context independently of the execution harness.
package harness

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/unrealm-ai/kikoteam/contracts/prompts"
	"go.yaml.in/yaml/v3"
)

const maxSkillMarkdown = 64 << 10 // Published SKILL.md asset limit.

var xmlEntities = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;", "'", "&apos;")

// LinkedSkillCatalogue reads only the selected published entries under the
// trusted session mount. os.ReadDir visits the technical names in order.
func LinkedSkillCatalogue(dir string) (string, error) {
	links, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	files := make([]string, 0, len(links))
	for _, entry := range links {
		if entry.Type()&os.ModeSymlink != 0 {
			files = append(files, filepath.Join(dir, entry.Name(), "SKILL.md"))
		}
	}
	return SkillCatalogue(files)
}

// SkillCatalogue renders the release-pinned Skill metadata, never its body.
func SkillCatalogue(files []string) (string, error) {
	return renderSkillCatalogue(files)
}

func renderSkillCatalogue(files []string) (string, error) {
	var entries []string
	for _, path := range files {
		metadata, err := readSkillMetadata(path)
		if err != nil {
			return "", err
		}
		if metadata.description == "" || metadata.explicitOnly {
			continue
		}
		location := fmt.Sprintf("\n    <location>%s</location>", xmlEntities.Replace(path))
		entries = append(entries, fmt.Sprintf("  <skill>\n    <name>%s</name>\n    <description>%s</description>%s\n  </skill>",
			xmlEntities.Replace(metadata.name), xmlEntities.Replace(metadata.description), location))
	}
	if len(entries) == 0 {
		return "", nil
	}
	access := prompts.Text("turn/skill-runner-read")
	pathGuide := "\n" + prompts.Text("turn/skill-absolute-path")
	catalogue := prompts.Fill("turn/skill-catalogue", map[string]string{"skill_entries_xml": strings.Join(entries, "\n"), "skill_path_guide": pathGuide})
	return prompts.Fill("turn/skill-usage", map[string]string{"skill_catalog": catalogue, "skill_access": access}), nil
}

type skillMetadata struct {
	name, description string
	explicitOnly      bool
}

func readSkillMetadata(path string) (skillMetadata, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return skillMetadata{}, nil
	}
	if err != nil {
		return skillMetadata{}, err
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // Read-only metadata; the read error is returned.
	source, err := io.ReadAll(io.LimitReader(f, maxSkillMarkdown+1))
	if err != nil {
		return skillMetadata{}, err
	}
	if len(source) > maxSkillMarkdown {
		return skillMetadata{}, nil
	}
	lines := bytes.Split(bytes.ReplaceAll(source, []byte("\r\n"), []byte("\n")), []byte("\n"))
	if len(lines) < 3 || !bytes.Equal(lines[0], []byte("---")) {
		return skillMetadata{}, nil
	}
	for i, line := range lines[1:] {
		if bytes.Equal(line, []byte("---")) {
			return decodeSkillMetadata(bytes.Join(lines[1:i+1], []byte("\n")), path), nil
		}
	}
	return skillMetadata{}, nil
}

func decodeSkillMetadata(frontmatter []byte, path string) skillMetadata {
	// Publication validates the same YAML form. Match Pi's type checks:
	// in particular the quoted string "true" is not a Boolean.
	var fields map[string]any
	if err := yaml.Unmarshal(frontmatter, &fields); err != nil {
		return skillMetadata{}
	}
	name, _ := fields["name"].(string)
	if name == "" {
		name = filepath.Base(filepath.Dir(path))
	}
	description, _ := fields["description"].(string)
	if strings.TrimSpace(description) == "" {
		return skillMetadata{}
	}
	explicitOnly, _ := fields["disable-model-invocation"].(bool)
	return skillMetadata{name, description, explicitOnly}
}

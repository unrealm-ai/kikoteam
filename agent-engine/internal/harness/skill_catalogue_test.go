package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLocalizedSkillCataloguePreservesNativePiEntries(t *testing.T) {
	root := t.TempDir()
	var files []string
	for index, fixture := range []struct{ name, description, extra string }{
		{"z-visible", `"XML & < > \" ' 中文"`, ""},
		{"hidden", "'not in catalogue'", "disable-model-invocation: true\n"},
		{"a-visible", "|-\n  line one\n  line two", "disable-model-invocation: 'true'\n"},
	} {
		dir := filepath.Join(root, fixture.name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "SKILL.md")
		source := "---\nname: " + fixture.name + "\ndescription: " + fixture.description + "\n" + fixture.extra + "---\nPRIVATE BODY\n"
		if err := os.WriteFile(file, []byte(source), 0600); err != nil {
			t.Fatalf("fixture %d: %v", index, err)
		}
		files = append(files, file)
	}
	for _, selection := range [][]string{files, files[1:2], nil} {
		actual, err := SkillCatalogue(selection)
		if err != nil {
			t.Fatal(err)
		}
		args := []string{"--input-type=module", "-e", `
import { loadSkills, formatSkillsForPrompt } from "@earendil-works/pi-coding-agent";
import { readPrompt } from "../contracts/prompts/read.mjs";
const { skills } = loadSkills({ cwd: process.cwd(), agentDir: process.cwd(), skillPaths: process.argv.slice(1), includeDefaults: false });
const body = formatSkillsForPrompt(skills, "indirect");
if (body) {
  const entries = body.match(/<available_skills>\n([\s\S]*?)\n<\/available_skills>/);
  if (!entries) throw Error("Pinned Pi no longer emits the expected Skill entries");
  const catalogue = readPrompt("turn/skill-catalogue", { skill_entries_xml: entries[1], skill_path_guide: "\n" + readPrompt("turn/skill-absolute-path") });
  process.stdout.write(readPrompt("turn/skill-usage", { skill_catalog: catalogue, skill_access: readPrompt("turn/skill-runner-read") }));
}
`, "--"}
		cmd := exec.CommandContext(t.Context(), "node", append(args, selection...)...)
		cmd.Dir = "../.."
		expected, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("native formatter: %v: %s", err, expected)
		}
		if actual != string(expected) {
			t.Fatalf("Localized Skill prompt differs from the pinned Pi entries.\nEngine: %q\nPi: %q", actual, expected)
		}
	}
}

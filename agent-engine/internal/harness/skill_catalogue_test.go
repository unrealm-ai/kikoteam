package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/unrealm-ai/kikoteam/contracts/prompts"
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
const { skills } = loadSkills({ cwd: process.cwd(), agentDir: process.cwd(), skillPaths: process.argv.slice(1), includeDefaults: false });
const body = formatSkillsForPrompt(skills, "indirect");
if (body) {
  const entries = body.match(/<available_skills>\n([\s\S]*?)\n<\/available_skills>/);
  if (!entries) throw Error("Pinned Pi no longer emits the expected Skill entries");
  process.stdout.write(entries[1]);
}
`, "--"}
		cmd := exec.CommandContext(t.Context(), "node", append(args, selection...)...)
		cmd.Dir = "../.."
		expected, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("native formatter: %v: %s", err, expected)
		}
		want := ""
		if len(expected) != 0 {
			catalogue := prompts.Fill("turn/skill-catalogue", map[string]string{"skill_entries_xml": string(expected), "skill_path_guide": "\n" + prompts.Text("turn/skill-absolute-path")})
			want = prompts.Fill("turn/skill-usage", map[string]string{"skill_catalog": catalogue, "skill_access": prompts.Text("turn/skill-runner-read")})
		}
		if actual != want {
			t.Fatalf("Localized Skill prompt differs from the pinned Pi entries.\nEngine: %q\nPi: %q", actual, want)
		}
	}
}

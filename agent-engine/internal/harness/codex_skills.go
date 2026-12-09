package harness

// CodexSkillDescription follows the same front matter and explicit-only rule
// as Pi but keeps the absolute path out of Codex's model-facing catalogue.
func CodexSkillDescription(path string) (string, error) {
	metadata, err := readSkillMetadata(path)
	if metadata.explicitOnly {
		return "", err
	}
	return metadata.description, err
}

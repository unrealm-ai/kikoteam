package service

import "strings"

const (
	FileProject      = "project_file"
	FileInput        = "input_attachment"
	FileArtifact     = "artifact"
	FileHandoff      = "handoff_file"
	FileCardMaterial = "card_material"
)

// FileRef is a model-facing locator, never an authorization grant.
type FileRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
	Path string `json:"path,omitempty"`
}

func (f FileRef) Valid() bool {
	switch f.Kind {
	case FileProject:
		return f.ID == "" && len(f.Path) <= 4096 && strings.TrimSpace(f.Path) == f.Path && validProjectPath(f.Path)
	case FileInput:
		_, _, ok := SplitInputAttachmentID(f.ID)
		return f.Path == "" && ok
	case FileArtifact, FileHandoff, FileCardMaterial:
		return f.Path == "" && ValidID(f.ID)
	}
	return false
}

func SplitInputFiles(files []FileRef) (ids, paths []string, err error) {
	seen := map[FileRef]bool{}
	if len(files) > 32 {
		return nil, nil, Fail("invalid_file_ref", 400, "最多选择 32 个文件")
	}
	for _, f := range files {
		if !f.Valid() || seen[f] {
			return nil, nil, Fail("invalid_file_ref", 400, "文件引用无效或重复")
		}
		seen[f] = true
		switch f.Kind {
		case FileInput:
			ids = append(ids, f.ID)
		case FileProject:
			paths = append(paths, f.Path)
		default:
			return nil, nil, Fail("invalid_file_ref", 400, "下发仅可携带用户附件或用户提供的项目文件")
		}
	}
	return ids, paths, nil
}

type MaterializedFile struct {
	File    FileRef `json:"file"`
	Status  string  `json:"status"`
	Name    string  `json:"name,omitempty"`
	Path    string  `json:"path,omitempty"`
	Version string  `json:"version,omitempty"`
	Advice  string  `json:"advice,omitempty"`
}

func InputFileProjection(s Service, c Conversation, ref FileRef, status InputAttachmentStatus) MaterializedFile {
	out := MaterializedFile{File: ref, Status: status.Status, Name: status.Name}
	if status.Status == "ready" {
		f, _, err := s.OpenProjectFile(c, status.Path)
		if err == nil {
			_ = f.Close() //nolint:errcheck // Only tests the scoped path; no writes.
			out.Path = status.Path
			return out
		}
		out.Status = "failed"
	}
	if out.Status == "downloading" {
		out.Advice = "附件仍在准备；不要立即反复查询。"
	}
	if out.Status == "failed" {
		out.Advice = "此附件未能准备好，无可用路径。不要自行替换；如仍需此文件，请用户重新发送。"
	}
	return out
}

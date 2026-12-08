package repository

import (
	"encoding/json"
	"errors"
	"path"
	"strings"

	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

type inputAttachmentRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// An inbound attachment is an opaque reference, not a project path. A typed
// projection prevents internal locators, credentials and staging paths from
// reaching Pi even if the stored record acquires additional fields.
func renderInputAttachments(text string, data []byte) (string, bool, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		return "", false, errors.New("invalid stored input attachments")
	}
	var refs []inputAttachmentRef
	var paths []string
	image := false
	for _, raw := range items {
		var item struct {
			inputAttachmentRef
			Path      string `json:"path"`
			MediaType string `json:"media_type"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			continue
		}
		switch {
		case item.ID != "":
			refs = append(refs, item.inputAttachmentRef)
			image = image || imageReference(item.Name, item.MediaType)
		case item.Path != "":
			paths = append(paths, item.Path)
			image = image || imageReference(item.Path, item.MediaType)
		}
	}
	if len(refs) > 0 {
		var labels []string
		for _, ref := range refs {
			label := "[附件"
			if ref.Name != "" {
				name, err := json.Marshal(ref.Name)
				if err != nil {
					return "", false, err
				}
				label += " 名称=" + string(name)
			}
			id := ref.ID
			if strings.ContainsAny(id, " \t\r\n[]\"") {
				encoded, err := json.Marshal(id)
				if err != nil {
					return "", false, err
				}
				id = string(encoded)
			}
			labels = append(labels, label+" attachment_id="+id+"]")
		}
		if text != "" {
			text += "\n\n"
		}
		text += strings.Join(labels, "\n")
	}
	if len(paths) > 0 {
		data, err := json.Marshal(paths)
		if err != nil {
			return "", false, err
		}
		text += prompts.Fill("input/project-file-references", map[string]string{"paths_json": string(data)})
	}
	return text, image, nil
}

func imageReference(name, mediaType string) bool {
	if strings.HasPrefix(strings.ToLower(mediaType), "image/") {
		return true
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".heic", ".heif", ".avif", ".tif", ".tiff", ".svg":
		return true
	}
	return false
}

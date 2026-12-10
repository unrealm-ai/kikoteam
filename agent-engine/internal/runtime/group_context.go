package runtime

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

// A visible group Conversation remains one KIKO Session. Its _raw_ native
// history (tool results, generated paths, plugin output) is not group history.
// Only the same authenticated actor and admitted scope may share a journal.
type groupNativeLane struct {
	isolated   bool
	persistent bool
	key        string
}

func groupLane(w repository.Work, cfg integration.HarnessConfig, input repository.Input) groupNativeLane {
	if w.Mode != "chat" || !(w.ChatGroup || cfg.ChatCatalogGroup) {
		return groupNativeLane{}
	}
	lane := groupNativeLane{isolated: true}
	if cfg.ConfirmationOnly || cfg.ReportOnly || cfg.ChatAdmissionKey == "" ||
		input.ProcessCompletion || input.CorrectionOnly || input.ConfirmationRequestID != nil || input.HumanRequestID != nil {
		return lane
	}
	actor := ""
	switch {
	case input.PrincipalType == "web" && input.ChannelPrincipalID == nil && uuidPattern.MatchString(input.SubmittedBy):
		actor = "web:" + input.SubmittedBy
	case input.PrincipalType == "channel" && input.ChannelPrincipalID != nil && uuidPattern.MatchString(*input.ChannelPrincipalID):
		actor = "channel:" + *input.ChannelPrincipalID
	default:
		return lane
	}

	// A package's grant is frozen at admission, but a revoked account, Skill,
	// or unavailable tool may no longer be usable at run time. Bind the lane
	// to the actual resolved resource set as well, without any bearer/key.
	resources := make([]string, 0, len(cfg.Resources.Skills)+len(cfg.Resources.Plugins))
	for _, s := range cfg.Resources.Skills {
		resources = append(resources, "skill:"+s.SkillID+":"+s.VersionID)
	}
	for _, p := range cfg.Resources.Plugins {
		prefix := "mcp:" + p.PluginID + ":" + p.VersionID + ":" + p.AccountID + ":" + strconv.FormatInt(p.AccountVersion, 10)
		for _, tool := range p.Tools {
			resources = append(resources, prefix+":"+tool.Name+":"+tool.SchemaDigest)
		}
	}
	sort.Strings(resources)
	key, err := json.Marshal(struct {
		Actor, Admission string
		Resources        []string
	}{actor, cfg.ChatAdmissionKey, resources})
	if err != nil {
		return lane
	}
	return groupNativeLane{isolated: true, persistent: true, key: digest(key)}
}

func (lane groupNativeLane) directory(base string) (string, error) {
	parent := filepath.Join(base, "group-contexts")
	if err := ensurePrivateDir(parent); err != nil {
		return "", err
	}
	dir := filepath.Join(parent, lane.key)
	return dir, ensurePrivateDir(dir)
}

func groupTurnDirectory(runtimeDir, turnID string) (string, error) {
	if !uuidPattern.MatchString(turnID) {
		return "", errors.New("invalid isolated group Turn")
	}
	parent := filepath.Join(runtimeDir, "group-turns")
	if err := ensurePrivateDir(parent); err != nil {
		return "", err
	}
	dir := filepath.Join(parent, turnID)
	return dir, ensurePrivateDir(dir)
}

// Read only the native identity in exactly this private shard; never fall back
// to another actor's record (including the legacy conversation-wide record).
func groupNativeRecord(directory, protocol string) (string, error) {
	file := filepath.Join(directory, "session.json")
	const maxRecord = 8192
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > maxRecord {
		return "", errors.New("unsafe isolated group native record")
	}
	reader, err := os.Open(file)
	if err != nil {
		return "", err
	}
	var record struct {
		PiID     string `json:"id"`
		CodexID  string `json:"native_thread_id"`
		Protocol string `json:"protocol"`
	}
	err = errors.Join(json.NewDecoder(io.LimitReader(reader, maxRecord)).Decode(&record), reader.Close())
	if err != nil {
		return "", errors.New("invalid isolated group native record")
	}
	if protocol == "" && uuidPattern.MatchString(record.PiID) && record.CodexID == "" && record.Protocol == "" {
		return record.PiID, nil
	}
	if protocol != "" && uuidPattern.MatchString(record.CodexID) && record.PiID == "" && protocol == record.Protocol {
		return record.CodexID, nil
	}
	return "", errors.New("wrong native identity for isolated group record")
}

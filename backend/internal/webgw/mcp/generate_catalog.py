"""Build the workspace tool contracts from the same OpenAPI inputs as the Web UI."""
import argparse
import json
import re
from functools import lru_cache
from pathlib import Path
from urllib.parse import unquote

import yaml

ROOT = Path(__file__).resolve().parents[3] / "contracts/openapi.yaml"
OUTPUT = Path(__file__).with_name("catalog.json")
# Every entry is an intentional delegation of a business operation. New APIs
# never become callable by adding a path or an operation to OpenAPI alone.
OPERATIONS = set("""
getWorkspace updateWorkspace listMembers updateMember removeMember listInvitations createInvitation revokeInvitation retryInvitationDelivery
listModelProfiles getModelProfile createModelProfile updateModelProfile testModelProfile setDefaultModelProfile revokeModelProfileKey
listAgents getAgent createAgent updateAgent getAgentMaintainers setAgentMaintainers getAgentUsage updateAgentUsage getAgentSetupStatus listEmployeeDebugTasks createEmployeeDebugTask
listWorkspaceAgentTemplates getWorkspaceAgentTemplate listWorkspaceAgentTemplateVersions getWorkspaceAgentTemplateVersion
createWorkspaceAgentTemplate updateWorkspaceAgentTemplate publishWorkspaceAgentTemplate deleteWorkspaceAgentTemplate
listOfficialAgentTemplates getOfficialAgentTemplate listOfficialAgentTemplateVersions getOfficialAgentTemplateVersion createAgentFromTemplate createAgentTemplateFromAgent
listSkills getSkill listSkillVersions readSkillVersionFile importSkill getSkillImport createSkill publishSkillVersion updateSkill archiveSkill
listOfficialSkills getOfficialSkill listOfficialSkillVersions copySkill listSkillAgents assignSkill
listPlugins getPlugin listPluginVersions createPlugin updatePlugin archivePlugin listOfficialPlugins getOfficialPlugin listOfficialPluginVersions
copyPlugin listPluginAgents assignPlugin listSharedPluginAccounts getSharedPluginAccount putSharedPluginAccount revokeSharedPluginAccount
getPluginAccount putPluginAccount revokePluginAccount getPluginConnectionSource selectPluginConnectionSource
listCapabilityPackages getCapabilityPackages createCapabilityPackages updateCapabilityPackages listCapabilityPackageTemplates
getCapabilityPackageTemplates createCapabilityPackageTemplates updateCapabilityPackageTemplates copyCapabilityPackageTemplate upgradeEmployeeCapability
listConversations getConversation getSession listSessionInputs getSessionInput getSessionTurn listSessionTurns listTasks getTask listTaskReports decideTaskCard
getTaskArtifactContent getSessionArtifactContent listConversationFiles downloadConversationFile reserveWebAttachment getWebAttachment
listManagedChatSchedules updateManagedChatSchedule listTriggers createTrigger getTrigger saveTrigger listTriggerCredentials createTriggerCredential revokeTriggerCredential
listTriggerEvents listTriggerNotifications listTriggerNotificationTargets getAgentTriggerRules replaceAgentTriggerRules testAgentTriggerRules
getEmployeeFeishuChannel putEmployeeFeishuChannel testEmployeeFeishuChannelCredentials
getEmployeeDingTalkChannel putEmployeeDingTalkChannel testEmployeeDingTalkChannelCredentials
getEmployeeWecomChannel putEmployeeWecomChannel testEmployeeWecomChannelCredentials
searchPeopleSelectors resolvePeopleSelectors listDepartmentSelectors listPeopleSelectorSources listGroupSelections resolveGroupSelections getHumanRecipients updateHumanRecipients getHandoffScope updateHandoffScope getEmployeeFeishuDirectoryStatus getEmployeeDingTalkDirectoryStatus
""".split())


@lru_cache(maxsize=None)
def load(path):
    return yaml.safe_load(path.read_text())


def follow(ref, source):
    filename, _, pointer = ref.partition("#")
    target = (source.parent / filename).resolve() if filename else source
    value = load(target)
    for segment in pointer.lstrip("/").split("/") if pointer else []:
        value = value[unquote(segment).replace("~1", "/").replace("~0", "~")]
    return value, target


def resolved(value, source):
    if isinstance(value, list):
        return [resolved(item, source) for item in value]
    if not isinstance(value, dict):
        return value
    if "$ref" in value:
        return resolved(*follow(value["$ref"], source)) | resolved({k: v for k, v in value.items() if k != "$ref"}, source)
    return {k: resolved(v, source) for k, v in value.items()}


def operation(path, method, op, params, source):
    ident = op["operationId"]
    if "{workspace_id}" not in path and not (method == "get" and path.startswith("/api/v1/official-")):
        raise ValueError("unexpected non-workspace operation: " + ident)
    properties, required, locations = {}, [], {}
    for item in params + op.get("parameters", []):
        p = resolved(item, source)
        key = p["name"]
        if key in ("workspace_id", "X-CSRF-Protection"):
            continue
        if p["in"] == "header" and key != "Idempotency-Key":
            raise ValueError(key)
        name = "idempotency_key" if key == "Idempotency-Key" else key
        properties[name] = p["schema"].copy()
        if "description" in p:
            properties[name]["description"] = p["description"]
        locations[name] = p["in"]
        if p.get("required"):
            required.append(name)
    if "requestBody" in op:
        request = resolved(op["requestBody"], source)
        properties["body"] = request["content"]["application/json"]["schema"]
        if request.get("required"):
            required.append("body")
    if ident in ("getTaskArtifactContent", "getSessionArtifactContent", "downloadConversationFile"):
        properties["offset_bytes"] = {"type": "integer", "minimum": 0, "maximum": 9007199254740991, "description": "Read up to 1 MiB starting at this byte offset."}
    schema = {"type": "object", "additionalProperties": False, "properties": properties}
    if required:
        schema["required"] = required
    name = re.sub(r"(?<=[a-z0-9])(?=[A-Z])", "_", ident).lower()
    description = op.get("summary") or op.get("description") or name.replace("_", " ").capitalize()
    return dict(name=name, method=method.upper(), path=path, description=description, locations=locations, schema=schema)


def build():
    entries, found = [], set()
    for path, node in load(ROOT)["paths"].items():
        source = ROOT
        if "$ref" in node:
            node, source = follow(node["$ref"], ROOT)
        for method, op in node.items():
            if not isinstance(op, dict) or op.get("operationId") not in OPERATIONS:
                continue
            entries.append(operation(path, method, op, node.get("parameters", []), source))
            found.add(op["operationId"])
    if OPERATIONS != found:
        raise ValueError(sorted(OPERATIONS - found))
    return json.dumps(sorted(entries, key=lambda e: e["name"]), ensure_ascii=False, separators=(",", ":")).replace("},{\"name\":", "},\n{\"name\":") + "\n"


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    data = build()
    if args.check:
        if OUTPUT.read_text() != data:
            raise SystemExit("Regenerate the workspace MCP catalog")
    else:
        OUTPUT.write_text(data)

<!-- 固定目录格式，保留开头两个换行；skill_entries_xml 仅包含已授权的可自动调用 Skill 元数据。 -->


The following skills provide specialized instructions for specific tasks.
Load a skill's file when the task matches its description.
Resolve relative paths against the skill's directory (parent of SKILL.md). Use absolute paths in tool calls.

<available_skills>
{{skill_entries_xml}}
</available_skills>

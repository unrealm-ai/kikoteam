// Project Engine-owned text into Pi's system prompt, not its native history.
import { readFileSync } from "node:fs";

export default function registerContext(pi) {
  const path = process.env.KIKO_SKILL_CATALOGUE_FILE;
  const catalogue = path ? readFileSync(path, "utf8") : "";
  if (catalogue) pi.on("before_agent_start", ({ systemPromptOptions }) => {
    if (systemPromptOptions) systemPromptOptions.sections.platform_skills = catalogue;
  });

  if (process.env.KIKO_CONTEXT_HIDE_CWD !== "1") return;
  pi.on("context_with_system", ({ messages }) => {
    let changed = false;
    const projected = messages.map((message) => {
      if (message.role !== "system" || !Object.hasOwn(message.sections ?? {}, "cwd")) return message;
      const sections = { ...message.sections };
      delete sections.cwd;
      changed = true;
      return { ...message, sections };
    });
    if (changed) return { messages: projected };
  });
}

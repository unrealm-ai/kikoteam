// Only loaded by KIKO chat. Filter projections, not Pi's native session state.
export default function registerChatContext(pi) {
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

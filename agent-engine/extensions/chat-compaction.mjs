import asyncCompaction from "pi-async-compaction";

// Platform chat loads only the upstream lifecycle hooks. Pi RPC interprets
// extension slash commands before model prompts; keep upstream's manual
// /async-compact-now out of ordinary user input.
export default function chatCompaction(pi) {
  asyncCompaction({
    on: pi.on.bind(pi),
    registerCommand() {},
  });
}

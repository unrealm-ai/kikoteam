package repository

// Read the blocker from the current recipient's last turn on this card edition.
// It is independent of engine kind and does not set a Session safety lock. A
// legitimate new input can retry the same card without changing its owner.
func taskHandoffBlock(session, card, edition string) string {
	return ` LEFT JOIN LATERAL (
 SELECT CASE last.error->>'code'
 WHEN 'task_card_mcp_unavailable' THEN 'handoff_task_cards_unavailable'
 WHEN 'configuration_unusable' THEN 'handoff_runtime_unavailable'
 ELSE 'handoff_execution_failed' END AS reason
 FROM (
   SELECT t.status,t.error FROM manager_turns t
   JOIN manager_task_card_inputs i ON i.input_id=t.input_id
   WHERE t.session_id=` + session + `.id AND i.task_id=` + card + `.id AND i.edition=` + edition + `.edition
   ORDER BY t.turn_no DESC LIMIT 1
 ) last
 WHERE ` + session + `.card_handoff_execution AND ` + session + `.lifecycle='active' AND ` + session + `.active_turn_id IS NULL
 AND ` + session + `.stop_revision=` + session + `.applied_stop_revision
 AND ` + session + `.background_process_count=0
 AND ` + edition + `.state IN ('working','awaiting_files') AND last.status='failed'
 AND NOT EXISTS(SELECT FROM manager_inputs q WHERE q.session_id=` + session + `.id AND q.status='queued' AND q.trigger_agent_loop)
 ) hb ON true `
}

package service

import "encoding/json"

// XiaohongshuProposal is safe to present in a decision card. The review text
// is built by the server; the normal task confirmation flow displays it.
type XiaohongshuProposal struct {
	ID     string `json:"proposal_id"`
	Review string `json:"proposed_action"`
	Status string `json:"status"`
}

type XiaohongshuDispatch struct {
	XiaohongshuProposal
	BindingID string
	Action    string
	Payload   json.RawMessage
}

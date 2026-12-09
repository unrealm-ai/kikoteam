package service

func validCardBoundaryProfile(profile string) bool {
	return profile == "chat" || profile == "task" || profile == "correction-chat" || profile == "correction-task"
}

// This credential is separate from the Engine's settle/probe credential and
// from the read/answer confirmation MCP. Profiles cannot exchange grants.
func SignCardBoundaryMCP(secret, profile, input string, identity DelegationIdentity) (string, error) {
	if len(secret) < 32 || !ValidID(input) || !validCardBoundaryProfile(profile) {
		return "", Fail("unauthenticated", 401, "任务卡流程执行身份无效")
	}
	return SignHumanRuntime("card-boundary-mcp:"+profile+":"+secret, input, identity)
}

func VerifyCardBoundaryMCP(secret, profile, input, token string) (DelegationIdentity, error) {
	if len(secret) < 32 || !validCardBoundaryProfile(profile) {
		return DelegationIdentity{}, Fail("unauthenticated", 401, "任务卡流程执行身份无效")
	}
	return VerifyHumanRuntime("card-boundary-mcp:"+profile+":"+secret, input, token)
}

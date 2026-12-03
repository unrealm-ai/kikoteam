package service

import (
	"strings"
	"testing"
)

func TestCapabilityCredentialCannotAuthorizeOtherCredentialPurposes(t *testing.T) {
	secret := strings.Repeat("s", 40)
	identity := DelegationIdentity{SessionID: NewID(), EngineID: NewID(), AssignmentID: NewID(), Generation: 1}
	token, err := SignCapability(secret, identity)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := VerifyCapability(secret, token)
	if err != nil || verified != identity {
		t.Fatal("scoped policy credential rejected", err)
	}
	if _, err = VerifyDelegation(secret, token); err == nil {
		t.Fatal("task policy credential became chat delegation authority")
	}
	input := NewID()
	chat, err := SignChatCapability(secret, input, identity)
	if err != nil {
		t.Fatal(err)
	}
	got, bound, err := VerifySessionCapability(secret, chat)
	if err != nil || got != identity || bound != input {
		t.Fatal("chat capability lost its input binding", err)
	}
	if _, _, err := VerifySessionCapability(secret, strings.Replace(chat, input, NewID(), 1)); err == nil {
		t.Fatal("substituted chat input accepted")
	}
	if _, err := VerifyCapability(secret, chat); err == nil {
		t.Fatal("chat credential accepted as a task credential")
	}
	delegation, err := SignDelegation(secret, identity)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{secret, delegation, token + "modified"} {
		if _, err = VerifyCapability(secret, invalid); err == nil {
			t.Fatal("wrong-purpose or modified credential accepted")
		}
	}
}

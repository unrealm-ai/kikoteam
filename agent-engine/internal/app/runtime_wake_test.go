package app

import "testing"

func TestResidentWakeCoalescesAndUnknownSessionRequestsDiscovery(t *testing.T) {
	live := residentSession{wake: make(chan struct{}, 1), done: make(chan struct{})}
	resident := map[string]residentSession{"assignment-a": live}
	bySession := map[string]string{"a": "assignment-a"}
	for range 3 {
		if notifyResident("a", resident, bySession) {
			t.Fatal("resident should not need another assignment read")
		}
	}
	if len(live.wake) != 1 {
		t.Fatal("resident wakes should coalesce")
	}
	if !notifyResident("b", resident, bySession) {
		t.Fatal("unknown Session should trigger assignment discovery")
	}
	close(live.done)
	if !notifyResident("a", resident, bySession) {
		t.Fatal("closed resident should trigger assignment discovery")
	}
}

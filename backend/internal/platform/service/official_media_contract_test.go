package service

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestMovedMediaContractsPreservePublishedVersions(t *testing.T) {
	catalog, err := BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	// IDs from the last unchanged image/WeChat contracts. A migration that
	// only changes the source path must not require employees to rebind.
	want := map[string]string{
		"image-generation": "e71c9d37-376e-8cbe-b76a-97d63e803191",
		WechatDraftKey:     "513d53e9-e632-8a4d-acb8-5d55c027838e",
	}
	for _, p := range catalog.Plugins {
		if version, ok := want[p.Key]; ok {
			if actual := p.Ref().VersionID; actual != version {
				t.Errorf("%s version changed: got %s, want %s", p.Key, actual, version)
			}
			delete(want, p.Key)
		}
		if p.Key == WechatDraftKey {
			live, err := WechatDraftTools()
			if err != nil {
				t.Fatal(err)
			}
			catalogJSON, err := json.Marshal(p.PublicTools)
			if err != nil {
				t.Fatal(err)
			}
			liveJSON, err := json.Marshal(live)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(catalogJSON, liveJSON) {
				t.Error("WeChat account probing and official catalog advertise different contracts")
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing catalog plugins: %v", want)
	}
}

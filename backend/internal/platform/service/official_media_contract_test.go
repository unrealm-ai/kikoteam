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
	// Pinned deterministic version IDs for official media contracts.
	// image-generation updated after adding model-facing field descriptions to
	// generate_image.json and edit_image.json.
	want := map[string]string{
		"image-generation": "cbf1b12e-a9ac-890f-958f-33814478226c",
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

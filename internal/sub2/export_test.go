package sub2

import (
	"encoding/json"
	"testing"
)

func TestBuildAccountPayload(t *testing.T) {
	p := BuildAccountPayload(ExportInput{
		SessionKey:  "sk-ant-sid02-test",
		Email:       "a@example.com",
		OrgUUID:     "org-1",
		AccountUUID: "acc-1",
	})
	if p.Platform != "anthropic" || p.Type != "oauth" {
		t.Fatalf("platform/type mismatch: %#v", p)
	}
	if p.Credentials["session_key"] != "sk-ant-sid02-test" {
		t.Fatalf("credentials: %#v", p.Credentials)
	}
}

func TestBuildAccountPayloadFromTokenInfo(t *testing.T) {
	p := BuildAccountPayload(ExportInput{
		SessionKey: "sk-ant-sid02-test",
		TokenInfo: map[string]any{
			"access_token":  "sk-ant-oat01-test",
			"refresh_token": "sk-ant-ort01-test",
			"email_address": "b@example.com",
			"org_uuid":      "org-x",
		},
	})
	if p.Name != "b@example.com" {
		t.Fatalf("name=%s", p.Name)
	}
	if p.Credentials["access_token"] != "sk-ant-oat01-test" {
		t.Fatalf("creds=%#v", p.Credentials)
	}
}

func TestBuildBatchFile(t *testing.T) {
	p := BuildAccountPayload(ExportInput{SessionKey: "sk-ant-sid02-x", Email: "c@d.com"})
	batch := BuildBatchFile(p)
	raw, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"exported_at", "proxies", "accounts"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("missing key %s", k)
		}
	}
}

package main

import (
	"encoding/json"
	"fmt"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	"testing"
)

func TestBindRequestScope(t *testing.T) {
	const code = "1234567890ABCDEF12345678"
	for _, tc := range []struct {
		n, app, tenant, sender, kind, typ, chat, msg string
		ok                                           bool
	}{
		{"owner private", "cli_app", "tenant", "ou_owner", "user", "p2p", "oc_prv", "/bind " + code, true},
		{"group", "cli_app", "tenant", "ou_owner", "user", "group", "oc_grp", "/bind " + code, false},
		{"other user", "cli_app", "tenant", "ou_other", "user", "p2p", "oc_prv", "/bind " + code, false},
		{"other app", "cli_other", "tenant", "ou_owner", "user", "p2p", "oc_prv", "/bind " + code, false},
		{"bot sender", "cli_app", "tenant", "ou_owner", "app", "p2p", "oc_prv", "/bind " + code, false},
		{"missing tenant", "cli_app", "", "ou_owner", "user", "p2p", "oc_prv", "/bind " + code, false},
		{"wrong code", "cli_app", "tenant", "ou_owner", "user", "p2p", "oc_prv", "/bind wrong", false},
		{"non-command", "cli_app", "tenant", "ou_owner", "user", "p2p", "oc_prv", "hello", false},
	} {
		t.Run(tc.n, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]string{"text": tc.msg})
			payload := fmt.Sprintf(`{"schema":"2.0","header":{"app_id":%q,"event_id":"synth","tenant_key":%q},"event":{"sender":{"sender_type":%q,"sender_id":{"open_id":%q}},"message":{"chat_type":%q,"message_type":"text","chat_id":%q,"content":%q}}}`, tc.app, tc.tenant, tc.kind, tc.sender, tc.typ, tc.chat, string(raw))
			var e larkim.P2MessageReceiveV1
			if err := json.Unmarshal([]byte(payload), &e); err != nil {
				t.Fatal(err)
			}
			got, ok := bindRequest(&e, "cli_app", "ou_owner", code)
			if tc.ok != ok || ok && (got.Chat != tc.chat || got.Tenant != tc.tenant || got.User != tc.sender) {
				t.Fatal(got, ok)
			}
		})
	}
}
func TestQRVerificationHost(t *testing.T) {
	for _, s := range []string{"https://accounts.feishu.cn/x?a=1", "https://open.feishu.cn/x?a=1"} {
		if !qrURL(s) {
			t.Fatal("official host rejected")
		}
	}
	for _, s := range []string{"http://open.feishu.cn/?a=1", "https://evil.example/?a=1", "https://open.feishu.cn@evil.example/?a=1", "https://open.feishu.cn:444/?a=1", "https://open.feishu.cn/"} {
		if qrURL(s) {
			t.Fatal("unexpected verification link accepted")
		}
	}
}

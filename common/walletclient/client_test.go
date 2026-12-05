package walletclient

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveIdentityUsesPanWalletContract(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"wallet_user_id":"w-1","public_id":"ABC123","balance":0,"available":0,"status":"active","is_new":true}`))
	}))
	defer server.Close()

	client := New(server.URL, "pw_live_test")
	identity, err := client.ResolveIdentity("telegram", "123456789", "budi", "Budi")
	if err != nil {
		t.Fatalf("resolve gagal: %v", err)
	}
	if gotPath != "/v1/identity/resolve" {
		t.Fatalf("path salah: %s", gotPath)
	}
	if gotBody["provider"] != "telegram" || gotBody["external_id"] != "123456789" {
		t.Fatalf("body salah: %+v", gotBody)
	}
	if identity.WalletUserID != "w-1" || identity.PublicID != "ABC123" || !identity.IsNew {
		t.Fatalf("identitas salah: %+v", identity)
	}
}

func TestGetWalletSendsProductToken(t *testing.T) {
	var auth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"public_id":"ABC123","balance":1000,"held":0,"available":1000,"status":"active"}`))
	}))
	defer server.Close()

	client := New(server.URL, "pw_live_test")
	balance, err := client.GetWallet("w-1")
	if err != nil {
		t.Fatalf("get wallet gagal: %v", err)
	}
	if auth != "Bearer pw_live_test" {
		t.Fatalf("token tidak terkirim: %q", auth)
	}
	if balance.Available != 1000 {
		t.Fatalf("saldo salah: %+v", balance)
	}
}

package app_test

import (
	"encoding/json"
	"strings"
	"testing"

	"aip/internal/app"
	"aip/internal/profile"
	"aip/internal/settings"
)

func TestBackupRoundTripWithoutSecrets(t *testing.T) {
	svc, _ := newSvc(t)
	svc.AddProfile("fake", "work", profile.AddOptions{Note: "team", Tags: []string{"review"}, MaxParallel: 3, DefaultModel: "m1"})
	svc.UpdateProfile("fake", "default", profile.UpdateOptions{Tags: &[]string{"personal"}})
	secret := map[string]any{"command": "npx", "env": map[string]any{"API_KEY": "sk-secret"}}
	if err := settings.Save(settings.Settings{DefaultTimeoutSec: 900, MCPPresets: map[string]map[string]any{"docs": secret},
		Notify: settings.Notify{Toast: true, Webhook: "https://hooks.example.test/T0/secret"}}); err != nil {
		t.Fatal(err)
	}

	b, err := svc.ExportBackup()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(b)
	for _, leak := range []string{"sk-secret", "hooks.example.test", `"home"`} {
		if strings.Contains(string(data), leak) {
			t.Fatalf("backup leaks %q: %s", leak, data)
		}
	}
	if len(b.Redacted) != 2 || len(b.Profiles) != 2 {
		t.Fatalf("redacted %v profiles %+v", b.Redacted, b.Profiles)
	}

	// Change things, then restore.
	svc.UpdateProfile("fake", "work", profile.UpdateOptions{Tags: &[]string{"other"}})
	svc.RemoveProfile("fake", "work", true)
	settings.Save(settings.Settings{MCPPresets: map[string]map[string]any{"docs": secret}, Notify: settings.Notify{Webhook: "https://hooks.example.test/T0/secret"}})

	res, err := svc.RestoreBackup(b, app.RestoreOptions{})
	if err != nil || len(res.Skipped) != 1 || len(res.Updated) != 1 {
		t.Fatalf("restore without create: %+v %v", res, err)
	}
	res, err = svc.RestoreBackup(b, app.RestoreOptions{Create: true, Settings: true})
	if err != nil || len(res.Created) != 1 || !res.Settings || len(res.Errors) != 0 {
		t.Fatalf("restore: %+v %v", res, err)
	}
	views, _ := svc.Profiles("fake")
	for _, v := range views {
		if v.Name == "work" && (v.Note != "team" || strings.Join(v.Tags, ",") != "review" || v.MaxParallel != 3 || v.DefaultModel != "m1") {
			t.Fatalf("restored work %+v", v)
		}
		if v.Name == "default" && strings.Join(v.Tags, ",") != "personal" {
			t.Fatalf("restored default %+v", v)
		}
	}
	st, _ := settings.Load()
	if st.DefaultTimeoutSec != 900 || st.Notify.Webhook == "" || st.MCPPresets["docs"]["env"] == nil {
		t.Fatalf("settings after restore %+v (secrets on this machine must be kept)", st)
	}
	if _, err := svc.RestoreBackup(app.Backup{Format: "x"}, app.RestoreOptions{}); err == nil {
		t.Fatal("foreign file accepted")
	}
}

package app_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"aip/internal/platform"
	"aip/internal/profile"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func listTree(t *testing.T, dir string) []string {
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		out = append(out, p)
		return nil
	})
	return out
}

func TestDiscoverAndImport(t *testing.T) {
	svc, f := newSvc(t)
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	// Give the fake adapter a discover spec.
	adPath := filepath.Join(f.Root, "adapters", "fake.json")
	var ad map[string]any
	data, _ := os.ReadFile(adPath)
	json.Unmarshal(data, &ad)
	ad["discover"] = map[string]any{"globs": []string{"~/.fake-*"}, "markers": []string{"auth.json", "config.toml"}}
	data, _ = json.Marshal(ad)
	write(t, adPath, string(data))

	write(t, filepath.Join(home, ".fake-work", "auth.json"), "{}")
	write(t, filepath.Join(home, ".fake-work", "account.json"), `{"user":{"email":"w@x.com"}}`)
	os.MkdirAll(filepath.Join(home, ".fake-empty"), 0o755)
	envHome := filepath.Join(home, "env-home")
	os.MkdirAll(envHome, 0o755)
	t.Setenv("FAKE_HOME", envHome)
	os.MkdirAll(filepath.Join(home, "scripted"), 0o755)
	write(t, filepath.Join(home, "Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1"),
		"$env:FAKE_HOME = \"$env:USERPROFILE\\scripted\"\r\nset FAKE_HOME=%USERPROFILE%\\missing\r\nFAKE_HOME=relative\\dir\r\n")
	stash := filepath.Join(home, "stash")
	write(t, filepath.Join(stash, "a", "b", "config.toml"), "")
	write(t, filepath.Join(stash, "a", "b", "c", "config.toml"), "") // too deep
	os.MkdirAll(filepath.Join(platform.ProfilesRoot(), "fake", "leftover"), 0o755)
	if _, err := svc.AddProfile("fake", "reg", profile.AddOptions{}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(f.DefaultHome, "auth.json"), "{}")

	found, err := svc.DiscoverProfiles([]string{stash, f.DefaultHome})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]profile.Found{}
	for _, x := range found {
		if x.Tool == "fake" {
			got[x.Name] = x
		}
	}
	want := map[string]string{
		"work":     filepath.Join(home, ".fake-work"),
		"env-home": envHome,
		"scripted": filepath.Join(home, "scripted"),
		"b":        filepath.Join(stash, "a", "b"),
		"leftover": filepath.Join(platform.ProfilesRoot(), "fake", "leftover"),
	}
	if len(got) != len(want) {
		t.Fatalf("found %+v", got)
	}
	for name, dir := range want {
		if got[name].Home != dir {
			t.Fatalf("%s: got %+v, want home %s", name, got[name], dir)
		}
	}
	if got["work"].Account.Account != "w@x.com" || !slices.Contains(got["work"].Markers, "auth.json") {
		t.Fatalf("work = %+v", got["work"])
	}

	before := listTree(t, want["work"])
	p, checks, err := svc.ImportProfile("fake", "work", want["work"], profile.AddOptions{Tags: []string{"imp"}})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Imported || !slices.Equal(before, listTree(t, want["work"])) {
		t.Fatalf("import changed the folder or flag missing: %+v", p)
	}
	if len(checks) == 0 {
		t.Fatal("expected doctor findings (config, links) for an untouched home")
	}
	if _, _, err := svc.ImportProfile("fake", "other", want["work"], profile.AddOptions{}); err == nil {
		t.Fatal("same home imported twice")
	}
	if _, _, err := svc.ImportProfile("fake", "dflt", f.DefaultHome, profile.AddOptions{}); err == nil {
		t.Fatal("default home imported")
	}
	if _, _, err := svc.ImportProfile("fake", "nope", filepath.Join(home, "missing"), profile.AddOptions{}); err == nil {
		t.Fatal("missing folder imported")
	}
	found, _ = svc.DiscoverProfiles(nil)
	for _, x := range found {
		if x.Home == want["work"] {
			t.Fatal("imported home still reported")
		}
	}
	if _, err := svc.RemoveProfile("fake", "work", true); err == nil {
		t.Fatal("purge of an imported home outside the profile root allowed")
	}
	if _, err := os.Stat(filepath.Join(want["work"], "auth.json")); err != nil {
		t.Fatal(err)
	}
}

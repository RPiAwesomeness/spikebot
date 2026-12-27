package commands

import (
	"os"
	"path/filepath"
	"testing"
)

func isolatedData(t *testing.T) *serverData {
	t.Helper()
	return dataAt(t.TempDir())
}

func dataAt(path string) *serverData {
	d := newServerData("test")
	d.Settings.filePath = path
	d.Players.filePath = path
	d.Playing.filePath = path
	return d
}

func TestPersistentDefaults(t *testing.T) {
	for _, state := range []string{"missing", "null", "corrupt"} {
		t.Run(state, func(t *testing.T) {
			d := isolatedData(t)
			if state != "missing" {
				for _, name := range []string{settingsFileName, playerDataFileName, playingListFileName} {
					contents := "null"
					if state == "corrupt" {
						contents = "{"
					}
					if err := os.WriteFile(filepath.Join(d.Settings.filePath, name+".json"), []byte(contents), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			settings, e1 := d.GetSettings()
			players, e2 := d.GetPlayers()
			count, e3 := d.GetPlayingCount()
			if state == "corrupt" {
				if e1 == nil || e2 == nil || e3 == nil {
					t.Fatalf("expected corrupt JSON errors: %v %v %v", e1, e2, e3)
				}
				return
			}
			if e1 != nil || e2 != nil || e3 != nil || settings.RequireSignatures || players == nil || len(players) != 0 || count != 0 {
				t.Fatalf("unexpected defaults: %+v %v %d; %v %v %v", settings, players, count, e1, e2, e3)
			}
		})
	}
}

func TestPersistentReloadCopiesAndOrphan(t *testing.T) {
	d := isolatedData(t)
	if err := d.SetSignatureRequirement(true); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveGuest("a", "Alice", 5, true); err != nil {
		t.Fatal(err)
	}
	if err := d.AddPlayingUsers("a"); err != nil {
		t.Fatal(err)
	}
	r := dataAt(d.Settings.filePath)
	settings, err := r.GetSettings()
	if err != nil || !settings.RequireSignatures {
		t.Fatalf("settings: %+v %v", settings, err)
	}
	settings.RequireSignatures = false
	players, err := r.GetPlayers()
	if err != nil {
		t.Fatal(err)
	}
	players["a"] = Player{Name: "changed"}
	delete(players, "a")
	playing, err := r.GetPlaying()
	if err != nil || len(playing) != 1 || playing[0].Name != "Alice" {
		t.Fatalf("playing: %v %v", playing, err)
	}
	playing[0].Name = "changed"
	p, ok, err := r.GetPlayer("a")
	if err != nil || !ok || p.Name != "Alice" {
		t.Fatalf("player: %+v %v %v", p, ok, err)
	}
	settings, err = r.GetSettings()
	if err != nil || !settings.RequireSignatures {
		t.Fatalf("settings copy: %+v %v", settings, err)
	}
	if err := r.AddPlayingUsers("orphan"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.GetPlaying(); err == nil {
		t.Fatal("expected orphan error")
	}
}

func TestPersistentPartialWrites(t *testing.T) {
	d := isolatedData(t)
	if err := d.SaveGuest("a", "Alice", 4, false); err != nil {
		t.Fatal(err)
	}
	if err := d.UpdatePlayerSignatures([]string{"a", "missing"}, true); err == nil {
		t.Fatal("expected missing signature error")
	}
	r := dataAt(d.Settings.filePath)
	p, ok, err := r.GetPlayer("a")
	if err != nil || !ok || !p.Signed {
		t.Fatalf("signature not persisted: %+v %v %v", p, ok, err)
	}
	if err := d.AddPlayingUsers("a", "missing"); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteUsers("a", "missing"); err == nil {
		t.Fatal("expected missing deletion error")
	}
	r = dataAt(d.Settings.filePath)
	_, ok, err = r.GetPlayer("a")
	if err != nil || ok {
		t.Fatalf("player remains: %v %v", ok, err)
	}
	n, err := r.GetPlayingCount()
	if err != nil || n != 0 {
		t.Fatalf("playing remains: %d %v", n, err)
	}
}

func TestPersistentSaveFailureKeepsCachedMutation(t *testing.T) {
	d := isolatedData(t)
	if err := d.SaveGuest("a", "Alice", 3, false); err != nil {
		t.Fatal(err)
	}
	obstruction := filepath.Join(d.Players.filePath, playerDataFileName+"_temp.json")
	if err := os.Mkdir(obstruction, 0700); err != nil {
		t.Fatal(err)
	}
	if err := d.SetPlayerSkill("a", 8); err == nil {
		t.Fatal("expected save failure")
	}
	p, _, err := d.GetPlayer("a")
	if err != nil || p.Skill != 8 {
		t.Fatalf("cache: %+v %v", p, err)
	}
	r := dataAt(d.Settings.filePath)
	p, _, err = r.GetPlayer("a")
	if err != nil || p.Skill != 3 {
		t.Fatalf("disk: %+v %v", p, err)
	}
}

func TestLoadUserNameShadowedFound(t *testing.T) {
	d := isolatedData(t)
	if err := d.SaveUserName("a", "Alice"); err != nil {
		t.Fatal(err)
	}
	name, found, err := d.LoadUserName("a")
	if err != nil || name != "Alice" || found {
		t.Fatalf("existing: %q %v %v", name, found, err)
	}
	name, found, err = d.LoadUserName("missing")
	if err != nil || name != "" || found {
		t.Fatalf("missing: %q %v %v", name, found, err)
	}
}

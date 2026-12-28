package completion

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestProfileMissingRoundTrip(t *testing.T) {
	appData, root := t.TempDir(), t.TempDir()
	p, err := Load(appData, root)
	if err != nil || p.Version != 1 || p.Enabled || !p.Counts.valid() {
		t.Fatalf("missing profile = %+v, %v", p, err)
	}
	counts := EmptyCounts()
	counts[2][0] = 3
	if err := p.Save(true, counts); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(appData, root)
	if err != nil || !loaded.Enabled || loaded.Counts[2][0] != 3 || loaded.Counts[2][1] != 0 {
		t.Fatalf("saved profile = %+v, %v", loaded, err)
	}
}

func TestProfileInvalidIsDistinctAndCanReset(t *testing.T) {
	appData, root := t.TempDir(), t.TempDir()
	path := filepath.Join(appData, "local-ai", ID(root)+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"counts":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Load(appData, root)
	if !errors.Is(err, ErrInvalidProfile) || !p.Counts.valid() || p.baseline == nil {
		t.Fatalf("invalid profile = %+v, %v", p, err)
	}
	if err := p.Save(false, EmptyCounts()); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(appData, root)
	if err != nil || loaded.Enabled || !loaded.Counts.valid() {
		t.Fatalf("reset profile = %+v, %v", loaded, err)
	}
}

func TestProfileSaveRefusesExternalChange(t *testing.T) {
	appData, root := t.TempDir(), t.TempDir()
	p, err := Load(appData, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Save(false, EmptyCounts()); err != nil {
		t.Fatal(err)
	}
	p, err = Load(appData, root)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(appData, "local-ai", ID(root)+".json")
	external := []byte(`{"version":1,"enabled":false,"counts":[[1,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0],[0,0]]}`)
	if err := os.WriteFile(path, external, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.Save(true, EmptyCounts()); !errors.Is(err, ErrData) {
		t.Fatalf("save over external change = %v, want ErrData", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(external) {
		t.Fatalf("external file changed: %s, %v", got, err)
	}
}

func TestStartRejectsMissingEngine(t *testing.T) {
	if _, err := Start(t.TempDir(), EmptyCounts()); !errors.Is(err, ErrEngine) {
		t.Fatalf("Start(missing) = %v, want ErrEngine", err)
	}
}

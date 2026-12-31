// Package database stores application settings in the user's JSON file.
package database

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"

	"ptzdecklite/internal/models"
)

type Store struct {
	Path   string
	Source string
	ExeDir func() string
	logf   func(string, ...any)
}

func NewStore(logf func(string, ...any)) *Store {
	return &Store{logf: logf, ExeDir: executableDir}
}

func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

// Dir resolves the folder that holds settings.json when
// $PTZ_SETTINGS is not in play (SETTINGS-APPDATA-DESIGN.md §1), in
// order: $LOCALAPPDATA, then os.UserConfigDir() — each joined with
// the "PTZ Deck Lite" subfolder (on Windows the first yields
// %LOCALAPPDATA%\PTZ Deck Lite\settings.json) — then the home-dir
// fallback ".ptz-deck-lite", then the exe folder itself as a last
// resort. Env vars are read at call time so tests can steer the
// result with t.Setenv.
func (store *Store) Dir() string {
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		return filepath.Join(v, "PTZ Deck Lite")
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, "PTZ Deck Lite")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".ptz-deck-lite")
	}
	store.logf("[app] WARNING: no AppData/config/home folder could be resolved — settings fall back to the folder beside the exe")
	return store.ExeDir()
}

// Load resolves the settings file (AppData since v2.4.0,
// with the one-time migration from beside the exe), reads it, and
// applies defaults/migration via Parse. $PTZ_SETTINGS names
// the file directly (tests/dev): no migration, no folder creation.
func (store *Store) Load() *models.Settings {
	if v := os.Getenv("PTZ_SETTINGS"); v != "" {
		store.Path = v
		store.Source = "test override ($PTZ_SETTINGS)"
		s := store.LoadFile(store.Path)
		store.logf("[app] Settings file: %s (%s)", store.Path, store.Source)
		return s
	}
	newPath := filepath.Join(store.Dir(), "settings.json")
	oldPath := filepath.Join(store.ExeDir(), "settings.json")
	_, newErr := os.Stat(newPath)
	_, oldErr := os.Stat(oldPath)
	switch {
	case newErr == nil:
		// Normal v2.4.0+ run (also the both-exist case: AppData wins,
		// the old file is ignored and left untouched).
		store.Path = newPath
		store.Source = "AppData settings file"
	case oldErr == nil:
		// MIGRATE: copy the old file's bytes to the new path with the
		// atomic-write helper, then load from the new file. The old
		// file is never deleted or modified. If the copy fails, fall
		// back to the old path for this run; migration retries on the
		// next start.
		data, rerr := os.ReadFile(oldPath)
		var werr error
		if rerr != nil {
			werr = rerr
		} else {
			werr = WriteAtomic(newPath, data)
		}
		if werr != nil {
			store.logf("[app] Could not copy settings to %s (%v) — using the file beside the exe for this run; migration will retry next start", newPath, werr)
			store.Path = oldPath
			store.Source = "file beside the exe (AppData copy failed)"
		} else {
			store.Path = newPath
			store.Source = "migrated from the file beside the exe"
		}
	default:
		// Fresh install: defaults WITH the standard switcher row,
		// written to the new file immediately so the file and folder
		// exist from the first run. An EXISTING file never gets
		// buttons added to it — see parseSettings.
		store.Path = newPath
		store.Source = "fresh defaults — no settings file found"
		s := models.DefaultSettings()
		s.Buttons = models.FreshDefaultButtons()
		if err := store.Save(s); err != nil {
			store.logf("[app] Could not write fresh settings to %s: %v", newPath, err)
		}
		store.logf("[app] Settings file: %s (%s)", store.Path, store.Source)
		return s
	}
	s := store.LoadFile(store.Path)
	store.logf("[app] Settings file: %s (%s)", store.Path, store.Source)
	return s
}

// LoadFile reads one settings file and runs it through the
// parse/migrate pipeline. A file that cannot be read at all behaves
// as it always has: fresh defaults WITH the standard switcher row.
func (store *Store) LoadFile(path string) *models.Settings {
	data, err := os.ReadFile(path)
	if err != nil {
		s := models.DefaultSettings()
		s.Buttons = models.FreshDefaultButtons()
		return s
	}
	return store.Parse(data)
}

// Parse is the shared parse+migrate pipeline for settings
// bytes, used by Load and by the backup-import endpoint:
// seed from defaults, unmarshal over them, then apply the camera /
// switcher / dial / strip migrations, serial defaults, the
// nil-buttons rule, deck-model validation, the port default and the
// legacy-images fold-in. An UNPARSEABLE body yields plain defaults
// with NO fresh buttons (the asymmetry is deliberate and preserved:
// a corrupt existing file must not gain buttons it never had).
func (store *Store) Parse(data []byte) *models.Settings {
	s := models.DefaultSettings()
	if err := json.Unmarshal(data, s); err != nil {
		return models.DefaultSettings()
	}
	// Nil button elements must never survive this pipeline
	// (v2.4.0 fix pass round 2): buttons is a []*Button, so a
	// hand-corrupted settings file — or a backup — carrying
	// {"buttons":[null]} unmarshals a nil *Button, and the first
	// code that ranged over the buttons and dereferenced one
	// (importLegacyImages) panicked, which on the file-load path
	// would be a startup crash. Choice: DROP nil elements here —
	// a null entry carries no key, label or action worth keeping,
	// and dropping it keeps every later buttons loop safe without
	// inventing a phantom button. (Dials needs no equivalent:
	// []DialConfig holds values, so a null dial element becomes a
	// zero DialConfig that migrateDials normalises to "unused".)
	if s.Buttons != nil {
		kept := make([]*models.Button, 0, len(s.Buttons))
		for _, b := range s.Buttons {
			if b != nil {
				kept = append(kept, b)
			}
		}
		s.Buttons = kept
	}
	s.Camera = models.MigrateCamera(s.Camera)
	if !s.ValidPages() {
		return models.DefaultSettings()
	}
	for _, p := range s.DeckPages {
		s.LastPageID = max(s.LastPageID, p.ID)
	}
	s.Switcher = models.MigrateSwitcher(s.Switcher)
	s.Dials = models.MigrateDials(s.Dials)
	s.Strip = models.MigrateStripGestures(s.Strip)
	for _, b := range s.Buttons {
		if b != nil && b.Action != nil && b.Action.Type == models.StripVideo {
			s.Strip.Video = true
			s.Strip.VideoRotation = b.VideoRotation
			b.Action = &models.Action{Type: "none"}
		}
	}
	s.NumPad = models.MigrateNumPad(s.NumPad)
	// v3.9.0: user-declared Universal deck layouts (absent in
	// older files — nil in, nil out, no declarations).
	s.UniversalDecks = models.MigrateUniversalDecks(s.UniversalDecks)
	if s.SerialDevice.ComPort == "" && s.SerialDevice.Name == "" && s.SerialDevice.Baud == 0 {
		s.SerialDevice = models.SerialDevice{Name: "Mic Stand (Arduino)", ComPort: "COM3", Baud: 9600}
	}
	if s.SerialDevice.Baud == 0 {
		s.SerialDevice.Baud = 9600
	}
	if s.Buttons == nil {
		s.Buttons = []*models.Button{}
	}
	if _, ok := models.EditorModels[s.DeckModel]; !ok {
		s.DeckModel = "original"
	}
	// An out-of-range port must be repaired here, on every load
	// path: left through, it would persist and brick the NEXT
	// launch (the web server cannot listen on port 99999 or -1
	// and the app exits). 0 was the only case repaired before
	// v2.4.0's adversarial review.
	if s.Port < 1 || s.Port > 65535 {
		s.Port = 8088
	}
	s.Brightness = min(max(s.Brightness, 0), 100)
	store.ImportLegacyImages(s)
	return s
}

// ImportLegacyImages folds pictures from a neighbouring Node-edition
// images/ folder into ImageData once, so a migrated setup keeps its
// pictures while the Go edition itself never writes an images folder.
func (store *Store) ImportLegacyImages(s *models.Settings) {
	dir := filepath.Join(store.ExeDir(), "images")
	for _, b := range s.Buttons {
		if b == nil {
			continue // defence in depth: parseSettings already drops nil buttons
		}
		if b.ImageData != "" || b.Image == "" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, filepath.Base(b.Image)))
		if err != nil {
			continue
		}
		b.ImageData = base64.StdEncoding.EncodeToString(raw)
	}
}

// WriteAtomic writes data to path crash-safely: create the
// folder if needed, write a temp file in the SAME folder, then rename
// it over the target — a crash mid-write leaves either the old
// complete file or the new complete one, never a torn one. The file
// lands with 0644 permissions. Save and the AppData migration
// copy both go through here (SETTINGS-APPDATA-DESIGN.md §4).
func WriteAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "settings-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op once the rename has happened
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// Save writes the whole settings struct back as pretty JSON —
// the same formatting the Node edition used, so diffs stay readable —
// via the atomic-write helper, so a crash can never tear the file.
func (store *Store) Save(s *models.Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return WriteAtomic(store.Path, data)
}

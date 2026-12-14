package systray

import (
	"encoding/json"
	"fmt"
	"github.com/godbus/dbus/v5"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

const (
	themesSepID       int32 = 49
	themesMenuID      int32 = 50
	themeItemBaseID   int32 = 500
	themeActionSepID  int32 = 600
	themeAutoToggleID int32 = 601
	themeAutoResumeID int32 = 602
)

type themeEntry struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	Description string `json:"description"`
}

type themeListPayload struct {
	ActiveTheme string       `json:"active_theme"`
	AutoEnabled bool         `json:"auto_enabled"`
	ManualPin   bool         `json:"manual_pin"`
	Themes      []themeEntry `json:"themes"`
}

var (
	themeMu      sync.Mutex
	themeIDToKey = map[int32]string{}
	lastThemeSig string
)

func resolveThemeBinary() string {
	if p, err := exec.LookPath("gondor-theme"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidate := filepath.Join(home, ".local", "bin", "gondor-theme")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func parseThemeList(raw []byte) (*themeListPayload, error) {
	var payload themeListPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	return &payload, nil
}

func buildThemesSubmenu(payload *themeListPayload) (MenuLayout, map[int32]string) {
	idMap := map[int32]string{}
	children := make([]dbus.Variant, 0, len(payload.Themes)+3)

	for i, t := range payload.Themes {
		id := themeItemBaseID + int32(i)
		if id >= themeActionSepID {
			break
		}
		idMap[id] = t.Slug
		toggleState := int32(0)
		if t.Slug == payload.ActiveTheme {
			toggleState = 1
		}
		icon := t.Icon
		if icon == "" {
			icon = "preferences-desktop-color"
		}
		item := MenuLayout{
			ID: id,
			Props: map[string]dbus.Variant{
				"label":        dbus.MakeVariant(t.Name),
				"type":         dbus.MakeVariant("normal"),
				"toggle-type":  dbus.MakeVariant("radio"),
				"toggle-state": dbus.MakeVariant(toggleState),
				"icon-name":    dbus.MakeVariant(icon),
				"enabled":      dbus.MakeVariant(true),
			},
		}
		children = append(children, dbus.MakeVariant(item))
	}

	children = append(children, dbus.MakeVariant(MenuLayout{
		ID:    themeActionSepID,
		Props: map[string]dbus.Variant{"type": dbus.MakeVariant("separator")},
	}))

	autoState := int32(0)
	if payload.AutoEnabled {
		autoState = 1
	}
	children = append(children, dbus.MakeVariant(MenuLayout{
		ID: themeAutoToggleID,
		Props: map[string]dbus.Variant{
			"label":        dbus.MakeVariant("Auto-Theme (Schedule & Apps)"),
			"type":         dbus.MakeVariant("normal"),
			"toggle-type":  dbus.MakeVariant("checkmark"),
			"toggle-state": dbus.MakeVariant(autoState),
			"enabled":      dbus.MakeVariant(true),
		},
	}))

	if payload.ManualPin {
		children = append(children, dbus.MakeVariant(MenuLayout{
			ID: themeAutoResumeID,
			Props: map[string]dbus.Variant{
				"label":     dbus.MakeVariant("Resume Auto-Theme Now"),
				"type":      dbus.MakeVariant("normal"),
				"icon-name": dbus.MakeVariant("view-refresh"),
				"enabled":   dbus.MakeVariant(true),
			},
		}))
	}

	label := "Themes"
	for _, t := range payload.Themes {
		if t.Slug == payload.ActiveTheme {
			label = fmt.Sprintf("Themes (%s)", t.Name)
			break
		}
	}

	submenu := MenuLayout{
		ID: themesMenuID,
		Props: map[string]dbus.Variant{
			"label":            dbus.MakeVariant(label),
			"type":             dbus.MakeVariant("normal"),
			"icon-name":        dbus.MakeVariant("preferences-desktop-color"),
			"children-display": dbus.MakeVariant("submenu"),
			"enabled":          dbus.MakeVariant(true),
		},
		Children: children,
	}
	return submenu, idMap
}

// SyncThemesToMenu refreshes the Themes submenu from gondor-theme CLI if installed.
func SyncThemesToMenu() {
	bin := resolveThemeBinary()
	if bin == "" {
		return
	}
	out, err := exec.Command(bin, "list", "--json").Output()
	if err != nil {
		return
	}
	sig := string(out)
	themeMu.Lock()
	if sig == lastThemeSig {
		themeMu.Unlock()
		return
	}
	themeMu.Unlock()

	payload, err := parseThemeList(out)
	if err != nil {
		return
	}

	submenu, idMap := buildThemesSubmenu(payload)

	themeMu.Lock()
	themeIDToKey = idMap
	lastThemeSig = sig
	themeMu.Unlock()

	menuMutex.Lock()
	menuItems[themesMenuID] = submenu
	menuMutex.Unlock()

	emitMenuUpdate()
}

func handleThemeEvent(id int32) bool {
	bin := resolveThemeBinary()
	if bin == "" {
		return false
	}

	if id == themeAutoToggleID {
		go func() {
			_ = exec.Command(bin, "auto", "toggle").Run()
			themeMu.Lock()
			lastThemeSig = ""
			themeMu.Unlock()
			SyncThemesToMenu()
		}()
		return true
	}

	if id == themeAutoResumeID {
		go func() {
			_ = exec.Command(bin, "auto", "resume").Run()
			themeMu.Lock()
			lastThemeSig = ""
			themeMu.Unlock()
			SyncThemesToMenu()
		}()
		return true
	}

	themeMu.Lock()
	slug, ok := themeIDToKey[id]
	themeMu.Unlock()
	if !ok {
		return false
	}

	go func(target string) {
		_ = exec.Command(bin, "apply", target).Run()
		themeMu.Lock()
		lastThemeSig = ""
		themeMu.Unlock()
		SyncThemesToMenu()
	}(slug)
	return true
}

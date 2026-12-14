package systray

import "testing"

func TestParseAndBuildThemesSubmenu(t *testing.T) {
	sample := []byte(`{
		"active_theme": "gondor",
		"auto_enabled": true,
		"manual_pin": true,
		"themes": [
			{"slug": "gondor", "name": "White Tree of Gondor", "icon": "weather-clear-night", "description": "Silver/blue/gold"},
			{"slug": "ember", "name": "Hearth & Ember (Night)", "icon": "weather-night-clear", "description": "Warm"}
		]
	}`)

	payload, err := parseThemeList(sample)
	if err != nil {
		t.Fatalf("parseThemeList failed: %v", err)
	}

	submenu, idMap := buildThemesSubmenu(payload)
	if submenu.ID != themesMenuID {
		t.Fatalf("expected submenu ID %d, got %d", themesMenuID, submenu.ID)
	}
	if len(idMap) != 2 || idMap[themeItemBaseID] != "gondor" || idMap[themeItemBaseID+1] != "ember" {
		t.Fatalf("unexpected theme ID map: %+v", idMap)
	}
	// 2 themes + separator + auto toggle + resume button = 5 children
	if len(submenu.Children) != 5 {
		t.Fatalf("expected 5 submenu children when pinned, got %d", len(submenu.Children))
	}
	if got := submenu.Props["label"].Value().(string); got != "Themes (White Tree of Gondor)" {
		t.Fatalf("unexpected submenu label: %q", got)
	}
}

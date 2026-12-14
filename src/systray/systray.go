package systray

import (
	"encoding/json"
	"fmt"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"log"
	"openlinkhub_tray/src/common"
	"os"
	"os/exec"
	"strings"
	"sync"
)

var (
	serviceName               = "org.openlinkhub.OpenLinkHub"
	statusPath                = dbus.ObjectPath("/StatusNotifierItem")
	menuPath                  = dbus.ObjectPath("/Menu")
	menuItems                 = map[int32]MenuLayout{}
	menuOrder                 []int32
	menuRevision              uint32 = 1
	menuMutex                 sync.Mutex
	conn                      *dbus.Conn
	dbusMenu                  = "com.canonical.dbusmenu"
	dbusMenuLayoutUpdate      = "com.canonical.dbusmenu.LayoutUpdated"
	dbusIntrospectable        = "org.freedesktop.DBus.Introspectable"
	dbusStatusNotifierItem    = "org.kde.StatusNotifierItem"
	dbusProperties            = "org.freedesktop.DBus.Properties"
	dbusStatusNotifierWatcher = "org.kde.StatusNotifierWatcher"
	dbusSNINewIcon            = "org.kde.StatusNotifierItem.NewIcon"
	dbusSNINewToolTip         = "org.kde.StatusNotifierItem.NewToolTip"
	dbusSNINewStatus          = "org.kde.StatusNotifierItem.NewStatus"
	statusMutex               sync.Mutex
	currentIcon               string
	currentStatus             = "Active"
)

// Standard SNI props
var props = map[string]dbus.Variant{
	"Category":   dbus.MakeVariant("ApplicationStatus"),
	"Id":         dbus.MakeVariant("openlinkhub"),
	"Title":      dbus.MakeVariant("OpenLinkHub"),
	"Status":     dbus.MakeVariant("Active"),
	"IconName":   dbus.MakeVariant(common.DefaultIcon),
	"ToolTip":    createTooltip("OpenLinkHub", "OpenLinkHub"),
	"Menu":       dbus.MakeVariant(menuPath),
	"ItemIsMenu": dbus.MakeVariant(true),
}

type Status struct{}
type MenuLayout struct {
	ID       int32                   // i
	Props    map[string]dbus.Variant // a{sv}
	Children []dbus.Variant          // av
}
type MenuServer struct{}

// Activate exported method from spec
func (s *Status) Activate(x, y int32) *dbus.Error { return nil }

// ContextMenu exported method from spec
func (s *Status) ContextMenu(x, y int32) *dbus.Error { return nil }

// Get exported method from spec
func (s *Status) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	statusMutex.Lock()
	defer statusMutex.Unlock()
	v, ok := props[name]
	if !ok {
		return dbus.Variant{}, dbus.MakeFailedError(fmt.Errorf("no such property %q", name))
	}
	return v, nil
}

// GetAll exported method from spec
func (s *Status) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	statusMutex.Lock()
	defer statusMutex.Unlock()
	res := make(map[string]dbus.Variant, len(props))
	for k, v := range props {
		res[k] = v
	}
	return res, nil
}

// Set exported method from spec
func (s *Status) Set(iface, name string, v dbus.Variant) *dbus.Error {
	return dbus.MakeFailedError(fmt.Errorf("read-only"))
}

// Version exported method from spec
func (m *MenuServer) Version() (uint32, *dbus.Error) { return 1, nil }

// Status exported method from spec
func (m *MenuServer) Status() (string, *dbus.Error) { return "normal", nil }

var OnAboutToShow func()

// AboutToShow exported method from spec
func (m *MenuServer) AboutToShow(parentId int32) (bool, *dbus.Error) {
	if OnAboutToShow != nil {
		go OnAboutToShow()
	}
	go SyncThemesToMenu()
	return true, nil
}

// GetLayout exported method from spec
func (m *MenuServer) GetLayout(parentId, recursionDepth int32, propNames []string) (uint32, MenuLayout, *dbus.Error) {
	menuMutex.Lock()
	defer menuMutex.Unlock()

	if parentId != 0 {
		if sub, ok := menuItems[parentId]; ok {
			return menuRevision, sub, nil
		}
		return menuRevision, MenuLayout{ID: parentId, Props: map[string]dbus.Variant{}}, nil
	}

	var children []dbus.Variant
	for _, id := range menuOrder {
		children = append(children, dbus.MakeVariant(menuItems[id]))
	}
	layout := MenuLayout{ID: 0, Props: map[string]dbus.Variant{}, Children: children}
	return menuRevision, layout, nil
}

// Event exported method from spec
func (m *MenuServer) Event(id int32, eventId string, data dbus.Variant, timestamp uint32) *dbus.Error {
	if handleThemeEvent(id) {
		return nil
	}
	switch id {
	case 101: // Open Dashboard
		url := "http://" + common.BackendAddr
		err := openBrowser(url)
		if err != nil {
			fmt.Println("Failed to open browser:", err)
		}
	case 103: // Exit
		os.Exit(0)
	}
	return nil
}

// openBrowser will try to open Dashboard
func openBrowser(url string) error {
	return exec.Command("xdg-open", url).Start()
}

// emitMenuUpdate will send dbus message to update menu
func emitMenuUpdate() {
	if conn != nil {
		err := conn.Emit(menuPath, dbusMenuLayoutUpdate, menuRevision, int32(0))
		if err != nil {
			log.Println("Failed to emit menu update:", err)
		}
	}
}

// addMenuItem will create new menu data structure
func addMenuItem(id int32, props map[string]dbus.Variant) {
	menuMutex.Lock()
	defer menuMutex.Unlock()

	if _, exists := menuItems[id]; !exists {
		menuOrder = append(menuOrder, id)
	}
	menuItems[id] = MenuLayout{ID: id, Props: props}
	menuRevision++
}

var lastState string

func getStateString(response *common.Response) string {
	bytes, _ := json.Marshal(struct {
		Battery interface{} `json:"battery"`
		Dpi     interface{} `json:"dpi"`
	}{
		Battery: response.Data.Battery,
		Dpi:     response.Data.Dpi,
	})
	return string(bytes)
}

// SyncDataToMenu will sync battery and DPI data to menu
func SyncDataToMenu(response *common.Response) {
	currentState := getStateString(response)
	if currentState == lastState {
		return
	}
	lastState = currentState

	// Remove old dynamic items first
	clearBatteryItems()

	// 1. Add battery items after Item 2 (index starting at 1000)
	batteryIndex := int32(1000)
	for _, info := range response.Data.Battery {
		label := fmt.Sprintf("[%d %%] %s", info.Level, info.Device)
		icon := iconForType(info.DeviceType)

		addAfterHeader(batteryIndex, map[string]dbus.Variant{
			"label":     dbus.MakeVariant(label),
			"icon-name": dbus.MakeVariant(icon),
			"type":      dbus.MakeVariant("normal"),
		}, 2)
		batteryIndex++
	}

	// 2. Add DPI items after Item 4 (index starting at 2000)
	dpiIndex := int32(2000)
	for deviceName, dpiValue := range response.Data.Dpi {
		label := fmt.Sprintf("[%d DPI] %s", dpiValue, deviceName)
		icon := "input-mouse"

		addAfterHeader(dpiIndex, map[string]dbus.Variant{
			"label":     dbus.MakeVariant(label),
			"icon-name": dbus.MakeVariant(icon),
			"type":      dbus.MakeVariant("normal"),
		}, 4)
		dpiIndex++
	}

	emitMenuUpdate()
}

// addAfterHeader will add a new menu item under defined header.
func addAfterHeader(id int32, props map[string]dbus.Variant, insertAfter int32) {
	menuMutex.Lock()
	defer menuMutex.Unlock()
	menuItems[id] = MenuLayout{ID: id, Props: props}
	pos := 0
	for i, v := range menuOrder {
		if v == insertAfter {
			pos = i + 1
			break
		}
	}
	menuOrder = append(menuOrder[:pos], append([]int32{id}, menuOrder[pos:]...)...)
	menuRevision++
}

// iconForType will return gtk icon per device type
func iconForType(deviceType int) string {
	switch deviceType {
	case 2:
		return "audio-headset"
	case 1:
		return "input-mouse"
	case 0:
		return "input-keyboard"
	default:
		return "battery-good"
	}
}

// clearBatteryItems wipes menu
func clearBatteryItems() {
	menuMutex.Lock()
	defer menuMutex.Unlock()

	var newOrder []int32
	for _, id := range menuOrder {
		if id < 1000 {
			newOrder = append(newOrder, id)
		} else {
			delete(menuItems, id)
		}
	}
	menuOrder = newOrder
	menuRevision++
}

func Init(ready chan struct{}) {
	de := os.Getenv("XDG_CURRENT_DESKTOP")
	if strings.Contains(strings.ToLower(de), "cinnamon") {
		log.Fatal(`Cinnamon is not supported.

Due to incomplete support for modern tray menus (StatusNotifierItem),
this application cannot run reliably on Cinnamon.

Please use KDE Plasma, GNOME, XFCE, or another supported desktop.`)
	}

	statusMutex.Lock()
	if currentIcon == "" {
		currentIcon = common.DefaultIcon
	}
	props["IconName"] = dbus.MakeVariant(currentIcon)
	statusMutex.Unlock()

	var err error
	conn, err = dbus.ConnectSessionBus()
	if err != nil {
		log.Fatal(err)
	}
	defer func(conn *dbus.Conn) {
		err = conn.Close()
		if err != nil {
			fmt.Println("failed to close session bus", err)
		}
	}(conn)

	resp, err := conn.RequestName(serviceName, dbus.NameFlagDoNotQueue)
	if err != nil || resp != dbus.RequestNameReplyPrimaryOwner {
		log.Fatalf("RequestName: %v (resp=%v)", err, resp)
	}

	// Status
	status := &Status{}
	err = conn.Export(status, statusPath, dbusStatusNotifierItem)
	if err != nil {
		fmt.Println("org.kde.StatusNotifierItem failed to export status", err)
		return
	}

	err = conn.Export(status, statusPath, dbusProperties)
	if err != nil {
		fmt.Println("org.freedesktop.DBus.Properties failed to export status", err)
		return
	}

	err = conn.Export(introspect.NewIntrospectable(&introspect.Node{
		Name: string(statusPath),
		Interfaces: []introspect.Interface{
			{
				Name: dbusStatusNotifierItem,
				Properties: []introspect.Property{
					{Name: "Category", Type: "s", Access: "read"},
					{Name: "Id", Type: "s", Access: "read"},
					{Name: "Title", Type: "s", Access: "read"},
					{Name: "Status", Type: "s", Access: "read"},
					{Name: "IconName", Type: "s", Access: "read"},
					{Name: "ToolTip", Type: "(sa{sv}sas)", Access: "read"},
					{Name: "Menu", Type: "o", Access: "read"},
					{Name: "ItemIsMenu", Type: "b", Access: "read"},
				},
				Methods: []introspect.Method{
					{
						Name: "Activate",
						Args: []introspect.Arg{
							{Name: "x", Type: "i", Direction: "in"},
							{Name: "y", Type: "i", Direction: "in"},
						},
					},
					{
						Name: "ContextMenu",
						Args: []introspect.Arg{
							{Name: "x", Type: "i", Direction: "in"},
							{Name: "y", Type: "i", Direction: "in"},
						},
					},
				},
				Signals: []introspect.Signal{
					{Name: "NewTitle"},
					{Name: "NewIcon"},
					{Name: "NewAttentionIcon"},
					{Name: "NewOverlayIcon"},
					{Name: "NewToolTip"},
					{
						Name: "NewStatus",
						Args: []introspect.Arg{
							{Name: "status", Type: "s"},
						},
					},
				},
			},
			{
				Name:    dbusProperties,
				Methods: introspect.Methods(introspect.IntrospectData),
			},
		},
	}), statusPath, dbusIntrospectable)
	if err != nil {
		fmt.Println("org.freedesktop.DBus.Introspectable failed to export status", err)
		return
	}

	// Menu
	menu := &MenuServer{}
	err = conn.Export(menu, menuPath, dbusMenu)
	if err != nil {
		fmt.Println("Failed to export menu", err)
		return
	}

	err = conn.Export(menu, menuPath, dbusProperties)
	if err != nil {
		fmt.Println("org.freedesktop.DBus.Properties failed to export menu", err)
		return
	}

	err = conn.Export(introspect.NewIntrospectable(&introspect.Node{
		Name: string(menuPath),
		Interfaces: []introspect.Interface{
			{
				Name: dbusMenu,
				Methods: []introspect.Method{
					{
						Name: "Version",
						Args: []introspect.Arg{
							{Name: "version", Type: "u", Direction: "out"},
						},
					},
					{
						Name: "Status",
						Args: []introspect.Arg{
							{Name: "status", Type: "s", Direction: "out"},
						},
					},
					{
						Name: "AboutToShow",
						Args: []introspect.Arg{
							{Name: "parentId", Type: "i", Direction: "in"},
							{Name: "needsUpdate", Type: "b", Direction: "out"},
						},
					},
					{
						Name: "GetLayout",
						Args: []introspect.Arg{
							{Name: "parentId", Type: "i", Direction: "in"},
							{Name: "recursionDepth", Type: "i", Direction: "in"},
							{Name: "propertyNames", Type: "as", Direction: "in"},
							{Name: "revision", Type: "u", Direction: "out"},
							{Name: "layout", Type: "(ia{sv}av)", Direction: "out"},
						},
						Annotations: []introspect.Annotation{
							{
								Name:  "org.qtproject.QtDBus.QtTypeName.Out1",
								Value: "DBusMenuLayoutItem",
							},
						},
					},
					{
						Name: "Event", Args: []introspect.Arg{
							{Name: "id", Type: "i", Direction: "in"},
							{Name: "eventId", Type: "s", Direction: "in"},
							{Name: "data", Type: "v", Direction: "in"},
							{Name: "timestamp", Type: "u", Direction: "in"},
						},
					},
				},
				Signals: []introspect.Signal{
					{
						Name: "LayoutUpdated",
						Args: []introspect.Arg{
							{Name: "revision", Type: "u", Direction: "out"},
							{Name: "parentId", Type: "i", Direction: "out"},
						},
					},
				},
			},
			{
				Name:    dbusProperties,
				Methods: introspect.Methods(introspect.IntrospectData),
			},
		},
	}), menuPath, dbusIntrospectable)
	if err != nil {
		fmt.Println("org.freedesktop.DBus.Introspectable failed to export menu", err)
		return
	}

	// Send it
	conn.Object(dbusStatusNotifierWatcher, "/StatusNotifierWatcher").Call("org.kde.StatusNotifierWatcher.RegisterStatusNotifierItem", 0, serviceName)
	err = conn.Emit(menuPath, dbusMenuLayoutUpdate, uint32(1), int32(0))
	if err != nil {
		fmt.Println("com.canonical.dbusmenu.LayoutUpdated failed:", err)
		return
	}

	// Static items
	addMenuItem(1, map[string]dbus.Variant{
		"label":     dbus.MakeVariant("Battery Status"),
		"enabled":   dbus.MakeVariant(false),
		"type":      dbus.MakeVariant("normal"),
		"icon-name": dbus.MakeVariant("battery-good"),
	})
	addMenuItem(2, map[string]dbus.Variant{
		"type": dbus.MakeVariant("separator"),
	})

	addMenuItem(3, map[string]dbus.Variant{
		"label":     dbus.MakeVariant("Mouse DPI"),
		"enabled":   dbus.MakeVariant(false),
		"type":      dbus.MakeVariant("normal"),
		"icon-name": dbus.MakeVariant("input-mouse"),
	})
	addMenuItem(4, map[string]dbus.Variant{
		"type": dbus.MakeVariant("separator"),
	})

	if resolveThemeBinary() != "" {
		addMenuItem(themesSepID, map[string]dbus.Variant{
			"type": dbus.MakeVariant("separator"),
		})
		addMenuItem(themesMenuID, map[string]dbus.Variant{
			"label":            dbus.MakeVariant("Themes"),
			"type":             dbus.MakeVariant("normal"),
			"icon-name":        dbus.MakeVariant("preferences-desktop-color"),
			"children-display": dbus.MakeVariant("submenu"),
			"enabled":          dbus.MakeVariant(true),
		})
		go SyncThemesToMenu()
	}

	addMenuItem(100, map[string]dbus.Variant{
		"type": dbus.MakeVariant("separator"),
	})

	addMenuItem(101, map[string]dbus.Variant{
		"label":     dbus.MakeVariant("Open Dashboard"),
		"icon-name": dbus.MakeVariant("applications-internet"),
	})

	addMenuItem(102, map[string]dbus.Variant{
		"type": dbus.MakeVariant("separator"),
	})

	addMenuItem(103, map[string]dbus.Variant{
		"label":     dbus.MakeVariant("Quit"),
		"icon-name": dbus.MakeVariant("application-exit"),
	})
	emitMenuUpdate()

	close(ready) // We good
	select {}
}

// createTooltip will create standard tooltip
func createTooltip(title, text string) dbus.Variant {
	if title == "" {
		title = "OpenLinkHub"
	}
	if text == "" {
		text = "OpenLinkHub"
	}
	tooltip := struct {
		Title string
		Icons []interface{}
		Text  string
	}{
		Title: title,
		Icons: []interface{}{},
		Text:  text,
	}
	return dbus.MakeVariant(tooltip)
}

// UpdateTrayStatus updates the tray icon, status, and tooltip based on battery thresholds
func UpdateTrayStatus(response *common.Response) {
	minLevel := 101
	lowestDevice := ""
	hasBattery := false

	var tooltipLines []string

	for _, info := range response.Data.Battery {
		hasBattery = true
		tooltipLines = append(tooltipLines, fmt.Sprintf("%s: %d%%", info.Device, info.Level))
		if info.Level < minLevel {
			minLevel = info.Level
			lowestDevice = info.Device
		}
	}

	targetIcon := common.DefaultIcon
	targetStatus := "Active"
	tooltipTitle := "OpenLinkHub"

	if hasBattery {
		if minLevel <= 15 {
			targetIcon = "battery-empty"
			targetStatus = "NeedsAttention"
			tooltipTitle = fmt.Sprintf("⚠️ Critical Battery: %s (%d%%)", lowestDevice, minLevel)
		} else if minLevel <= 35 {
			targetIcon = "battery-low"
			targetStatus = "Active"
			tooltipTitle = fmt.Sprintf("⚠️ Low Battery: %s (%d%%)", lowestDevice, minLevel)
		}
	}

	tooltipText := strings.Join(tooltipLines, "\n")
	if tooltipText == "" {
		tooltipText = "OpenLinkHub"
	}

	statusMutex.Lock()
	if currentIcon == "" {
		currentIcon = common.DefaultIcon
	}
	iconChanged := (targetIcon != currentIcon)
	statusChanged := (targetStatus != currentStatus)

	if iconChanged {
		currentIcon = targetIcon
		props["IconName"] = dbus.MakeVariant(currentIcon)
	}
	if statusChanged {
		currentStatus = targetStatus
		props["Status"] = dbus.MakeVariant(currentStatus)
	}
	props["ToolTip"] = createTooltip(tooltipTitle, tooltipText)
	statusMutex.Unlock()

	if conn != nil {
		if iconChanged {
			_ = conn.Emit(statusPath, dbusSNINewIcon)
		}
		if statusChanged {
			_ = conn.Emit(statusPath, dbusSNINewStatus, currentStatus)
		}
		_ = conn.Emit(statusPath, dbusSNINewToolTip)
	}
}

package statesync

import "testing"

func TestSettingsSyncUnlessAMachineKeepsItsOwn(t *testing.T) {
	mac, box, _ := twoMachines(t)
	mac.write("settings.json", `{"split_view":{"Plan":false}}`)
	mac.sync()
	box.sync()
	if box.read("settings.json") != `{"split_view":{"Plan":false}}` || SettingsFile(box.dir()) != box.path("settings.json") {
		t.Fatalf("settings didn't sync: %s", box.read("settings.json"))
	}
	if err := SetSettingsSynced(box.dir(), false); err != nil {
		t.Fatal(err)
	}
	if SettingsFile(box.dir()) != box.path("settings.local.json") || box.read("settings.local.json") != `{"split_view":{"Plan":false}}` {
		t.Fatal("the box's panes don't use a copy of the settings of their own")
	}
	box.write("settings.local.json", `{"split_view":{"Plan":true}}`)
	box.sync()
	mac.sync()
	if mac.exists("settings.local.json") || SettingsFile(mac.dir()) != mac.path("settings.json") {
		t.Error("the box's own settings, or its choice, reached the Mac")
	}
	if err := SetSettingsSynced(box.dir(), true); err != nil {
		t.Fatal(err)
	}
	if SettingsFile(box.dir()) != box.path("settings.json") || !box.exists("settings.local.json") {
		t.Error("turning sync back on didn't go back to settings.json, or removed the local one")
	}
}

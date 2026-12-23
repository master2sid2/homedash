package render

import "testing"

func TestParseLinks(t *testing.T) {
	got := parseLinks("github.com\nJellyfin https://jellyfin.lan/web\n\n# Media\nNAS | nas.lan:5000 | synology | Files\r\n---\nhttps://a.b | Name\n192.168.1.1\nMy router - http://10.0.0.1")
	want := [][5]string{
		{"github.com", "https://github.com", "", "", ""},
		{"Jellyfin", "https://jellyfin.lan/web", "", "", ""},
		{"NAS", "http://nas.lan:5000", "synology", "Files", "Media"},
		{"Name", "https://a.b", "", "", ""},
		{"192.168.1.1", "http://192.168.1.1", "", "", ""},
		{"My router", "http://10.0.0.1", "", "", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d links: %v", len(got), got)
	}
	for i, w := range want {
		m := got[i].(map[string]any)
		if g := [5]string{Text(m["title"]), Text(m["url"]), Text(m["icon"]), Text(m["note"]), Text(m["group"])}; g != w {
			t.Errorf("line %d: %q, want %q", i, g, w)
		}
	}
}

package server

import (
	"testing"

	"github.com/master2sid2/homedash/internal/board"
)

func TestSelfSignedSwitch(t *testing.T) {
	s := service(t)
	has := func(id string) bool {
		w, ok := s.Reg.Widget(id)
		if !ok {
			t.Fatalf("no widget %s", id)
		}
		for _, o := range w.Options {
			if o.Key == "insecure" {
				return o.Type == "bool"
			}
		}
		return false
	}
	for _, id := range []string{"pihole", "portainer", "arcane", "truenas", "mikrotik", "emby", "qbittorrent"} {
		if !has(id) {
			t.Errorf("%s cannot accept a self-signed certificate", id)
		}
	}
	if has("weather") {
		t.Error("weather has a fixed address and needs no switch")
	}
}

func TestContainersOnAPage(t *testing.T) {
	s := service(t)
	head := board.Item{ID: "h", Widget: "heading", W: 4, H: 3}
	in := func(it board.Item) error {
		it.Widget, it.H = "note", 1
		_, err := s.CreatePage(t.Context(), actor{}, board.Page{Title: "x", Grid: board.DefaultGrid(), Items: []board.Item{head, {ID: "h2", Widget: "heading", Parent: "", X: 4, W: 4, H: 1}, it}})
		return err
	}
	if err := in(board.Item{ID: "a", Parent: "h", X: 0, W: 4}); err != nil {
		t.Error(err)
	}
	for name, it := range map[string]board.Item{"too wide": {ID: "a", Parent: "h", X: 1, W: 4}, "unknown": {ID: "a", Parent: "zz", W: 1}, "itself": {ID: "a", Parent: "a", W: 1}} {
		if err := in(it); !board.ErrInvalid(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

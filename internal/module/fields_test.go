package module

import (
	"reflect"
	"testing"
)

func TestFields(t *testing.T) {
	w, err := ParseWidget(`
id: x
name: X
view:
  - type: gauge
    items: [{label: CPU, value: a}, {label: Memory, value: b}]
  - type: stats
    when: 1 == 1
    items: [{label: Running, value: a}, {label: Stopped, value: b}, {label: "{{ now }}", value: c}]
  - type: stats
    when: 1 == 2
    items: [{label: Running, value: a}, {label: Total, value: b}]
  - type: text
    text: hello
`)
	if err != nil {
		t.Fatal(err)
	}
	var parts [][]string
	for _, p := range w.Parts() {
		ids := []string{p.ID}
		for _, f := range p.Fields {
			ids = append(ids, f.ID)
		}
		parts = append(parts, ids)
	}
	if want := [][]string{{"gauge", "CPU", "Memory"}, {"stats", "Running", "Stopped", "Total"}, {"text"}}; !reflect.DeepEqual(parts, want) {
		t.Errorf("parts %v", parts)
	}
	labels := func(w *Widget) (out [][]string) {
		for _, b := range w.View {
			var l []string
			for _, e := range b.Items {
				l = append(l, e.Label)
			}
			out = append(out, l)
		}
		return out
	}
	all := labels(w)
	if got, want := labels(w.withFields([]string{"Stopped", "Running", "gone"})), [][]string{{"CPU", "Memory"}, {"Stopped", "Running", "{{ now }}"}, {"Running"}, nil}; !reflect.DeepEqual(got, want) {
		t.Errorf("chosen %v", got)
	}
	for _, none := range [][]string{nil, {"gone"}} {
		if got := labels(w.withFields(none)); !reflect.DeepEqual(got, all) {
			t.Errorf("%v: %v", none, got)
		}
	}
	if got := labels(w); !reflect.DeepEqual(got, all) {
		t.Errorf("the definition has changed: %v", got)
	}
}

func TestParts(t *testing.T) {
	w, err := ParseWidget(`
id: x
name: X
view:
  - {type: stats, items: [{label: CPU, value: a}]}
  - {type: list, name: Disks, when: a, each: a, row: {label: a}}
  - {type: stats, items: [{label: CPU, value: b}, {label: Up, value: c}]}
  - {type: text, name: Disks, when: b, text: none}
`)
	if err != nil {
		t.Fatal(err)
	}
	types := func(w *Widget) (out []string) {
		for _, b := range w.View {
			out = append(out, b.Type)
		}
		return out
	}
	for _, c := range []struct{ ids, want []string }{
		{nil, []string{"stats", "list", "stats", "text"}},
		{[]string{"gone"}, []string{"stats", "list", "stats", "text"}},
		{[]string{"Disks", "stats-2", "gone", "Disks"}, []string{"list", "text", "stats"}},
	} {
		if got := types(w.Arrange(c.ids, nil)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: %v", c.ids, got)
		}
	}
	if got := w.Arrange([]string{"stats-2", "stats"}, []string{"Up"}).View; len(got) != 2 || len(got[0].Items) != 1 || got[0].Items[0].Label != "Up" || len(got[1].Items) != 1 {
		t.Errorf("blocks and values: %+v", got)
	}
	if got := w.LocalParts("xx", map[string]string{"Disks": "D", "CPU": "C"}); got[1].Label != "D" || got[1].ID != "Disks" || got[0].Fields[0] != (Field{ID: "CPU", Label: "C"}) {
		t.Errorf("translated: %+v", got)
	}
}

func TestHidden(t *testing.T) {
	w, err := ParseWidget(`
id: x
name: X
view:
  - {type: stats, items: [{label: A, value: a}, {label: B, value: b, hidden: true}]}
  - {type: chart, name: More, hidden: true, values: a}
`)
	if err != nil {
		t.Fatal(err)
	}
	shape := func(parts, fields []string) (out []string) {
		for _, b := range w.Arrange(parts, fields).View {
			out = append(out, b.Type)
			for _, e := range b.Items {
				out = append(out, e.Label)
			}
		}
		return out
	}
	for _, c := range []struct{ parts, fields, want []string }{
		{nil, nil, []string{"stats", "A"}},
		{nil, []string{"B", "A"}, []string{"stats", "B", "A"}},
		{[]string{"More", "stats"}, nil, []string{"chart", "stats", "A"}},
	} {
		if got := shape(c.parts, c.fields); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v %v: %v", c.parts, c.fields, got)
		}
	}
	if p := w.Parts(); p[0].Hidden || !p[1].Hidden || p[0].Fields[0].Hidden || !p[0].Fields[1].Hidden {
		t.Errorf("parts %+v", p)
	}
}

func TestVariants(t *testing.T) {
	w, err := ParseWidget(`
id: x
name: X
options:
  - {key: list, label: List, type: bool}
  - {key: names, label: Names}
view:
  - {type: stats, when: options.names == "", items: [{label: Running, value: a}, {label: Images, value: b, hidden: true}]}
  - {type: stats, when: options.names != "", items: [{label: Running, value: a}, {label: Total, value: b}]}
  - {type: list, name: Rows, when: options.list && 1 == 1, each: a, row: {label: a}}
  - {type: text, name: Rows, when: options.list && 1 == 2, text: a}
  - {type: text, name: Names, when: options.names != "", text: a}
  - {type: text, name: Either, when: options.list || 1 == 1, text: a}
  - {type: text, name: Unknown, when: options.gone, text: a}
`)
	if err != nil {
		t.Fatal(err)
	}
	// The second variant has no "Images": it must not show its own values instead.
	if v := w.Arrange([]string{"stats"}, []string{"Images"}).View; len(v) != 1 || len(v[0].Items) != 1 || v[0].Items[0].Label != "Images" {
		t.Errorf("one value: %+v", v)
	}
	if v := w.Arrange([]string{"stats"}, []string{"Total", "Running"}).View; len(v) != 2 || len(v[0].Items) != 1 || len(v[1].Items) != 2 {
		t.Errorf("two values: %+v", v)
	}
	got := map[string]string{}
	for _, p := range w.Parts() {
		got[p.ID] = p.Option
	}
	if want := map[string]string{"stats": "", "Rows": "list", "Names": "names", "Either": "", "Unknown": ""}; !reflect.DeepEqual(got, want) {
		t.Errorf("options %v", got)
	}
}

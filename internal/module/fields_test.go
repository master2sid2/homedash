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
	if got, want := w.Fields(), [][]string{{"CPU", "Memory"}, {"Running", "Stopped", "Total"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("fields %v", got)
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
	if got, want := labels(w.WithFields([]string{"Stopped", "Running", "gone"})), [][]string{{"Stopped", "Running", "{{ now }}"}, {"Running"}, nil}; !reflect.DeepEqual(got, want) {
		t.Errorf("chosen %v", got)
	}
	for _, none := range [][]string{nil, {"gone"}} {
		if got := labels(w.WithFields(none)); !reflect.DeepEqual(got, all) {
			t.Errorf("%v: %v", none, got)
		}
	}
	if got := labels(w); !reflect.DeepEqual(got, all) {
		t.Errorf("the definition has changed: %v", got)
	}
}

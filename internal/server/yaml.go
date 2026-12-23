package server

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
)

// toYAML rewrites JSON as block-style YAML and keeps the order of the keys.
// Strings are quoted the JSON way unless they are plainly harmless, because
// a configuration must read back exactly as it was written.
func toYAML(src []byte) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(src))
	d.UseNumber()
	var out bytes.Buffer
	if err := yamlValue(d, &out, 0, false); err != nil {
		return nil, err
	}
	return append(bytes.TrimLeft(out.Bytes(), "\n"), '\n'), nil
}

var (
	plainRe = regexp.MustCompile(`^[A-Za-z/_][A-Za-z0-9/_.-]*( [A-Za-z0-9/_.(-][A-Za-z0-9/_.()-]*)*$`)
	wordRe  = regexp.MustCompile(`(?i)^(y|n|yes|no|on|off|true|false|null|nan|inf)$`)
	blockRe = regexp.MustCompile(`^[^\s](.*[^\s])?(\n([ ]*[^\s](.*[^\s])?)?)*[^\s]\n$`)
)

func yamlString(s string, indent int) string {
	if plainRe.MatchString(s) && !wordRe.MatchString(s) {
		return s
	}
	if blockRe.MatchString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return r != '\n' && r < ' ' || r == 0x7f || r >= 0x80 && r < 0xa0 || r == 0x2028 || r == 0x2029 || r == 0xfeff
	}) {
		out := "|"
		for line := range strings.SplitSeq(strings.TrimSuffix(s, "\n"), "\n") {
			out += "\n"
			if line != "" {
				out += strings.Repeat("  ", indent) + line
			}
		}
		return out
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s) // a string always encodes
	return strings.TrimSuffix(b.String(), "\n")
}

// yamlValue writes the next value. In a list the first key of a map follows
// the dash on the same line.
func yamlValue(d *json.Decoder, out *bytes.Buffer, indent int, inList bool) error {
	t, err := d.Token()
	if err != nil {
		return err
	}
	pad := strings.Repeat("  ", indent)
	switch t {
	case json.Delim('{'):
		first := true
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return err
			}
			if !inList || !first {
				out.WriteString("\n" + pad)
			}
			first = false
			key, _ := k.(string)
			if strings.Contains(key, "\n") {
				key = "" // not possible in this format; the round trip check reports it
			}
			out.WriteString(yamlString(key, 0) + ": ")
			if err := yamlValue(d, out, indent+1, false); err != nil {
				return err
			}
		}
		if first {
			out.WriteString("{}")
		}
	case json.Delim('['):
		empty := true
		for d.More() {
			empty = false
			out.WriteString("\n" + pad + "- ")
			if err := yamlValue(d, out, indent+1, true); err != nil {
				return err
			}
		}
		if empty {
			out.WriteString("[]")
		}
	default:
		switch v := t.(type) {
		case string:
			out.WriteString(yamlString(v, indent))
		case json.Number:
			out.WriteString(v.String())
		case bool:
			out.WriteString(map[bool]string{true: "true", false: "false"}[v])
		case nil:
			out.WriteString("null")
		}
		return nil
	}
	_, err = d.Token() // the closing bracket
	if err == io.EOF {
		err = nil
	}
	return err
}

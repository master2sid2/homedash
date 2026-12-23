package render

import (
	"net"
	"net/netip"
	"net/url"
	"strings"
)

// parseLinks reads links written as text, one per line:
//
//	https://jellyfin.lan
//	Jellyfin https://jellyfin.lan
//	Jellyfin | https://jellyfin.lan | jellyfin | Movies and series
//	# Group title
//
// Lines of dashes end a group.
func parseLinks(text string) []any {
	out, group := []any{}, ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
			continue
		case strings.Trim(line, "-—=") == "":
			group = ""
			continue
		case strings.HasPrefix(line, "#"):
			group = strings.TrimSpace(strings.TrimLeft(line, "#"))
			continue
		}
		var title, address, icon, note string
		if strings.Contains(line, "|") {
			f := strings.Split(line, "|")
			for i := range f {
				f[i] = strings.TrimSpace(f[i])
			}
			if len(f) == 2 && !looksLikeAddress(f[1]) && looksLikeAddress(f[0]) {
				f[0], f[1] = f[1], f[0]
			}
			f = append(f, "", "", "")
			title, address, icon, note = f[0], f[1], f[2], f[3]
		} else {
			words := strings.Fields(line)
			at := len(words) - 1
			for i, w := range words {
				if strings.Contains(w, "://") {
					at = i
					break
				}
			}
			address = words[at]
			title = strings.TrimSpace(strings.Join(append(words[:at:at], words[at+1:]...), " "))
			title = strings.TrimSpace(strings.TrimRight(title, " -–—:"))
		}
		address = withScheme(address)
		if title == "" {
			if u, err := url.Parse(address); err == nil {
				title = strings.TrimPrefix(u.Host, "www.")
			}
		}
		out = append(out, map[string]any{"title": title, "url": address, "icon": icon, "note": note, "group": group, "check": ""})
	}
	return out
}

func looksLikeAddress(s string) bool {
	return strings.Contains(s, "://") || (strings.ContainsAny(s, ".:") && !strings.Contains(s, " "))
}

// withScheme completes "nas.lan:5000" and "github.com".
func withScheme(s string) string {
	if s == "" || strings.Contains(s, "://") || strings.HasPrefix(s, "/") || strings.HasPrefix(s, "mailto:") || strings.HasPrefix(s, "tel:") {
		return s
	}
	host, _, _ := strings.Cut(s, "/")
	if _, port, err := net.SplitHostPort(host); err == nil {
		if port == "443" || port == "8443" {
			return "https://" + s
		}
		return "http://" + s
	}
	_, ipErr := netip.ParseAddr(host)
	local := ipErr == nil || !strings.Contains(host, ".")
	for _, suffix := range []string{".lan", ".local", ".home", ".internal", ".home.arpa"} {
		local = local || strings.HasSuffix(host, suffix)
	}
	if local {
		return "http://" + s
	}
	return "https://" + s
}

package source

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Container is one Docker container.
type Container struct {
	Name    string `json:"name"`
	Image   string `json:"image"`
	State   string `json:"state"`
	Status  string `json:"status"`
	Health  string `json:"health"`
	Stack   string `json:"stack"`
	Created int64  `json:"created"`
}

var pemRe = regexp.MustCompile(`-----BEGIN ([A-Z0-9 ]+)-----([^-]*)-----END [A-Z0-9 ]+-----`)

// cleanPEM restores line breaks that single-line form fields or copying lose.
func cleanPEM(s string) []byte {
	var b strings.Builder
	for _, m := range pemRe.FindAllStringSubmatch(s, -1) {
		fmt.Fprintf(&b, "-----BEGIN %s-----\n", m[1])
		for part := range slices.Chunk([]byte(strings.Join(strings.Fields(m[2]), "")), 64) {
			b.Write(part)
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "-----END %s-----\n", m[1])
	}
	return []byte(b.String())
}

func argString(args map[string]any, key string) string {
	s, _ := args[key].(string)
	return strings.TrimSpace(s)
}

// dockerClient connects to a local socket or to a remote engine API:
// "/var/run/docker.sock", "tcp://10.0.0.5:2375", "https://10.0.0.5:2376".
// args.ca, args.cert and args.key are PEM texts for a TLS-protected engine.
func dockerClient(args map[string]any) (*http.Client, string, error) {
	host := cmp.Or(strings.TrimPrefix(argString(args, "host"), "unix://"), "/var/run/docker.sock")
	if strings.HasPrefix(host, "/") {
		t := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", host)
		}}
		return &http.Client{Transport: t}, "http://docker", nil
	}
	if !strings.Contains(host, "://") {
		host = "tcp://" + host
	}
	u, err := url.Parse(host)
	if err != nil || u.Host == "" {
		return nil, "", errors.New("docker: use an address like tcp://10.0.0.5:2375")
	}
	ca, cert, key := argString(args, "ca"), argString(args, "cert"), argString(args, "key")
	insecure, _ := args["insecure"].(bool)
	secure := ca != "" || cert != "" || insecure || u.Port() == "2376"
	switch u.Scheme {
	case "tcp":
		u.Scheme = "http"
		if secure {
			u.Scheme = "https"
		}
		if u.Port() == "" {
			u.Host += map[bool]string{false: ":2375", true: ":2376"}[secure]
		}
	case "http", "https":
	default:
		return nil, "", fmt.Errorf("docker: %s:// is not supported, use tcp://host:2375 or https://host:2376", u.Scheme)
	}
	t := newTransport(insecure)
	t.DisableKeepAlives = true
	if t.TLSClientConfig == nil {
		t.TLSClientConfig = &tls.Config{}
	}
	if ca != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(cleanPEM(ca)) {
			return nil, "", errors.New("docker: the CA certificate is not PEM text")
		}
		t.TLSClientConfig.RootCAs = pool
	}
	if cert != "" || key != "" {
		pair, err := tls.X509KeyPair(cleanPEM(cert), cleanPEM(key))
		if err != nil {
			return nil, "", errors.New("docker: the client certificate and key do not fit together or are not PEM text")
		}
		t.TLSClientConfig.Certificates = []tls.Certificate{pair}
	}
	return &http.Client{Transport: t}, strings.TrimRight(u.String(), "/"), nil
}

// dockerInfo lists the containers of one engine.
func dockerInfo(ctx context.Context, args map[string]any) (any, error) {
	client, base, err := dockerClient(args)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/containers/json?all=1", nil)
	if err != nil {
		return nil, cleanErr(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("docker: %w", cleanErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("docker: HTTP %d", resp.StatusCode)
	}
	var list []struct {
		Names                []string
		Image, State, Status string
		Created              int64
		Labels               map[string]string
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponse)).Decode(&list); err != nil {
		return nil, fmt.Errorf("docker: %w", err)
	}
	out := make([]Container, 0, len(list))
	running := 0
	for _, c := range list {
		k := Container{Image: c.Image, State: c.State, Status: c.Status, Created: c.Created, Stack: c.Labels["com.docker.compose.project"]}
		if len(c.Names) > 0 {
			k.Name = strings.TrimPrefix(c.Names[0], "/")
		}
		if _, h, ok := strings.Cut(c.Status, "("); ok {
			k.Health = strings.TrimPrefix(strings.TrimSuffix(h, ")"), "health: ")
			if k.Health != "healthy" && k.Health != "unhealthy" && k.Health != "starting" {
				k.Health = ""
			}
		}
		if c.State == "running" {
			running++
		}
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b Container) int { return cmp.Compare(a.Name, b.Name) })
	return normalize(map[string]any{"containers": out, "total": len(out), "running": running, "stopped": len(out) - running})
}

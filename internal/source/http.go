package source

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

const maxResponse = 8 << 20

const userAgent = "homedash"

func newTransport(insecure bool) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = 4
	if insecure {
		t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opt-in for self-signed homelab certificates
	}
	return t
}

var (
	secureClient   = &http.Client{Transport: newTransport(false)}
	insecureClient = &http.Client{Transport: newTransport(true)}
)

// cleanErr drops the URL from errors: it may carry an API key.
func cleanErr(err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		err = ue.Err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("no answer in time")
	}
	return err
}

func fetchHTTP(ctx context.Context, r Request) (any, error) {
	u, err := url.Parse(strings.TrimSpace(r.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("the address must start with http:// or https://")
	}
	if len(r.Query) > 0 {
		q := u.Query()
		for k, v := range r.Query {
			q.Set(k, v)
		}
		u.RawQuery = q.Encode()
	}
	var body io.Reader
	ctype, method := "", http.MethodGet
	switch {
	case r.JSON != nil:
		b, err := json.Marshal(r.JSON)
		if err != nil {
			return nil, err
		}
		body, ctype, method = bytes.NewReader(b), "application/json", http.MethodPost
	case len(r.Form) > 0:
		f := url.Values{}
		for k, v := range r.Form {
			f.Set(k, v)
		}
		body, ctype, method = strings.NewReader(f.Encode()), "application/x-www-form-urlencoded", http.MethodPost
	case r.Body != "":
		body, method = strings.NewReader(r.Body), http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(cmp.Or(r.Method, method)), u.String(), body)
	if err != nil {
		return nil, cleanErr(err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json, */*;q=0.5")
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, v := range r.Headers {
		if strings.EqualFold(k, "Host") {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	client := secureClient
	if r.Insecure {
		client = insecureClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, cleanErr(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, cleanErr(err)
	}
	if len(raw) > maxResponse {
		return nil, errors.New("the answer is larger than 8 MiB")
	}
	if !r.Full && resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d %s%s", resp.StatusCode, http.StatusText(resp.StatusCode), snippet(raw))
	}
	val, err := parseBody(raw, r.Format, resp.Header.Get("Content-Type"))
	if err != nil {
		return nil, err
	}
	if !r.Full {
		return val, nil
	}
	headers, cookies := map[string]any{}, map[string]any{}
	for k := range resp.Header {
		headers[strings.ToLower(k)] = resp.Header.Get(k)
	}
	for _, ck := range resp.Cookies() {
		cookies[ck.Name] = ck.Value
	}
	return map[string]any{"status": float64(resp.StatusCode), "headers": headers, "cookies": cookies, "body": val}, nil
}

func snippet(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	if s == "" || strings.HasPrefix(s, "<") {
		return ""
	}
	if r := []rune(s); len(r) > 160 {
		s = string(r[:160]) + "…"
	}
	return ": " + s
}

func parseBody(raw []byte, format, ctype string) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if format == "" || format == "auto" {
		switch {
		case strings.Contains(ctype, "rss") || strings.Contains(ctype, "atom"):
			format = "rss"
		case strings.Contains(ctype, "json") || bytes.HasPrefix(trimmed, []byte("{")) || bytes.HasPrefix(trimmed, []byte("[")):
			format = "json"
		default:
			format = "text"
		}
	}
	switch format {
	case "json":
		if len(trimmed) == 0 {
			return nil, nil
		}
		var v any
		if err := json.Unmarshal(trimmed, &v); err != nil {
			return nil, fmt.Errorf("the answer is not JSON%s", snippet(raw))
		}
		return v, nil
	case "rss":
		return parseFeed(raw)
	case "text":
		return string(raw), nil
	}
	return nil, fmt.Errorf("unknown format %q (auto, json, rss or text)", format)
}

type feedLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Text string `xml:",chardata"`
}

type feedItem struct {
	Title     string     `xml:"title"`
	Links     []feedLink `xml:"link"`
	PubDate   string     `xml:"pubDate"`
	Published string     `xml:"published"`
	Updated   string     `xml:"updated"`
	Date      string     `xml:"date"`
	Desc      string     `xml:"description"`
	Summary   string     `xml:"summary"`
	Enclosure struct {
		URL  string `xml:"url,attr"`
		Type string `xml:"type,attr"`
	} `xml:"enclosure"`
	Thumb struct {
		URL string `xml:"url,attr"`
	} `xml:"http://search.yahoo.com/mrss/ thumbnail"`
}

var tagRe = regexp.MustCompile(`(?s)<[^>]*>`)

func parseFeed(raw []byte) (any, error) {
	var doc struct {
		Title   string `xml:"title"`
		Channel struct {
			Title string     `xml:"title"`
			Items []feedItem `xml:"item"`
		} `xml:"channel"`
		Items   []feedItem `xml:"item"`  // RSS 1.0
		Entries []feedItem `xml:"entry"` // Atom
	}
	d := xml.NewDecoder(bytes.NewReader(raw))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charset.NewReaderLabel
	if err := d.Decode(&doc); err != nil {
		return nil, fmt.Errorf("the answer is not a feed: %w", err)
	}
	items := []any{}
	for _, it := range append(append(doc.Channel.Items, doc.Items...), doc.Entries...) {
		link := ""
		for _, l := range it.Links {
			if v := strings.TrimSpace(cmp.Or(l.Href, l.Text)); v != "" && (link == "" || l.Rel == "alternate") {
				link = v
			}
		}
		image := it.Thumb.URL
		if image == "" && strings.HasPrefix(it.Enclosure.Type, "image/") {
			image = it.Enclosure.URL
		}
		sum := strings.Join(strings.Fields(tagRe.ReplaceAllString(cmp.Or(it.Desc, it.Summary), " ")), " ")
		if r := []rune(sum); len(r) > 300 {
			sum = string(r[:300]) + "…"
		}
		items = append(items, map[string]any{
			"title": strings.TrimSpace(it.Title), "link": link, "summary": sum, "image": image,
			"date": strings.TrimSpace(cmp.Or(it.PubDate, it.Published, it.Updated, it.Date)),
		})
	}
	return map[string]any{"title": strings.TrimSpace(cmp.Or(doc.Channel.Title, doc.Title)), "items": items}, nil
}

// Check is the state of one address.
type Check struct {
	URL      string   `json:"url"`
	Up       bool     `json:"up"`
	Status   int      `json:"status"`
	Latency  float64  `json:"latency"` // ms
	Error    string   `json:"error"`
	CertDays *float64 `json:"cert_days"`
}

// check probes args.url or args.urls (http, https or tcp://host:port).
func check(ctx context.Context, args map[string]any) (any, error) {
	if list, ok := args["urls"].([]any); ok {
		out := make([]Check, len(list))
		sem := make(chan struct{}, 16)
		done := make(chan struct{})
		for i, v := range list {
			go func() {
				sem <- struct{}{}
				s, _ := v.(string)
				out[i] = checkOne(ctx, s)
				<-sem
				done <- struct{}{}
			}()
		}
		for range list {
			<-done
		}
		return normalize(out)
	}
	s, _ := args["url"].(string)
	if s == "" {
		return nil, errors.New("check needs args.url or args.urls")
	}
	return normalize(checkOne(ctx, s))
}

var checkClient = &http.Client{
	Transport:     newTransport(true),
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func checkOne(ctx context.Context, raw string) Check {
	c := Check{URL: raw}
	if raw == "" {
		return c
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	start := time.Now()
	fail := func(err error) Check {
		c.Error = cleanErr(err).Error()
		return c
	}
	if addr, ok := strings.CutPrefix(raw, "tcp://"); ok {
		conn, err := new(net.Dialer).DialContext(ctx, "tcp", addr)
		if err != nil {
			return fail(err)
		}
		_ = conn.Close()
		c.Up = true
	} else {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil {
			return fail(err)
		}
		req.Header.Set("User-Agent", userAgent)
		resp, err := checkClient.Do(req)
		if err != nil {
			return fail(err)
		}
		_ = resp.Body.Close()
		c.Status, c.Up = resp.StatusCode, resp.StatusCode < 500
		if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
			c.CertDays = new(float64(int(time.Until(resp.TLS.PeerCertificates[0].NotAfter).Hours() / 24)))
		}
	}
	c.Latency = float64(time.Since(start).Microseconds()) / 1000
	return c
}

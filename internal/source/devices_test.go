package source

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/gosnmp/gosnmp"
)

const containers = `[{"Names":["/web"],"Image":"nginx","State":"running","Status":"Up 2 hours (healthy)"},{"Names":["/old"],"State":"exited","Status":"Exited (0)"}]`

func dockerAPI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/containers/json" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_, _ = io.WriteString(w, containers)
}

func TestDockerRemote(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(dockerAPI))
	defer plain.Close()
	addr := strings.TrimPrefix(plain.URL, "http://")
	for _, host := range []string{"tcp://" + addr, "http://" + addr, addr} {
		v, err := dockerInfo(t.Context(), map[string]any{"host": host})
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		if m := v.(map[string]any); m["running"] != 1.0 || m["stopped"] != 1.0 {
			t.Errorf("%s: %v", host, m)
		}
	}
	if _, err := dockerInfo(t.Context(), map[string]any{"host": "ssh://nas"}); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Errorf("ssh: %v", err)
	}

	// An engine with --tlsverify wants a client certificate.
	secure := httptest.NewUnstartedServer(http.HandlerFunc(dockerAPI))
	secure.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	secure.StartTLS()
	defer secure.Close()
	c := secure.TLS.Certificates[0]
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Certificate[0]}))
	der, err := x509.MarshalPKCS8PrivateKey(c.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	key := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	host := strings.Replace(secure.URL, "https://", "tcp://", 1)
	args := map[string]any{"host": host, "ca": cert, "cert": cert, "key": strings.ReplaceAll(key, "\n", " ")} // as pasted into one line
	if _, err := dockerInfo(t.Context(), args); err != nil {
		t.Errorf("TLS: %v", err)
	}
	delete(args, "cert")
	delete(args, "key")
	if _, err := dockerInfo(t.Context(), args); err == nil {
		t.Error("TLS without a client certificate worked")
	}
}

func TestJSONRPC(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow() //nolint:errcheck // test
		for {
			var in struct {
				ID     int
				Method string
				Params []any
			}
			if wsjson.Read(r.Context(), c, &in) != nil {
				return
			}
			out := map[string]any{"jsonrpc": "2.0", "id": in.ID}
			switch in.Method {
			case "auth.login_with_api_key":
				out["result"] = in.Params[0] == "good"
			case "auth.login_ex":
				out["result"] = map[string]any{"response_type": "AUTH_ERR"}
			case "system.info":
				_ = wsjson.Write(r.Context(), c, map[string]any{"jsonrpc": "2.0", "method": "notice"})
				out["result"] = map[string]any{"hostname": "nas"}
			default:
				out["error"] = map[string]any{"code": -32601, "message": "Method does not exist"}
			}
			_ = wsjson.Write(r.Context(), c, out)
		}
	}))
	defer srv.Close()
	args := func(url, method string, param any) map[string]any {
		return map[string]any{"url": url, "insecure": true, "login": map[string]any{"method": method, "params": []any{param}},
			"calls": map[string]any{"info": map[string]any{"method": "system.info"}, "nope": map[string]any{"method": "x"}}}
	}
	v, err := jsonRPC(t.Context(), args(srv.URL, "auth.login_with_api_key", "good"))
	if err != nil {
		t.Fatal(err)
	}
	m := v.(map[string]any)
	if m["info"].(map[string]any)["hostname"] != "nas" || m["nope"] != nil || len(m["errors"].(map[string]any)) != 1 {
		t.Errorf("result: %v", m)
	}
	for _, a := range []map[string]any{args(srv.URL, "auth.login_with_api_key", "bad"), args(srv.URL, "auth.login_ex", map[string]any{})} {
		if _, err := jsonRPC(t.Context(), a); err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("bad login: %v", err)
		}
	}
	if _, err := jsonRPC(t.Context(), args("http://nas", "auth.login_with_api_key", "good")); err == nil || !strings.Contains(err.Error(), "encrypted") {
		t.Errorf("key over http: %v", err)
	}
}

type snmpVar struct {
	oid string
	pdu gosnmp.SnmpPDU
}

// serveSNMP is a minimal v1/v2c agent.
func serveSNMP(conn net.PacketConn, tree func() []snmpVar) {
	buf := make([]byte, 65536)
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		req, err := (&gosnmp.GoSNMP{}).SnmpDecodePacket(buf[:n])
		if err != nil || req.Community != "homelab" {
			continue
		}
		vars := tree()
		out := gosnmp.SnmpPacket{Version: req.Version, Community: req.Community, PDUType: gosnmp.GetResponse, RequestID: req.RequestID}
		next := func(oid string) gosnmp.SnmpPDU {
			for _, v := range vars {
				if compareIndex(v.oid, oid) > 0 {
					v.pdu.Name = "." + v.oid
					return v.pdu
				}
			}
			return gosnmp.SnmpPDU{Name: "." + oid, Type: gosnmp.EndOfMibView}
		}
		for i, q := range req.Variables {
			oid := strings.TrimPrefix(q.Name, ".")
			switch req.PDUType {
			case gosnmp.GetRequest:
				p := gosnmp.SnmpPDU{Name: q.Name, Type: gosnmp.NoSuchObject}
				if j := slices.IndexFunc(vars, func(v snmpVar) bool { return v.oid == oid }); j >= 0 {
					p = vars[j].pdu
					p.Name = q.Name
				} else if req.Version == gosnmp.Version1 {
					p.Type, out.Error, out.ErrorIndex = gosnmp.Null, gosnmp.NoSuchName, uint8(i+1) //nolint:gosec // small
				}
				out.Variables = append(out.Variables, p)
			case gosnmp.GetNextRequest:
				out.Variables = append(out.Variables, next(oid))
			case gosnmp.GetBulkRequest:
				for range min(req.MaxRepetitions, 20) {
					p := next(oid)
					out.Variables = append(out.Variables, p)
					oid = strings.TrimPrefix(p.Name, ".")
				}
			}
		}
		if b, err := out.MarshalMsg(); err == nil {
			_, _ = conn.WriteTo(b, from)
		}
	}
}

// procurve imitates a 48-port switch whose counters grow with time.
func procurve(start time.Time) []snmpVar {
	secs := uint64(time.Since(start) / time.Second)
	str := func(s string) gosnmp.SnmpPDU { return gosnmp.SnmpPDU{Type: gosnmp.OctetString, Value: []byte(s)} }
	num := func(n int) gosnmp.SnmpPDU { return gosnmp.SnmpPDU{Type: gosnmp.Integer, Value: n} }
	vars := []snmpVar{
		{"1.3.6.1.2.1.1.3.0", gosnmp.SnmpPDU{Type: gosnmp.TimeTicks, Value: uint32(8640000)}}, {"1.3.6.1.2.1.1.5.0", str("core-switch")},
		{"1.3.6.1.4.1.11.2.14.11.5.1.9.6.1.0", num(7)}, {"1.3.6.1.4.1.11.2.14.11.5.1.1.2.1.1.1.5.1", num(1000)}, {"1.3.6.1.4.1.11.2.14.11.5.1.1.2.1.1.1.7.1", num(400)},
	}
	for i := 1; i <= 48; i++ {
		up, speed := 2, uint(0)
		if i%3 != 0 {
			up, speed = 1, 1000
		}
		add := func(oid string, p gosnmp.SnmpPDU) { vars = append(vars, snmpVar{fmt.Sprintf("%s.%d", oid, i), p}) }
		add("1.3.6.1.2.1.2.2.1.2", str(fmt.Sprint(i)))
		add("1.3.6.1.2.1.2.2.1.3", num(117))
		add("1.3.6.1.2.1.2.2.1.7", num(1))
		add("1.3.6.1.2.1.2.2.1.8", num(up))
		add("1.3.6.1.2.1.31.1.1.1.1", str(fmt.Sprint(i)))
		add("1.3.6.1.2.1.31.1.1.1.6", gosnmp.SnmpPDU{Type: gosnmp.Counter64, Value: secs * uint64(i) * 40000})
		add("1.3.6.1.2.1.31.1.1.1.10", gosnmp.SnmpPDU{Type: gosnmp.Counter64, Value: secs * uint64(i) * 9000})
		add("1.3.6.1.2.1.31.1.1.1.15", gosnmp.SnmpPDU{Type: gosnmp.Gauge32, Value: speed})
		add("1.3.6.1.2.1.31.1.1.1.18", str(map[int]string{47: "NAS", 46: "Uplink"}[i]))
	}
	slices.SortFunc(vars, func(a, b snmpVar) int { return compareIndex(a.oid, b.oid) })
	return vars
}

func TestSNMP(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	began := time.Now()
	go serveSNMP(conn, func() []snmpVar { return procurve(began) })
	args := map[string]any{
		"host": conn.LocalAddr().String(), "community": "homelab",
		"get":   map[string]any{"name": "1.3.6.1.2.1.1.5.0", "uptime": ".1.3.6.1.2.1.1.3.0", "none": "1.3.6.1.9.9.0"},
		"walk":  map[string]any{"mem": "1.3.6.1.4.1.11.2.14.11.5.1.1.2.1.1.1.5", "poe": "1.3.6.1.2.1.105.1.3.1.1.4"},
		"table": map[string]any{"name": "1.3.6.1.2.1.31.1.1.1.1", "oper": "1.3.6.1.2.1.2.2.1.8", "in": "1.3.6.1.2.1.31.1.1.1.6"}, "rate": []any{"in"},
	}
	for _, version := range []string{"2c", "1"} {
		args["version"] = version
		h := &snmpHistory{}
		v, err := h.query(t.Context(), "k", args)
		if err != nil {
			t.Fatalf("v%s: %v", version, err)
		}
		m := v.(map[string]any)
		rows := m["rows"].([]any)
		if m["name"] != "core-switch" || m["uptime"] != 86400.0 || m["none"] != nil || len(m["mem"].([]any)) != 1 || len(m["poe"].([]any)) != 0 || len(rows) != 48 {
			t.Fatalf("v%s: %v", version, m)
		}
		if r := rows[9].(map[string]any); r["name"] != "10" || r["in_rate"] != nil {
			t.Errorf("v%s: row %v", version, r)
		}
		h.last["k"] = snmpSample{time.Now().Add(-10 * time.Second), map[string]float64{"in/10": rows[9].(map[string]any)["in"].(float64) - 5000}}
		v, err = h.query(t.Context(), "k", args)
		if err != nil {
			t.Fatal(err)
		}
		if r, _ := v.(map[string]any)["rows"].([]any)[9].(map[string]any)["in_rate"].(float64); r < 450 {
			t.Errorf("v%s: rate %v", version, r)
		}
	}
	args["community"] = "wrong"
	args["version"] = "2c"
	if _, err := (&snmpHistory{}).query(t.Context(), "k", args); err == nil || !strings.Contains(err.Error(), "no SNMP answer") {
		t.Errorf("wrong community: %v", err)
	}
}

func picture() []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 64, 48)), nil)
	return b.Bytes()
}

func TestReadJPEGs(t *testing.T) {
	p, n := picture(), 0
	_ = readJPEGs(bytes.NewReader(bytes.Repeat(p, 5)), func(b []byte) {
		if !bytes.Equal(b, p) {
			t.Error("the picture was cut in the wrong place")
		}
		n++
	})
	if n != 5 {
		t.Errorf("%d pictures", n)
	}
}

func TestCamera(t *testing.T) {
	c := New(nil)
	defer c.Close()
	for _, u := range []string{"file:///etc/passwd", "concat:/etc/passwd", "-i", "/etc/passwd"} {
		if _, err := c.cams.register(map[string]any{"url": u}); err == nil {
			t.Errorf("%s was accepted", u)
		}
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "me" || p != "p@ss/word" {
			w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=f")
		for r.Context().Err() == nil {
			p := picture()
			_, _ = fmt.Fprintf(w, "--f\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n%s\r\n", len(p), p)
			_ = http.NewResponseController(w).Flush()
			time.Sleep(50 * time.Millisecond)
		}
	}))
	defer srv.Close()
	wait := func(password string) (Frame, error) {
		v, err := c.cams.register(map[string]any{"url": srv.URL + "/cam", "user": "me", "password": password, "fps": 10})
		if err != nil {
			t.Fatal(err)
		}
		id := strings.TrimPrefix(v.(map[string]any)["stream"].(string), "/streams/")
		for range 150 {
			f, err := c.CameraFrame(id)
			if err != nil || f.JPEG != nil {
				return f, err
			}
			time.Sleep(100 * time.Millisecond)
		}
		return Frame{}, fmt.Errorf("no picture")
	}
	if f, err := wait("p@ss/word"); err != nil || !bytes.HasPrefix(f.JPEG, []byte{0xFF, 0xD8}) {
		t.Errorf("picture: %v", err)
	}
	if _, err := wait("wrong"); err == nil || !strings.Contains(err.Error(), "refused") || strings.Contains(err.Error(), "wrong") {
		t.Errorf("wrong password: %v", err)
	}
	if _, err := c.CameraFrame("nope"); err == nil {
		t.Error("unknown stream")
	}
}

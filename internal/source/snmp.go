package source

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gosnmp/gosnmp"
)

// snmpHistory keeps the previous counters of each request, to turn them into
// rates.
type snmpHistory struct {
	mu   sync.Mutex
	last map[string]snmpSample
}

type snmpSample struct {
	at     time.Time
	values map[string]float64
}

// query reads SNMP values. Arguments:
//
//	host, version (1, 2c, 3), community
//	user, auth_protocol, auth_password, priv_protocol, priv_password (v3)
//	get:   {name: oid}      single values
//	walk:  {name: oid}      lists
//	table: {column: oid}    -> rows, one per index
//	rate:  [column, ...]    adds <column>_rate, change per second
func (h *snmpHistory) query(ctx context.Context, key string, args map[string]any) (any, error) {
	c, err := snmpClient(ctx, args)
	if err != nil {
		return nil, err
	}
	if err := c.Connect(); err != nil {
		return nil, cleanErr(err)
	}
	defer c.Conn.Close()

	out := map[string]any{}
	if err := snmpGet(c, oids(args["get"]), out); err != nil {
		return nil, snmpErr(err)
	}
	walk := func(oid string, fn func(index string, v any)) error {
		visit := func(p gosnmp.SnmpPDU) error {
			fn(strings.TrimPrefix(strings.TrimPrefix(p.Name, "."), oid+"."), snmpValue(p))
			return nil
		}
		if c.Version == gosnmp.Version1 {
			return c.Walk(oid, visit)
		}
		return c.BulkWalk(oid, visit)
	}
	for name, oid := range oids(args["walk"]) {
		list := []any{}
		if err := walk(oid, func(_ string, v any) { list = append(list, v) }); err != nil {
			return nil, snmpErr(err)
		}
		out[name] = list
	}
	columns := oids(args["table"])
	if len(columns) == 0 {
		return out, nil
	}
	rows := map[string]map[string]any{}
	now := time.Now()
	for _, name := range slices.Sorted(maps.Keys(columns)) {
		err := walk(columns[name], func(index string, v any) {
			if rows[index] == nil {
				rows[index] = map[string]any{"index": index}
			}
			rows[index][name] = v
		})
		if err != nil {
			return nil, snmpErr(err)
		}
	}
	h.rates(key, now, rows, args["rate"])
	list := make([]any, 0, len(rows))
	for _, index := range slices.SortedFunc(maps.Keys(rows), compareIndex) {
		for name := range columns { // every row has every column
			if _, ok := rows[index][name]; !ok {
				rows[index][name] = nil
			}
		}
		list = append(list, rows[index])
	}
	out["rows"] = list
	return out, nil
}

func (h *snmpHistory) rates(key string, now time.Time, rows map[string]map[string]any, columns any) {
	names, _ := columns.([]any)
	if len(names) == 0 {
		return
	}
	cur := snmpSample{now, map[string]float64{}}
	h.mu.Lock()
	defer h.mu.Unlock()
	prev, ok := h.last[key]
	secs := now.Sub(prev.at).Seconds()
	for index, row := range rows {
		for _, n := range names {
			name, _ := n.(string)
			row[name+"_rate"] = nil
			v, isNum := row[name].(float64)
			if !isNum {
				continue
			}
			id := name + "/" + index
			cur.values[id] = v
			old, had := prev.values[id]
			if !ok || !had || secs <= 0 {
				continue
			}
			d := v - old
			if d < 0 && old <= 1<<32 && old > 1<<31 {
				d += 1 << 32 // a 32-bit counter started over
			}
			if d >= 0 {
				row[name+"_rate"] = d / secs
			}
		}
	}
	if h.last == nil || len(h.last) > 200 {
		h.last = map[string]snmpSample{}
	}
	h.last[key] = cur
}

func oids(v any) map[string]string {
	m, _ := v.(map[string]any)
	out := make(map[string]string, len(m))
	for k, o := range m {
		if s, ok := o.(string); ok && s != "" {
			out[k] = strings.TrimPrefix(s, ".")
		}
	}
	return out
}

func snmpGet(c *gosnmp.GoSNMP, want map[string]string, out map[string]any) error {
	names := slices.Sorted(maps.Keys(want))
	size := 10
	if c.Version == gosnmp.Version1 {
		size = 1 // one missing value fails a whole v1 request
	}
	for part := range slices.Chunk(names, size) {
		list := make([]string, len(part))
		for i, n := range part {
			list[i], out[n] = want[n], nil
		}
		p, err := c.Get(list)
		if err != nil {
			return err
		}
		if p.Error != gosnmp.NoError {
			continue
		}
		for i, v := range p.Variables {
			if i < len(part) {
				out[part[i]] = snmpValue(v)
			}
		}
	}
	return nil
}

func snmpErr(err error) error {
	if strings.Contains(err.Error(), "timeout") {
		return errors.New("no SNMP answer: check the address, that SNMP is on, and the community or user")
	}
	return fmt.Errorf("snmp: %w", err)
}

func snmpClient(ctx context.Context, args map[string]any) (*gosnmp.GoSNMP, error) {
	host := argString(args, "host")
	if host == "" {
		return nil, errors.New("snmp needs args.host")
	}
	port := 161
	if h, p, err := net.SplitHostPort(host); err == nil {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return nil, errors.New("snmp: bad port in the address")
		}
		host, port = h, int(n)
	}
	c := &gosnmp.GoSNMP{
		Target: strings.Trim(host, "[]"), Port: uint16(port), Community: cmp.Or(argString(args, "community"), "public"), //nolint:gosec // checked above
		Version: gosnmp.Version2c, Timeout: 3 * time.Second, Retries: 1, MaxOids: 10, MaxRepetitions: 20, Context: ctx,
	}
	switch argString(args, "version") {
	case "", "2", "2c":
	case "1":
		c.Version = gosnmp.Version1
	case "3":
		c.Version, c.SecurityModel = gosnmp.Version3, gosnmp.UserSecurityModel
		sp := &gosnmp.UsmSecurityParameters{UserName: argString(args, "user"), AuthenticationProtocol: gosnmp.NoAuth, PrivacyProtocol: gosnmp.NoPriv}
		c.MsgFlags = gosnmp.NoAuthNoPriv
		if pw := argString(args, "auth_password"); pw != "" {
			p, ok := map[string]gosnmp.SnmpV3AuthProtocol{"": gosnmp.SHA, "SHA": gosnmp.SHA, "MD5": gosnmp.MD5, "SHA256": gosnmp.SHA256, "SHA512": gosnmp.SHA512}[strings.ToUpper(argString(args, "auth_protocol"))]
			if !ok {
				return nil, errors.New("snmp: auth_protocol is MD5, SHA, SHA256 or SHA512")
			}
			sp.AuthenticationProtocol, sp.AuthenticationPassphrase, c.MsgFlags = p, pw, gosnmp.AuthNoPriv
			if pw := argString(args, "priv_password"); pw != "" {
				p, ok := map[string]gosnmp.SnmpV3PrivProtocol{"": gosnmp.AES, "AES": gosnmp.AES, "DES": gosnmp.DES, "AES256": gosnmp.AES256}[strings.ToUpper(argString(args, "priv_protocol"))]
				if !ok {
					return nil, errors.New("snmp: priv_protocol is DES, AES or AES256")
				}
				sp.PrivacyProtocol, sp.PrivacyPassphrase, c.MsgFlags = p, pw, gosnmp.AuthPriv
			}
		}
		c.SecurityParameters = sp
	default:
		return nil, errors.New("snmp: version is 1, 2c or 3")
	}
	return c, nil
}

// snmpValue converts a variable to a plain value: numbers, text, MAC-like
// bytes as hex, time ticks as seconds.
func snmpValue(p gosnmp.SnmpPDU) any {
	switch p.Type {
	case gosnmp.NoSuchObject, gosnmp.NoSuchInstance, gosnmp.EndOfMibView, gosnmp.Null:
		return nil
	case gosnmp.OctetString:
		b, _ := p.Value.([]byte)
		b = []byte(strings.TrimRight(string(b), "\x00"))
		if utf8.Valid(b) && !slices.ContainsFunc([]rune(string(b)), func(r rune) bool { return !unicode.IsPrint(r) && !unicode.IsSpace(r) }) {
			return strings.TrimSpace(string(b))
		}
		s := make([]string, len(b))
		for i := range b {
			s[i] = hex.EncodeToString(b[i : i+1])
		}
		return strings.Join(s, ":")
	case gosnmp.TimeTicks:
		f, _ := new(big.Float).SetInt(gosnmp.ToBigInt(p.Value)).Float64()
		return f / 100
	case gosnmp.Integer, gosnmp.Counter32, gosnmp.Gauge32, gosnmp.Counter64, gosnmp.Uinteger32:
		f, _ := new(big.Float).SetInt(gosnmp.ToBigInt(p.Value)).Float64()
		return f
	}
	return fmt.Sprint(p.Value)
}

// compareIndex orders "2" before "10" and "1.2" before "1.10".
func compareIndex(a, b string) int {
	return slices.CompareFunc(strings.Split(a, "."), strings.Split(b, "."), func(x, y string) int {
		n, _ := strconv.ParseUint(x, 10, 64)
		m, _ := strconv.ParseUint(y, 10, 64)
		return cmp.Compare(n, m)
	})
}

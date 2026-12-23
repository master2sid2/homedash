package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type rpcCall struct {
	Method string `json:"method"`
	Params []any  `json:"params"`
}

// jsonRPC opens a websocket (args.url: ws, wss, http or https), makes the
// args.login call and then args.calls (name -> {method, params}). The result
// maps names to answers; a call that is refused is nil and explained in
// "errors", so one missing permission does not empty the widget.
func jsonRPC(ctx context.Context, args map[string]any) (any, error) {
	var in struct {
		URL      string             `json:"url"`
		Insecure bool               `json:"insecure"`
		Login    *rpcCall           `json:"login"`
		Calls    map[string]rpcCall `json:"calls"`
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("jsonrpc: args need url, login {method, params} and calls {name: {method, params}}: %w", err)
	}
	u, err := url.Parse(strings.TrimSpace(in.URL))
	if err != nil || u.Host == "" {
		return nil, errors.New("jsonrpc: the address must start with wss:// or https://")
	}
	switch u.Scheme {
	case "https", "wss":
	case "http", "ws":
		if in.Login != nil {
			return nil, errors.New("the login is only sent over an encrypted connection, use an https:// address")
		}
	default:
		return nil, errors.New("jsonrpc: the address must start with wss:// or https://")
	}
	client := secureClient
	if in.Insecure {
		client = insecureClient
	}
	conn, resp, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPClient: client, HTTPHeader: http.Header{"User-Agent": {userAgent}}})
	if err != nil {
		if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
			return nil, fmt.Errorf("no websocket API at this address (HTTP %d)", resp.StatusCode)
		}
		return nil, cleanErr(err)
	}
	defer conn.CloseNow() //nolint:errcheck // nothing to do about it
	conn.SetReadLimit(maxResponse)
	id := 0
	call := func(c rpcCall) (any, error) {
		id++
		if c.Params == nil {
			c.Params = []any{}
		}
		if err := wsjson.Write(ctx, conn, map[string]any{"jsonrpc": "2.0", "id": id, "method": c.Method, "params": c.Params}); err != nil {
			return nil, cleanErr(err)
		}
		for {
			var out struct {
				ID     any `json:"id"`
				Result any `json:"result"`
				Error  *struct {
					Message string `json:"message"`
					Data    struct {
						Reason string `json:"reason"`
					} `json:"data"`
				} `json:"error"`
			}
			if err := wsjson.Read(ctx, conn, &out); err != nil {
				return nil, cleanErr(err)
			}
			if n, ok := out.ID.(float64); !ok || int(n) != id {
				continue // a notification
			}
			if out.Error != nil {
				msg := out.Error.Message
				if out.Error.Data.Reason != "" {
					msg = out.Error.Data.Reason
				}
				return nil, &rpcError{fmt.Sprintf("%s: %s", c.Method, msg)}
			}
			return out.Result, nil
		}
	}
	if in.Login != nil {
		v, err := call(*in.Login)
		if err != nil {
			return nil, err
		}
		m, isMap := v.(map[string]any)
		if v == false || v == nil || (isMap && m["response_type"] != nil && m["response_type"] != "SUCCESS") {
			return nil, errors.New("the login was refused, check the key and the user name")
		}
	}
	out, failed := map[string]any{}, map[string]any{}
	for name, c := range in.Calls {
		v, err := call(c)
		if _, refused := errors.AsType[*rpcError](err); refused {
			failed[name] = err.Error()
		} else if err != nil {
			return nil, err
		}
		out[name] = v
	}
	out["errors"] = failed
	return out, nil
}

type rpcError struct{ msg string }

func (e *rpcError) Error() string { return e.msg }
